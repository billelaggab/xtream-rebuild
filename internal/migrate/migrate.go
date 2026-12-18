// Package migrate imports data from a legacy Xtream UI / Xtream Codes
// database (xtream_iptvpro) into the clean-room schema.
//
// It is idempotent: legacy rows are linked through legacy_id columns added in
// migration 0004_phase4.sql and re-runs skip rows that were already imported.
// Dry-run mode executes the exact same transactional path and rolls back.
package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"xtream-rebuild/internal/platform/db"
)

// Version of the migration tool.
const Version = "0.4.0"

// Options controls a migration run.
type Options struct {
	SourceDSN   string
	TargetDSN   string
	Apply       bool
	SourceLabel string
	Now         time.Time
}

// Section is the per-entity outcome of a migration run.
type Section struct {
	Name     string `json:"name"`
	Source   int    `json:"source"`
	Inserted int    `json:"inserted"`
	Updated  int    `json:"updated,omitempty"`
	Skipped  int    `json:"skipped"`
	Failed   int    `json:"failed,omitempty"`
}

// Report is the complete result of a migration run, also written as JSON.
type Report struct {
	Version      string     `json:"version"`
	Mode         string     `json:"mode"`
	Applied      bool       `json:"applied"`
	SourceLabel  string     `json:"source_label,omitempty"`
	StartedAt    string     `json:"started_at"`
	FinishedAt   string     `json:"finished_at"`
	DurationMS   int64      `json:"duration_ms"`
	Sections     []*Section `json:"sections"`
	Warnings     []string   `json:"warnings"`
	WarningCount int        `json:"warning_count"`
	Notes        []string   `json:"notes,omitempty"`
}

// SectionByName returns a section by name (or nil).
func (r *Report) SectionByName(name string) *Section {
	for _, s := range r.Sections {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Summary renders a human-readable multi-line report.
func (r *Report) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "xtream migrate %s — mode: %s", r.Version, r.Mode)
	if r.Applied {
		b.WriteString(" (changes committed)")
	} else {
		b.WriteString(" (dry-run, rolled back)")
	}
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "%-24s %8s %8s %8s %8s %8s\n", "SECTION", "SOURCE", "INSERTED", "UPDATED", "SKIPPED", "FAILED")
	totalIns := 0
	for _, s := range r.Sections {
		fmt.Fprintf(&b, "%-24s %8d %8d %8d %8d %8d\n", s.Name, s.Source, s.Inserted, s.Updated, s.Skipped, s.Failed)
		totalIns += s.Inserted
	}
	fmt.Fprintf(&b, "\nTotal inserted: %d, updated: %d, skipped: %d, failed: %d, warnings: %d\n",
		totalIns, sumSections(r.Sections, func(s *Section) int { return s.Updated }),
		sumSections(r.Sections, func(s *Section) int { return s.Skipped }),
		sumSections(r.Sections, func(s *Section) int { return s.Failed }),
		r.WarningCount)
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "note: %s\n", n)
	}
	if len(r.Warnings) > 0 {
		b.WriteString("\nwarnings:\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "  - %s\n", w)
		}
		if r.WarningCount > len(r.Warnings) {
			fmt.Fprintf(&b, "  ... and %d more\n", r.WarningCount-len(r.Warnings))
		}
	}
	return b.String()
}

func sumSections(sections []*Section, f func(*Section) int) int {
	total := 0
	for _, s := range sections {
		total += f(s)
	}
	return total
}

type runner struct {
	ctx   context.Context
	src   *sql.DB
	tx    *sql.Tx
	apply bool
	now   time.Time
	repo  *Report

	// legacy id -> new id maps
	roleMap       map[int64]int64
	bannedGroups  map[int64]bool
	staffMap      map[int64]int64
	categoryMap   map[int64]int64
	serverMap     map[int64]int64
	profileMap    map[int64]int64
	bouquetMap    map[int64]int64
	packageMap    map[int64]int64
	streamMap     map[int64]int64
	seriesMap     map[int64]int64
	subscriberMap map[int64]int64
	epgSourceMap  map[int64]int64

	// legacy streams kept for series episode translation (type 5 rows)
	legacyStreams map[int64]map[string]any
	streamOrder   []int64
	onDemand      map[int64]bool

	// relations collected during catalog migration
	categoryTypes       map[int64]string
	wantBouquetChannels map[int64][]int64
	wantBouquetSeries   map[int64][]int64
	packageBouquetSet   map[string]int64
	seasonPairs         map[[2]int64]int64
	secSeasons          *Section

	// synthetic packages (legacy subscriber bouquet lists)
	synthSeq      int
	synthPkgCount int

	// password diagnostics
	plainPasswordCount int
	emptyPasswordCount int
	unsupportedHashes  int
	seriesStreamRows   int
	seriesEpisodeCount int
}

// Run executes the migration. In dry-run mode (Apply=false) all writes happen
// inside a transaction that is rolled back; the returned report shows exactly
// what an apply run would do.
func Run(ctx context.Context, opts Options) (*Report, error) {
	if strings.TrimSpace(opts.SourceDSN) == "" {
		return nil, errors.New("source DSN is required")
	}
	if strings.TrimSpace(opts.TargetDSN) == "" {
		return nil, errors.New("target DSN is required")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	src, err := db.Open(ctx, opts.SourceDSN)
	if err != nil {
		return nil, fmt.Errorf("open source database: %w", err)
	}
	defer src.Close()
	target, err := db.Open(ctx, opts.TargetDSN)
	if err != nil {
		return nil, fmt.Errorf("open target database: %w", err)
	}
	defer target.Close()

	// Verify required legacy tables exist before opening a transaction.
	hasUsers, err := tableExists(ctx, src, "users")
	if err != nil {
		return nil, fmt.Errorf("inspect source database: %w", err)
	}
	if !hasUsers {
		return nil, errors.New("source database does not look like xtream_iptvpro (missing `users` table)")
	}
	// Verify target has the Phase 4 legacy_id columns (migration 0004).
	if err := checkTargetReady(ctx, target); err != nil {
		return nil, err
	}

	tx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin target transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	started := time.Now().UTC()
	rep := &Report{
		Version:     Version,
		Mode:        "dry-run",
		SourceLabel: opts.SourceLabel,
		StartedAt:   now.Format(time.RFC3339),
		Sections:    []*Section{},
		Warnings:    []string{},
	}
	if opts.Apply {
		rep.Mode = "apply"
		rep.Applied = true
	}

	r := &runner{
		ctx:                 ctx,
		src:                 src,
		tx:                  tx,
		apply:               opts.Apply,
		now:                 now,
		repo:                rep,
		roleMap:             map[int64]int64{},
		bannedGroups:        map[int64]bool{},
		staffMap:            map[int64]int64{},
		categoryMap:         map[int64]int64{},
		serverMap:           map[int64]int64{},
		profileMap:          map[int64]int64{},
		bouquetMap:          map[int64]int64{},
		packageMap:          map[int64]int64{},
		streamMap:           map[int64]int64{},
		seriesMap:           map[int64]int64{},
		subscriberMap:       map[int64]int64{},
		epgSourceMap:        map[int64]int64{},
		legacyStreams:       map[int64]map[string]any{},
		onDemand:            map[int64]bool{},
		categoryTypes:       map[int64]string{},
		wantBouquetChannels: map[int64][]int64{},
		wantBouquetSeries:   map[int64][]int64{},
		packageBouquetSet:   map[string]int64{},
		seasonPairs:         map[[2]int64]int64{},
	}

	steps := []func() error{
		r.migrateRoles,
		r.migrateStaff,
		r.migrateCategories,
		r.migrateServers,
		r.migrateTranscodingProfiles,
		r.migrateBouquets,
		r.migratePackages,
		r.migrateStreams,
		r.fillBouquetItems,
		r.migrateSeries,
		r.migrateEpisodes,
		r.fillBouquetSeries,
		r.migrateSubscribers,
		r.migrateMAGDevices,
		r.migrateEnigmaDevices,
		r.migrateEPG,
		r.migrateBlocked,
		r.migrateSettings,
		r.migrateCronjobs,
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return rep, err
		}
	}

	if r.seriesStreamRows > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d legacy series-episode streams (streams.type=5) were imported through series_episodes as episodes", r.seriesStreamRows))
	}
	r.noteRuntimeState()

	if r.plainPasswordCount > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d legacy password(s) were not a recognized hash and were stored as plain: (re-hashed on first login)", r.plainPasswordCount))
	}
	if r.emptyPasswordCount > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d legacy account(s) had an empty password hash and were imported as login-disabled until reset", r.emptyPasswordCount))
	}
	if r.unsupportedHashes > 0 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%d legacy password hash(es) use an unsupported scheme and must be reset", r.unsupportedHashes))
		rep.WarningCount += r.unsupportedHashes
	}

	finished := time.Now().UTC()
	rep.FinishedAt = finished.Format(time.RFC3339)
	rep.DurationMS = time.Since(started).Milliseconds()
	if rep.DurationMS <= 0 {
		rep.DurationMS = 1
	}

	if opts.Apply {
		sectionsJSON, err := json.Marshal(rep.Sections)
		if err != nil {
			return rep, err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO migration_runs (mode, source_label, sections, warnings_count, duration_ms, started_at, finished_at)
VALUES ('apply', ?, ?, ?, ?, ?, ?)`,
			truncate(opts.SourceLabel, 255), string(sectionsJSON), rep.WarningCount, rep.DurationMS,
			started.Format("2006-01-02 15:04:05.000000"), finished.Format("2006-01-02 15:04:05.000000")); err != nil {
			return rep, fmt.Errorf("record migration run: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return rep, fmt.Errorf("commit target transaction: %w", err)
		}
		committed = true
	}
	return rep, nil
}

func (r *runner) section(name string) *Section {
	sec := &Section{Name: name}
	r.repo.Sections = append(r.repo.Sections, sec)
	return sec
}

func (r *runner) warnf(format string, args ...any) {
	r.repo.WarningCount++
	if len(r.repo.Warnings) < 200 {
		r.repo.Warnings = append(r.repo.Warnings, fmt.Sprintf(format, args...))
	}
}

// ---------------------------------------------------------------------------
// Legacy table iteration
// ---------------------------------------------------------------------------

func tableExists(ctx context.Context, conn *sql.DB, name string) (bool, error) {
	var n int
	if err := conn.QueryRowContext(ctx, `
SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?`, name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func checkTargetReady(ctx context.Context, conn *sql.DB) error {
	for _, table := range []string{"roles", "staff_accounts", "subscribers", "streams", "migration_runs"} {
		ok, err := tableExists(ctx, conn, table)
		if err != nil {
			return fmt.Errorf("inspect target database: %w", err)
		}
		if !ok {
			return fmt.Errorf("target database is not migrated: missing table %q (apply migrations first)", table)
		}
	}
	var n int
	if err := conn.QueryRowContext(ctx, `
SELECT COUNT(*) FROM information_schema.columns
WHERE table_schema = DATABASE() AND table_name = 'subscribers' AND column_name = 'legacy_id'`).Scan(&n); err != nil {
		return fmt.Errorf("inspect target database: %w", err)
	}
	if n == 0 {
		return errors.New("target database is missing migration 0004_phase4.sql (legacy_id columns)")
	}
	return nil
}

// eachLegacy streams all rows of a legacy table as column->value maps. Values
// are normalized: []byte becomes string, SQL NULL becomes nil.
func (r *runner) eachLegacy(table, orderAndLimit string, fn func(row map[string]any) error) (int, error) {
	exists, err := tableExists(r.ctx, r.src, table)
	if err != nil {
		return 0, err
	}
	if !exists {
		r.warnf("legacy table %q not found; skipped", table)
		return 0, nil
	}
	return r.queryLegacy("SELECT * FROM `"+table+"`"+orderAndLimit, fn)
}

// queryLegacy streams rows of an arbitrary legacy SELECT as column->value maps.
func (r *runner) queryLegacy(query string, fn func(row map[string]any) error) (int, error) {
	rows, err := r.src.QueryContext(r.ctx, query)
	if err != nil {
		return 0, fmt.Errorf("query legacy: %w", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	count := 0
	for rows.Next() {
		for i := range vals {
			vals[i] = nil
		}
		if err := rows.Scan(ptrs...); err != nil {
			return count, fmt.Errorf("scan legacy: %w", err)
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = vals[i]
			}
		}
		count++
		if err := fn(row); err != nil {
			return count, err
		}
	}
	if err := rows.Err(); err != nil {
		return count, fmt.Errorf("iterate legacy: %w", err)
	}
	return count, nil
}

// ---------------------------------------------------------------------------
// Value helpers
// ---------------------------------------------------------------------------

func mStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			if x != "" {
				return x
			}
		case []byte:
			if len(x) > 0 {
				return string(x)
			}
		case time.Time:
			if !x.IsZero() {
				return x.UTC().Format("2006-01-02 15:04:05")
			}
		default:
			s := fmt.Sprint(x)
			if s != "" && s != "<nil>" && s != "0" {
				return s
			}
		}
	}
	return ""
}

func mInt(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case int64:
			return x
		case int:
			return int64(x)
		case int32:
			return int64(x)
		case uint64:
			return int64(x)
		case float64:
			return int64(x)
		case bool:
			if x {
				return 1
			}
			return 0
		case string:
			if n, ok := parseIntLoose(x); ok {
				return n
			}
		case []byte:
			if n, ok := parseIntLoose(string(x)); ok {
				return n
			}
		}
	}
	return 0
}

func parseIntLoose(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f), true
	}
	return 0, false
}

func mFloat(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case float64:
			return x
		case float32:
			return float64(x)
		case int64:
			return float64(x)
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
				return f
			}
		case []byte:
			if f, err := strconv.ParseFloat(strings.TrimSpace(string(x)), 64); err == nil {
				return f
			}
		}
	}
	return 0
}

func hasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func unixTime(v int64) *time.Time {
	if v <= 0 {
		return nil
	}
	t := time.Unix(v, 0).UTC()
	return &t
}

func anyToTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		if x.IsZero() || x.Year() < 1970 {
			return time.Time{}, false
		}
		return x.UTC(), true
	case []byte:
		return parseTimeString(string(x))
	case string:
		if t, ok := parseTimeString(x); ok {
			return t, true
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0).UTC(), true
		}
	case int64:
		if x > 100000000000 { // milliseconds
			x /= 1000
		}
		if x > 0 {
			return time.Unix(x, 0).UTC(), true
		}
	}
	return time.Time{}, false
}

func parseTimeString(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "0000-00-00") {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", time.RFC3339, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			if t.Year() < 1970 {
				return time.Time{}, false
			}
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// parseIDList tolerantly parses legacy JSON arrays / comma lists of IDs.
// Legacy Xtream UI stores most list columns as JSON arrays like ["1","2"].
func parseIDList(raw string) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return nil
	}
	var out []int64
	seen := map[int64]bool{}
	add := func(s string) {
		s = strings.TrimSpace(strings.Trim(s, `"'[] `))
		if s == "" {
			return
		}
		n, ok := parseIntLoose(s)
		if !ok || n <= 0 || seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
	}
	var arr []any
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		for _, item := range arr {
			switch x := item.(type) {
			case string:
				add(x)
			case float64:
				add(strconv.FormatInt(int64(x), 10))
			case int64:
				add(strconv.FormatInt(x, 10))
			}
		}
		return out
	}
	raw = strings.Trim(raw, "[]")
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		add(part)
	}
	return out
}

// parseSources returns the candidate URLs from a legacy stream_source column
// (JSON array of strings, or a plain URL/path).
func parseSources(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		out := make([]string, 0, len(arr))
		for _, u := range arr {
			if u = strings.TrimSpace(u); u != "" {
				out = append(out, u)
			}
		}
		return out
	}
	if strings.HasPrefix(raw, "[") {
		var generic []any
		if err := json.Unmarshal([]byte(raw), &generic); err == nil {
			out := make([]string, 0, len(generic))
			for _, item := range generic {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			}
			return out
		}
	}
	return []string{raw}
}

// normalizeMAC formats a MAC address as AA:BB:CC:DD:EE:FF.
func normalizeMAC(raw string) (string, bool) {
	var b strings.Builder
	for _, c := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') {
			b.WriteRune(c)
		}
	}
	hex := b.String()
	if len(hex) != 12 {
		return "", false
	}
	parts := make([]string, 6)
	for i := 0; i < 6; i++ {
		parts[i] = hex[i*2 : i*2+2]
	}
	return strings.Join(parts, ":"), true
}

// TransformLegacyPassword tags legacy password values so auth.VerifyPassword
// can verify them and re-hash to Argon2id on first successful login.
func TransformLegacyPassword(raw string) (hash string, kind string) {
	s := strings.TrimSpace(raw)
	switch {
	case s == "":
		// An empty legacy hash must never match an empty password; the account
		// can only be used again after an explicit password reset.
		return "disabled:", "empty"
	case strings.HasPrefix(s, "$argon2id$"),
		strings.HasPrefix(s, "$2a$"),
		strings.HasPrefix(s, "$2b$"),
		strings.HasPrefix(s, "$2y$"):
		return s, "hash"
	case strings.HasPrefix(s, "md5:"), strings.HasPrefix(s, "sha1:"), strings.HasPrefix(s, "sha256:"), strings.HasPrefix(s, "plain:"):
		return s, "hash"
	case isHexLen(s, 32):
		return "md5:" + strings.ToLower(s), "hash"
	case isHexLen(s, 40):
		return "sha1:" + strings.ToLower(s), "hash"
	case isHexLen(s, 64):
		return "sha256:" + strings.ToLower(s), "hash"
	case strings.HasPrefix(s, "$"):
		// Unknown crypt scheme (e.g. $1$ md5crypt): never matches, must reset.
		return truncate(s, 255), "unsupported"
	default:
		return "plain:" + truncate(s, 240), "plain"
	}
}

func isHexLen(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sortedKeys[V any](m map[int64]V) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func ceilDiv(a, b int64) int64 {
	if b <= 0 {
		return a
	}
	return int64(math.Ceil(float64(a) / float64(b)))
}

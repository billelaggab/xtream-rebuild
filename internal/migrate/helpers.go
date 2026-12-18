package migrate

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// ---------------------------------------------------------------------------
// Target-side lookup helpers
// ---------------------------------------------------------------------------

// loadLegacyMap reads legacy_id -> id from a target table.
func (r *runner) loadLegacyMap(table string) (map[int64]int64, error) {
	out := make(map[int64]int64)
	rows, err := r.tx.QueryContext(r.ctx, "SELECT legacy_id, id FROM `"+table+"` WHERE legacy_id IS NOT NULL")
	if err != nil {
		return nil, fmt.Errorf("load legacy ids for %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var legacyID, id int64
		if err := rows.Scan(&legacyID, &id); err != nil {
			return nil, fmt.Errorf("scan legacy ids for %s: %w", table, err)
		}
		out[legacyID] = id
	}
	return out, rows.Err()
}

type nameRow struct {
	id       int64
	legacyID sql.NullInt64
}

// loadNameIndex reads name (lower-cased) -> row identity from a target table.
func (r *runner) loadNameIndex(table, nameCol string) (map[string]nameRow, error) {
	out := make(map[string]nameRow)
	rows, err := r.tx.QueryContext(r.ctx, "SELECT id, `"+nameCol+"`, legacy_id FROM `"+table+"`")
	if err != nil {
		return nil, fmt.Errorf("load names for %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id     int64
			name   string
			legacy sql.NullInt64
		)
		if err := rows.Scan(&id, &name, &legacy); err != nil {
			return nil, fmt.Errorf("scan names for %s: %w", table, err)
		}
		key := strings.ToLower(strings.TrimSpace(name))
		if prev, ok := out[key]; ok && prev.legacyID.Valid && !legacy.Valid {
			continue // prefer the legacy-linked row
		}
		out[key] = nameRow{id: id, legacyID: legacy}
	}
	return out, rows.Err()
}

func nameKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func taken(idx map[string]nameRow, s string) bool {
	_, ok := idx[nameKey(s)]
	return ok
}

// uniqueName builds a name within maxLen runes, appending " (suffix)" when the
// preferred name is already taken.
func uniqueName(base, suffix string, maxLen int, taken func(string) bool) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "untitled"
	}
	candidate := truncate(base, maxLen)
	if !taken(candidate) {
		return candidate
	}
	makeTagged := func(tag string) string {
		tagRunes := []rune(" (" + tag + ")")
		room := maxLen - len(tagRunes)
		if room < 1 {
			return truncate(tag, maxLen)
		}
		return truncate(base, room) + string(tagRunes)
	}
	if suffix != "" {
		if c := makeTagged(suffix); !taken(c) {
			return c
		}
	}
	for n := 2; n < 10000; n++ {
		tag := fmt.Sprintf("%s-%d", suffix, n)
		if suffix == "" {
			tag = fmt.Sprintf("legacy-%d", n)
		}
		c := makeTagged(tag)
		if !taken(c) {
			return c
		}
	}
	return makeTagged(fmt.Sprintf("legacy-%d", time.Now().UnixNano()))
}

// adoptLegacy binds an unlinked target row to a legacy id.
func (r *runner) adoptLegacy(table string, id, legacyID int64) (bool, error) {
	res, err := r.tx.ExecContext(r.ctx,
		"UPDATE `"+table+"` SET legacy_id = ? WHERE id = ? AND legacy_id IS NULL", legacyID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func isDupKey(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// ---------------------------------------------------------------------------
// Value formatting helpers
// ---------------------------------------------------------------------------

const dbTimeLayout = "2006-01-02 15:04:05.000000"

func dbTime(t time.Time) string {
	return t.UTC().Format(dbTimeLayout)
}

func nilOrString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nilOrTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return dbTime(t)
}

func optionalTime(v int64) any {
	if v <= 0 {
		return nil
	}
	return dbTime(time.Unix(v, 0).UTC())
}

func nullableInt64(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func nullableIDFromMap(m map[int64]int64, legacyID int64) any {
	if legacyID <= 0 {
		return nil
	}
	if id := m[legacyID]; id > 0 {
		return id
	}
	return nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	if len(b)*2 > 32 {
		b = b[:16]
	}
	return hex.EncodeToString(b)
}

// normalizePlayToken preserves an existing 32-char play token or generates a
// fresh one when empty. Longer tokens are truncated to the target CHAR(32).
func normalizePlayToken(raw string) (token string, truncated bool) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return randomHex(16), false
	}
	if len(t) > 32 {
		return t[:32], true
	}
	return t, false
}

// parseStringList parses a legacy JSON array of strings (falling back to a
// comma separated list).
func parseStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	raw = strings.Trim(raw, "[]")
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(strings.Trim(strings.TrimSpace(part), `"'`)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// canonicalSetKey builds an order-independent key for a list of IDs.
func canonicalSetKey(ids []int64) string {
	if len(ids) == 0 {
		return ""
	}
	uniq := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			uniq[id] = true
		}
	}
	sorted := sortedKeys(uniq)
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = fmt.Sprintf("%d", id)
	}
	return strings.Join(parts, ",")
}

// parseIntOrString parses a legacy JSON value that may be numeric or string.
func parseFloatAny(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		f, err := parseFloatLoose(x)
		return f, err == nil
	case []byte:
		f, err := parseFloatLoose(string(x))
		return f, err == nil
	}
	return 0, false
}

func parseFloatLoose(s string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

// parseDurationSeconds parses "HH:MM:SS" or "MM:SS" into seconds.
func parseDurationSeconds(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0
	}
	var total int64
	for _, p := range parts {
		n, ok := parseIntLoose(p)
		if !ok || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return total
}

// lookupFold fetches the first present key from a JSON object, ignoring case
// and underscores.
func lookupFold(m map[string]any, keys ...string) (any, bool) {
	for _, want := range keys {
		for k, v := range m {
			if normalizeKey(k) == normalizeKey(want) && v != nil {
				return v, true
			}
		}
	}
	return nil, false
}

// convertPassword normalizes a legacy password hash and updates diagnostics.
func (r *runner) convertPassword(raw string) string {
	hash, kind := TransformLegacyPassword(raw)
	switch kind {
	case "plain":
		r.plainPasswordCount++
	case "empty":
		r.emptyPasswordCount++
	case "unsupported":
		r.unsupportedHashes++
	}
	return hash
}

// noteRuntimeState reports legacy runtime tables that are intentionally not
// migrated (streamd starts with a clean process table).
func (r *runner) noteRuntimeState() {
	var parts []string
	for _, table := range []string{"streams_sys", "user_activity_now", "user_activity"} {
		exists, err := tableExists(r.ctx, r.src, table)
		if err != nil || !exists {
			continue
		}
		var n int64
		if err := r.src.QueryRowContext(r.ctx, "SELECT COUNT(*) FROM `"+table+"`").Scan(&n); err != nil {
			continue
		}
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", table, n))
		}
	}
	if len(parts) > 0 {
		r.repo.Notes = append(r.repo.Notes, "legacy runtime state was not imported ("+strings.Join(parts, ", ")+"); active sessions and stream processes start clean")
	}
}

// normalizeKey folds a JSON key to lower-case alphanumerics.
func normalizeKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
	}
	return b.String()
}

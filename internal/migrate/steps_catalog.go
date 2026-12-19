package migrate

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// stream_categories -> categories
// ---------------------------------------------------------------------------

func (r *runner) migrateCategories() error {
	sec := r.section("categories")
	legacyByID, err := r.loadLegacyMap("categories")
	if err != nil {
		return err
	}
	type parentLink struct {
		id           int64
		parentLegacy int64
	}
	var parents []parentLink

	_, err = r.eachLegacy("stream_categories", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.categoryMap[legacyID] = id
			sec.Skipped++
			var ctype string
			if err := r.tx.QueryRowContext(r.ctx, `SELECT type FROM categories WHERE id = ?`, id).Scan(&ctype); err == nil {
				r.categoryTypes[id] = ctype
			}
			if p := mInt(row, "parent_id"); p > 0 {
				parents = append(parents, parentLink{id, p})
			}
			return nil
		}
		name := strings.TrimSpace(mStr(row, "category_name"))
		if name == "" {
			name = fmt.Sprintf("Category %d", legacyID)
		}
		name = truncate(name, 191)
		ctype := legacyCategoryType(mStr(row, "category_type"), legacyID, r)
		order := int(mInt(row, "cat_order"))
		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO categories (legacy_id, name, type, parent_id, sort_order) VALUES (?, ?, ?, NULL, ?)`,
			legacyID, name, ctype, order)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("stream_categories %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.categoryMap[legacyID] = id
		r.categoryTypes[id] = ctype
		if p := mInt(row, "parent_id"); p > 0 {
			parents = append(parents, parentLink{id, p})
		}
		sec.Inserted++
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range parents {
		pid := r.categoryMap[p.parentLegacy]
		if pid <= 0 || pid == p.id {
			continue
		}
		if _, err := r.tx.ExecContext(r.ctx, `UPDATE categories SET parent_id = ? WHERE id = ?`, pid, p.id); err != nil {
			return err
		}
	}
	return nil
}

func legacyCategoryType(raw string, legacyID int64, r *runner) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "live", "created_live":
		return "live"
	case "radio", "radio_streams":
		return "radio"
	case "movie", "movies", "vod":
		return "vod"
	case "series":
		return "series"
	}
	s := strings.ToLower(raw)
	switch {
	case strings.Contains(s, "series"):
		return "series"
	case strings.Contains(s, "movie"), strings.Contains(s, "vod"):
		return "vod"
	}
	r.warnf("stream_categories %d has unknown category_type %q; mapped to live", legacyID, raw)
	return "live"
}

// ---------------------------------------------------------------------------
// streaming_servers -> servers
// ---------------------------------------------------------------------------

func (r *runner) migrateServers() error {
	sec := r.section("servers")
	legacyByID, err := r.loadLegacyMap("servers")
	if err != nil {
		return err
	}
	var mainID sql.NullInt64
	_ = r.tx.QueryRowContext(r.ctx, `SELECT id FROM servers WHERE is_main = 1 ORDER BY id LIMIT 1`).Scan(&mainID)

	_, err = r.eachLegacy("streaming_servers", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.serverMap[legacyID] = id
			sec.Skipped++
			return nil
		}

		name := strings.TrimSpace(mStr(row, "server_name"))
		if name == "" {
			name = fmt.Sprintf("Server %d", legacyID)
		}
		name = truncate(name, 128)
		host := strings.TrimSpace(mStr(row, "server_ip"))
		if host == "" {
			host = strings.TrimSpace(mStr(row, "domain_name"))
		}
		if host == "" {
			host = "127.0.0.1"
		}
		host = truncate(host, 255)
		httpPort := int(mInt(row, "http_broadcast_port"))
		if httpPort <= 0 || httpPort > 65535 {
			httpPort = 8080
		}
		httpsPort := int(mInt(row, "https_broadcast_port"))
		if httpsPort <= 0 || httpsPort > 65535 {
			httpsPort = 8443
		}
		rtmpPort := int(mInt(row, "rtmp_port"))
		if rtmpPort <= 0 || rtmpPort > 65535 {
			rtmpPort = 8880
		}

		// Adopt a bootstrap-seeded row occupying the same primary key (id=1) or
		// an unlinked row with the same host and HTTP port.
		existingID, existingLegacy := r.findAdoptableServer(legacyID, host, httpPort)
		if existingID > 0 && existingLegacy == 0 {
			var curMain bool
			_ = r.tx.QueryRowContext(r.ctx, `SELECT is_main FROM servers WHERE id = ?`, existingID).Scan(&curMain)
			keepMain := curMain || !mainID.Valid
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE servers SET legacy_id = ?, name = ?, host = ?, http_port = ?, https_port = ?, rtmp_port = ?, is_main = ? WHERE id = ?`,
				legacyID, name, host, httpPort, httpsPort, rtmpPort, boolToInt(keepMain), existingID); err != nil {
				return err
			}
			r.serverMap[legacyID] = existingID
			if keepMain {
				mainID = sql.NullInt64{Int64: existingID, Valid: true}
			}
			sec.Updated++
			return nil
		}

		isMain := !mainID.Valid
		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO servers (legacy_id, name, host, http_port, https_port, rtmp_port, is_main, status)
VALUES (?, ?, ?, ?, ?, ?, ?, 'offline')`,
			legacyID, name, host, httpPort, httpsPort, rtmpPort, boolToInt(isMain))
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("streaming_servers %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.serverMap[legacyID] = id
		if isMain {
			mainID = sql.NullInt64{Int64: id, Valid: true}
		}
		sec.Inserted++
		return nil
	})
	if err != nil {
		return err
	}
	if sec.Source > 0 {
		r.repo.Notes = append(r.repo.Notes, "migrated servers start in 'offline' state until streamd agents send heartbeats")
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// findAdoptableServer looks for an unlinked target server row matching the
// legacy primary key or the same host/http_port pair.
func (r *runner) findAdoptableServer(legacyID int64, host string, httpPort int) (int64, int64) {
	var id, legacy int64
	err := r.tx.QueryRowContext(r.ctx, `SELECT id, COALESCE(legacy_id, 0) FROM servers WHERE id = ?`, legacyID).Scan(&id, &legacy)
	if err == nil {
		return id, legacy
	}
	err = r.tx.QueryRowContext(r.ctx, `
SELECT id, COALESCE(legacy_id, 0) FROM servers WHERE host = ? AND http_port = ? ORDER BY id LIMIT 1`,
		host, httpPort).Scan(&id, &legacy)
	if err == nil {
		return id, legacy
	}
	return 0, 0
}

// ---------------------------------------------------------------------------
// transcoding_profiles -> transcoding_profiles
// ---------------------------------------------------------------------------

type profileValues struct {
	VideoCodec   string
	AudioCodec   string
	VideoBitrate int
	AudioBitrate int
	Width        int
	Height       int
	Preset       string
}

func (r *runner) migrateTranscodingProfiles() error {
	sec := r.section("transcoding_profiles")
	legacyByID, err := r.loadLegacyMap("transcoding_profiles")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("transcoding_profiles", "name")
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("transcoding_profiles", " ORDER BY profile_id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "profile_id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.profileMap[legacyID] = id
			sec.Skipped++
			return nil
		}
		p := decodeTranscodeOptions(mStr(row, "profile_options"))
		baseName := strings.TrimSpace(mStr(row, "profile_name"))
		if baseName == "" {
			baseName = fmt.Sprintf("Profile %d", legacyID)
		}
		name := truncate(baseName, 128)
		existing, found := names[nameKey(name)]
		var rowID int64
		inserted := false
		switch {
		case found && !existing.legacyID.Valid:
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE transcoding_profiles SET legacy_id = ?, name = ?, video_codec = ?, audio_codec = ?,
  video_bitrate_kbps = ?, audio_bitrate_kbps = ?, width = ?, height = ?, preset = ? WHERE id = ?`,
				legacyID, name, p.VideoCodec, p.AudioCodec, p.VideoBitrate, p.AudioBitrate, p.Width, p.Height, p.Preset, existing.id); err != nil {
				return err
			}
			rowID = existing.id
			names[nameKey(name)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Updated++
		case found:
			name = uniqueName(baseName, fmt.Sprintf("legacy %d", legacyID), 128, func(s string) bool { return taken(names, s) })
			inserted = true
		default:
			inserted = true
		}
		if inserted {
			res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO transcoding_profiles (legacy_id, name, video_codec, audio_codec, video_bitrate_kbps, audio_bitrate_kbps, width, height, preset)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				legacyID, name, p.VideoCodec, p.AudioCodec, p.VideoBitrate, p.AudioBitrate, p.Width, p.Height, p.Preset)
			if err != nil {
				if isDupKey(err) {
					sec.Failed++
					r.warnf("transcoding_profiles %d could not be imported: %v", legacyID, err)
					return nil
				}
				return err
			}
			rowID, _ = res.LastInsertId()
			names[nameKey(name)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Inserted++
		}
		r.profileMap[legacyID] = rowID
		return nil
	})
	return err
}

func decodeTranscodeOptions(raw string) profileValues {
	p := profileValues{
		VideoCodec:   "libx264",
		AudioCodec:   "aac",
		VideoBitrate: 2000,
		AudioBitrate: 128,
		Preset:       "veryfast",
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return p
	}
	var opts map[string]any
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		return p
	}
	norm := make(map[string]string, len(opts))
	for k, v := range opts {
		ks := normalizeKey(k)
		vs := strings.TrimSpace(stringFromAny(v))
		if ks != "" && vs != "" {
			norm[ks] = vs
		}
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := norm[normalizeKey(k)]; ok {
				return v
			}
		}
		return ""
	}
	if v := get("vcodec", "cv", "codecv", "c:v"); v != "" {
		p.VideoCodec = normalizeVideoCodec(v)
	}
	if v := get("acodec", "ca", "codeca", "c:a"); v != "" {
		p.AudioCodec = normalizeAudioCodec(v)
	}
	if v := get("b:v", "vb", "bv", "video_bitrate", "vbitrate"); v != "" {
		if n, ok := parseBitrateKbps(v); ok {
			p.VideoBitrate = n
		}
	}
	if v := get("b:a", "ab", "ba", "audio_bitrate", "abitrate"); v != "" {
		if n, ok := parseBitrateKbps(v); ok {
			p.AudioBitrate = n
		}
	}
	if v := get("preset"); v != "" {
		p.Preset = truncate(strings.ToLower(v), 32)
	}
	if v := get("s", "size", "resolution"); v != "" {
		if w, h, ok := parseDimension(v); ok {
			p.Width, p.Height = w, h
		}
	}
	if v := get("width"); v != "" {
		if n, ok := parseIntLoose(v); ok && n > 0 {
			p.Width = clampInt(int(n), 0, 7680)
		}
	}
	if v := get("height"); v != "" {
		if n, ok := parseIntLoose(v); ok && n > 0 {
			p.Height = clampInt(int(n), 0, 4320)
		}
	}
	if v := get("vf", "filter:v", "filter", "scale"); v != "" {
		if w, h, ok := parseScaleFilter(v); ok {
			p.Width, p.Height = w, h
		}
	}
	return p
}

func normalizeVideoCodec(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	switch s {
	case "h264", "avc", "x264", "libx264":
		return "libx264"
	case "h265", "hevc", "x265", "libx265":
		return "libx265"
	case "":
		return "libx264"
	}
	return truncate(s, 32)
}

func normalizeAudioCodec(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" {
		return "aac"
	}
	return truncate(s, 32)
}

func parseBitrateKbps(v string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(v))
	s = strings.TrimSuffix(s, "bps")
	mult := 1
	switch {
	case strings.HasSuffix(s, "k"):
		s = strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		s = strings.TrimSuffix(s, "m")
		mult = 1000
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f <= 0 {
		return 0, false
	}
	n := int(math.Round(f * float64(mult)))
	if n < 16 {
		n = 16
	}
	if n > 100000 {
		n = 100000
	}
	return n, true
}

func parseDimension(v string) (int, int, bool) {
	s := strings.ToLower(strings.TrimSpace(v))
	s = strings.ReplaceAll(s, "*", "x")
	s = strings.ReplaceAll(s, ":", "x")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, ok1 := parseIntLoose(parts[0])
	h, ok2 := parseIntLoose(parts[1])
	if !ok1 || !ok2 || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return clampInt(int(w), 0, 7680), clampInt(int(h), 0, 4320), true
}

func parseScaleFilter(v string) (int, int, bool) {
	s := strings.ToLower(strings.TrimSpace(v))
	idx := strings.Index(s, "scale=")
	if idx < 0 {
		return parseDimension(s)
	}
	rest := s[idx+len("scale="):]
	if cut := strings.IndexAny(rest, ",: "); cut >= 0 && !strings.Contains(rest[:cut], "x") {
		return 0, 0, false
	}
	s = rest
	// strip trailing filter options (",flags=...")
	if cut := strings.Index(s, ","); cut >= 0 {
		s = s[:cut]
	}
	if cut := strings.Index(s, ":"); cut >= 0 {
		// scale=w=1280:h=720
		wPart, hPart := s[:cut], s[cut+1:]
		w, ok1 := parseIntLoose(strings.TrimPrefix(wPart, "w="))
		h, ok2 := parseIntLoose(strings.TrimPrefix(hPart, "h="))
		if ok1 && ok2 && w > 0 && h > 0 {
			return clampInt(int(w), 0, 7680), clampInt(int(h), 0, 4320), true
		}
		return 0, 0, false
	}
	w, h, ok := parseDimension(s)
	if !ok {
		return 0, 0, false
	}
	return w, h, true
}

// ---------------------------------------------------------------------------
// bouquets -> bouquets (+ deferred bouquet_items / bouquet_series)
// ---------------------------------------------------------------------------

func (r *runner) migrateBouquets() error {
	sec := r.section("bouquets")
	legacyByID, err := r.loadLegacyMap("bouquets")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("bouquets", "name")
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("bouquets", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		channels := parseIDList(mStr(row, "bouquet_channels"))
		seriesIDs := parseIDList(mStr(row, "bouquet_series"))
		if id, ok := legacyByID[legacyID]; ok {
			r.bouquetMap[legacyID] = id
			r.wantBouquetChannels[id] = append([]int64(nil), channels...)
			r.wantBouquetSeries[id] = append([]int64(nil), seriesIDs...)
			sec.Skipped++
			return nil
		}
		baseName := strings.TrimSpace(mStr(row, "bouquet_name"))
		if baseName == "" {
			baseName = fmt.Sprintf("Bouquet %d", legacyID)
		}
		name := truncate(baseName, 191)
		if existing, found := names[nameKey(name)]; found && !existing.legacyID.Valid {
			if _, err := r.tx.ExecContext(r.ctx, `UPDATE bouquets SET legacy_id = ? WHERE id = ?`, legacyID, existing.id); err != nil {
				return err
			}
			r.bouquetMap[legacyID] = existing.id
			names[nameKey(name)] = nameRow{id: existing.id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			r.wantBouquetChannels[existing.id] = append([]int64(nil), channels...)
			r.wantBouquetSeries[existing.id] = append([]int64(nil), seriesIDs...)
			sec.Updated++
			return nil
		}
		if taken(names, name) {
			name = uniqueName(baseName, fmt.Sprintf("legacy %d", legacyID), 191, func(s string) bool { return taken(names, s) })
			r.warnf("bouquets %d name %q already exists; imported as %q", legacyID, baseName, name)
		}
		res, err := r.tx.ExecContext(r.ctx, `INSERT INTO bouquets (legacy_id, name) VALUES (?, ?)`, legacyID, name)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("bouquets %d could not be imported (name %q)", legacyID, name)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.bouquetMap[legacyID] = id
		names[nameKey(name)] = nameRow{id: id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
		r.wantBouquetChannels[id] = append([]int64(nil), channels...)
		r.wantBouquetSeries[id] = append([]int64(nil), seriesIDs...)
		sec.Inserted++
		return nil
	})
	return err
}

// ---------------------------------------------------------------------------
// packages -> packages + package_bouquets
// ---------------------------------------------------------------------------

func (r *runner) migratePackages() error {
	sec := r.section("packages")
	legacyByID, err := r.loadLegacyMap("packages")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("packages", "name")
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("packages", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		bouquetIDs := r.mapLegacyIDs(parseIDList(mStr(row, "bouquets")), r.bouquetMap, fmt.Sprintf("packages %d", legacyID), "bouquet")
		if id, ok := legacyByID[legacyID]; ok {
			r.packageMap[legacyID] = id
			sec.Skipped++
			for _, bid := range bouquetIDs {
				if _, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO package_bouquets (package_id, bouquet_id) VALUES (?, ?)`, id, bid); err != nil {
					return err
				}
			}
			return nil
		}
		trial := mInt(row, "is_trial") != 0
		days := packageDurationDays(row, trial)
		maxConn := clampInt(int(mInt(row, "max_connections")), 1, 10000)
		baseName := strings.TrimSpace(mStr(row, "package_name"))
		if baseName == "" {
			baseName = fmt.Sprintf("Package %d", legacyID)
		}
		name := truncate(baseName, 191)
		if existing, found := names[nameKey(name)]; found && !existing.legacyID.Valid {
			// Adopt an unlinked package with the same name so its id (and any
			// existing subscriber references) survive the migration.
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE packages SET legacy_id = ?, max_connections = ?, duration_days = ?, is_trial = ? WHERE id = ?`,
				legacyID, maxConn, days, trial, existing.id); err != nil {
				return err
			}
			r.packageMap[legacyID] = existing.id
			names[nameKey(name)] = nameRow{id: existing.id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			for _, bid := range bouquetIDs {
				if _, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO package_bouquets (package_id, bouquet_id) VALUES (?, ?)`, existing.id, bid); err != nil {
					return err
				}
			}
			sec.Updated++
			return nil
		}
		if taken(names, name) {
			name = uniqueName(baseName, fmt.Sprintf("legacy %d", legacyID), 191, func(s string) bool { return taken(names, s) })
			r.warnf("packages %d name %q already exists; imported as %q", legacyID, baseName, name)
		}
		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO packages (legacy_id, name, max_connections, duration_days, is_trial) VALUES (?, ?, ?, ?, ?)`,
			legacyID, name, maxConn, days, trial)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("packages %d could not be imported (name %q)", legacyID, name)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.packageMap[legacyID] = id
		names[nameKey(name)] = nameRow{id: id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
		for _, bid := range bouquetIDs {
			if _, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO package_bouquets (package_id, bouquet_id) VALUES (?, ?)`, id, bid); err != nil {
				return err
			}
		}
		sec.Inserted++
		return nil
	})
	if err != nil {
		return err
	}
	return r.loadPackageSetIndex()
}

// mapLegacyIDs translates legacy ids through a map, dropping unknown ids and
// deduplicating the result.
func (r *runner) mapLegacyIDs(ids []int64, m map[int64]int64, context, what string) []int64 {
	if len(ids) == 0 {
		return nil
	}
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, legacyID := range ids {
		newID := m[legacyID]
		if newID <= 0 {
			r.warnf("%s references unknown legacy %s %d", context, what, legacyID)
			continue
		}
		if seen[newID] {
			continue
		}
		seen[newID] = true
		out = append(out, newID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// loadPackageSetIndex builds key(bouquet id set) -> package id from all target
// packages that have at least one bouquet. This lets subscriber migration reuse
// an existing package with exactly the same bouquet set.
func (r *runner) loadPackageSetIndex() error {
	rows, err := r.tx.QueryContext(r.ctx, `SELECT package_id, bouquet_id FROM package_bouquets ORDER BY package_id, bouquet_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byPackage := map[int64][]int64{}
	var order []int64
	for rows.Next() {
		var pkgID, bouquetID int64
		if err := rows.Scan(&pkgID, &bouquetID); err != nil {
			return err
		}
		if _, ok := byPackage[pkgID]; !ok {
			order = append(order, pkgID)
		}
		byPackage[pkgID] = append(byPackage[pkgID], bouquetID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, pkgID := range order {
		key := canonicalSetKey(byPackage[pkgID])
		if key == "" {
			continue
		}
		if _, exists := r.packageBouquetSet[key]; !exists {
			r.packageBouquetSet[key] = pkgID
		}
	}
	return nil
}

func packageDurationDays(row map[string]any, trial bool) int {
	var n int64
	var unit string
	if trial {
		n = mInt(row, "trial_duration")
		unit = mStr(row, "trial_duration_in")
	} else {
		n = mInt(row, "official_duration")
		unit = mStr(row, "official_duration_in")
	}
	if n <= 0 {
		return 30
	}
	days := durationToDays(n, unit)
	if days <= 0 {
		days = 1
	}
	if days > 36500 {
		days = 36500
	}
	return int(days)
}

func durationToDays(n int64, unit string) int64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "", "day", "days":
		return n
	case "week", "weeks":
		return n * 7
	case "month", "months":
		return n * 30
	case "year", "years":
		return n * 365
	case "hour", "hours":
		if d := ceilDiv(n, 24); d > 0 {
			return d
		}
		return 1
	case "minute", "minutes":
		if d := ceilDiv(n, 1440); d > 0 {
			return d
		}
		return 1
	}
	return n
}

// ---------------------------------------------------------------------------
// streams -> streams (+ vod_details for movies, episodes pending for type=5)
// ---------------------------------------------------------------------------

func (r *runner) migrateStreams() error {
	sec := r.section("streams")
	secVod := r.section("vod_details")
	legacyByID, err := r.loadLegacyMap("streams")
	if err != nil {
		return err
	}
	typeKeys := r.loadLegacyStreamTypes()
	r.onDemand = r.loadLegacyOnDemand()

	_, err = r.eachLegacy("streams", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		r.legacyStreams[legacyID] = row
		r.streamOrder = append(r.streamOrder, legacyID)

		rawType := mInt(row, "type")
		key := typeKeys[int(rawType)]
		if key == "" {
			r.warnf("streams %d has unknown type %d; treated as live", legacyID, rawType)
			key = "live"
		}
		if key == "series" {
			r.seriesStreamRows++
			if id, ok := legacyByID[legacyID]; ok {
				r.streamMap[legacyID] = id
			}
			sec.Skipped++
			return nil
		}
		targetType := "live"
		switch key {
		case "movie":
			targetType = "vod"
		case "radio", "radio_streams":
			targetType = "radio"
		case "live", "created_live":
			targetType = "live"
		default:
			r.warnf("streams %d has unknown legacy type key %q; treated as live", legacyID, key)
		}

		name := strings.TrimSpace(mStr(row, "stream_display_name"))
		if name == "" {
			name = fmt.Sprintf("Stream %d", legacyID)
			r.warnf("streams %d has no name; using %q", legacyID, name)
		}
		name = truncate(name, 255)

		if existingID, ok := legacyByID[legacyID]; ok {
			r.streamMap[legacyID] = existingID
			sec.Skipped++
			if targetType == "vod" {
				if err := r.ensureVODDetails(secVod, existingID, row); err != nil {
					return err
				}
			}
			return nil
		}

		var categoryID any
		if catLegacy := mInt(row, "category_id"); catLegacy > 0 {
			if cid := r.categoryMap[catLegacy]; cid > 0 {
				categoryID = cid
			} else {
				r.warnf("streams %d references unknown category %d; left uncategorised", legacyID, catLegacy)
			}
		}
		var serverID any
		if loc := mInt(row, "created_channel_location"); loc > 0 {
			if sid := r.serverMap[loc]; sid > 0 {
				serverID = sid
			}
		}
		var profileID any
		if pl := mInt(row, "transcode_profile_id"); pl > 0 {
			if pid := r.profileMap[pl]; pid > 0 {
				profileID = pid
			} else {
				r.warnf("streams %d references unknown transcoding profile %d; left untranscoded", legacyID, pl)
			}
		}
		tvDays := clampInt(int(mInt(row, "tv_archive_duration")), 0, 30)
		tvArchive := tvDays > 0
		onDemand := r.onDemand[legacyID]

		sources := parseSources(mStr(row, "stream_source"))
		sourceURL := ""
		if len(sources) > 0 {
			sourceURL = sources[0]
			if len(sources) > 1 {
				r.warnf("streams %d has %d sources; only the first source was imported", legacyID, len(sources))
			}
		} else {
			r.warnf("streams %d has no stream_source", legacyID)
		}
		var logo any
		if s := truncate(strings.TrimSpace(mStr(row, "stream_icon")), 512); s != "" {
			logo = s
		}
		var epgChannel any
		if s := truncate(strings.TrimSpace(mStr(row, "channel_id")), 128); s != "" {
			epgChannel = s
		}
		created := optionalTime(mInt(row, "added"))
		if created == nil {
			created = dbTime(r.now)
		}

		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO streams (legacy_id, name, type, category_id, server_id, transcode_profile_id,
  on_demand, tv_archive, tv_archive_duration, source_url, logo_url, epg_channel_id, enabled, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
			legacyID, name, targetType, categoryID, serverID, profileID,
			onDemand, tvArchive, tvDays, sourceURL, logo, epgChannel, created)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("streams %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.streamMap[legacyID] = id
		sec.Inserted++
		if targetType == "vod" {
			if err := r.ensureVODDetails(secVod, id, row); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

func (r *runner) loadLegacyStreamTypes() map[int]string {
	out := map[int]string{1: "live", 2: "movie", 3: "created_live", 4: "radio_streams", 5: "series"}
	exists, err := tableExists(r.ctx, r.src, "streams_types")
	if err != nil || !exists {
		return out
	}
	rows, err := r.src.QueryContext(r.ctx, `SELECT type_id, type_key FROM streams_types`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			continue
		}
		if key = strings.TrimSpace(key); key != "" {
			out[id] = key
		}
	}
	return out
}

func (r *runner) loadLegacyOnDemand() map[int64]bool {
	out := map[int64]bool{}
	exists, err := tableExists(r.ctx, r.src, "streams_sys")
	if err != nil || !exists {
		return out
	}
	rows, err := r.src.QueryContext(r.ctx, `SELECT stream_id, MAX(on_demand) FROM streams_sys GROUP BY stream_id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var streamID int64
		var onDemand int64
		if err := rows.Scan(&streamID, &onDemand); err != nil {
			continue
		}
		if onDemand != 0 {
			out[streamID] = true
		}
	}
	return out
}

type movieInfo struct {
	Container      string
	Rating         float64
	Rating5        float64
	Plot           any
	Cast           any
	Director       string
	Genre          string
	ReleaseDate    string
	DurationSecs   int64
	TmdbID         string
	YoutubeTrailer string
	Backdrop       string
	IsAdult        bool
	AddedAt        any
}

// decodeMovieInfo parses the legacy movie_propeties JSON blob on streams rows.
func decodeMovieInfo(row map[string]any) movieInfo {
	props := map[string]any{}
	raw := strings.TrimSpace(mStr(row, "movie_propeties", "movie_properties"))
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &props); err != nil {
			props = map[string]any{}
		}
	}
	get := func(keys ...string) (any, bool) { return lookupFold(props, keys...) }
	str := func(keys ...string) string {
		if v, ok := get(keys...); ok {
			return strings.TrimSpace(stringFromAny(v))
		}
		return ""
	}
	num := func(keys ...string) (float64, bool) {
		if v, ok := get(keys...); ok {
			return parseFloatAny(v)
		}
		return 0, false
	}

	info := movieInfo{Container: "mp4", AddedAt: optionalTime(mInt(row, "added"))}
	if c := str("container_extension", "container"); c != "" {
		info.Container = c
	} else if c := strings.TrimSpace(mStr(row, "target_container")); c != "" {
		info.Container = c
	}
	info.Container = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(info.Container)), ".")
	if info.Container == "" {
		info.Container = "mp4"
	}
	info.Container = truncate(info.Container, 16)

	if v, ok := num("rating"); ok {
		info.Rating = clampFloat(round1(v), 0, 10)
	}
	if v, ok := num("rating_5based"); ok {
		info.Rating5 = clampFloat(round2(v), 0, 5)
	} else if info.Rating > 0 {
		info.Rating5 = clampFloat(round2(info.Rating/2), 0, 5)
	}
	if s := str("plot", "description"); s != "" {
		info.Plot = truncate(s, 16000)
	}
	if s := str("cast", "actors"); s != "" {
		info.Cast = truncate(s, 16000)
	}
	info.Director = truncate(str("director"), 255)
	info.Genre = truncate(str("genre", "genres"), 255)
	info.ReleaseDate = truncate(str("releaseDate", "release_date", "releasedate"), 32)
	if v, ok := num("duration_secs"); ok && v > 0 {
		info.DurationSecs = int64(v)
	} else if d := str("duration"); d != "" {
		info.DurationSecs = parseDurationSeconds(d)
	}
	if info.DurationSecs < 0 {
		info.DurationSecs = 0
	}
	if info.DurationSecs > math.MaxUint32 {
		info.DurationSecs = math.MaxUint32
	}
	info.TmdbID = truncate(str("tmdb_id", "tmdbid"), 64)
	info.YoutubeTrailer = truncate(str("youtube_trailer", "trailer"), 255)
	info.Backdrop = truncate(str("backdrop_path", "backdrop"), 512)
	if v, ok := get("is_adult"); ok {
		switch x := v.(type) {
		case bool:
			info.IsAdult = x
		case float64:
			info.IsAdult = x != 0
		case string:
			n, _ := parseIntLoose(x)
			info.IsAdult = n != 0 || strings.EqualFold(strings.TrimSpace(x), "true")
		}
	} else if strings.Contains(strings.ToLower(info.Genre), "adult") {
		info.IsAdult = true
	}
	return info
}

func (r *runner) ensureVODDetails(sec *Section, streamID int64, row map[string]any) error {
	sec.Source++
	info := decodeMovieInfo(row)
	res, err := r.tx.ExecContext(r.ctx, `
INSERT IGNORE INTO vod_details (stream_id, container_extension, rating, rating_5based, plot, cast_list,
  director, genre, release_date, duration_secs, tmdb_id, youtube_trailer, backdrop_url, is_adult, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		streamID, info.Container, info.Rating, info.Rating5, info.Plot, info.Cast,
		info.Director, info.Genre, info.ReleaseDate, info.DurationSecs, info.TmdbID, info.YoutubeTrailer,
		info.Backdrop, info.IsAdult, info.AddedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		sec.Inserted++
	} else {
		sec.Skipped++
	}
	return nil
}

func stringFromAny(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case []any:
		parts := make([]string, 0, len(x))
		for _, it := range x {
			if s := strings.TrimSpace(stringFromAny(it)); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ---------------------------------------------------------------------------
// bouquet_items / bouquet_series
// ---------------------------------------------------------------------------

func (r *runner) fillBouquetItems() error {
	sec := r.section("bouquet_items")
	for _, bouquetID := range sortedKeys(r.wantBouquetChannels) {
		for _, legacyStreamID := range r.wantBouquetChannels[bouquetID] {
			sec.Source++
			streamID := r.streamMap[legacyStreamID]
			if streamID <= 0 {
				sec.Skipped++
				continue
			}
			res, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO bouquet_items (bouquet_id, stream_id) VALUES (?, ?)`, bouquetID, streamID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				sec.Inserted++
			} else {
				sec.Skipped++
			}
		}
	}
	return nil
}

func (r *runner) fillBouquetSeries() error {
	sec := r.section("bouquet_series")
	for _, bouquetID := range sortedKeys(r.wantBouquetSeries) {
		for _, legacySeriesID := range r.wantBouquetSeries[bouquetID] {
			sec.Source++
			seriesID := r.seriesMap[legacySeriesID]
			if seriesID <= 0 {
				sec.Skipped++
				continue
			}
			res, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO bouquet_series (bouquet_id, series_id) VALUES (?, ?)`, bouquetID, seriesID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				sec.Inserted++
			} else {
				sec.Skipped++
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// series -> series + seasons
// ---------------------------------------------------------------------------

func (r *runner) migrateSeries() error {
	sec := r.section("series")
	r.secSeasons = r.section("seasons")
	legacyByID, err := r.loadLegacyMap("series")
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("series", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.seriesMap[legacyID] = id
			sec.Skipped++
			r.ensureLegacySeasons(id, mStr(row, "seasons"))
			return nil
		}

		name := strings.TrimSpace(mStr(row, "title"))
		if name == "" {
			name = fmt.Sprintf("Series %d", legacyID)
		}
		name = truncate(name, 255)

		var categoryID any
		if catLegacy := mInt(row, "category_id"); catLegacy > 0 {
			if cid := r.categoryMap[catLegacy]; cid > 0 {
				if r.categoryTypes[cid] == "series" {
					categoryID = cid
				} else {
					r.warnf("series %d references category %d of type %q; left uncategorised", legacyID, catLegacy, r.categoryTypes[cid])
				}
			} else {
				r.warnf("series %d references unknown category %d; left uncategorised", legacyID, catLegacy)
			}
		}

		rating := clampFloat(round1(mFloat(row, "rating")), 0, 10)
		rating5 := 0.0
		if rating > 0 {
			rating5 = clampFloat(round2(rating/2), 0, 5)
		}
		cover := strings.TrimSpace(mStr(row, "cover"))
		if cover == "" {
			cover = strings.TrimSpace(mStr(row, "cover_big"))
		}
		cover = truncate(cover, 512)
		backdrop := truncate(strings.TrimSpace(mStr(row, "backdrop_path")), 512)
		var plot any
		if s := truncate(mStr(row, "plot"), 16000); s != "" {
			plot = s
		}
		var castList any
		if s := truncate(mStr(row, "cast"), 16000); s != "" {
			castList = s
		}
		director := truncate(mStr(row, "director"), 255)
		genre := truncate(mStr(row, "genre"), 255)
		releaseDate := truncate(mStr(row, "releaseDate", "release_date"), 32)
		trailer := truncate(mStr(row, "youtube_trailer"), 255)
		runTime := ""
		if n := mInt(row, "episode_run_time"); n > 0 {
			runTime = strconv.FormatInt(n, 10)
		}

		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO series (legacy_id, name, category_id, cover_url, backdrop_url, plot, cast_list, director, genre,
  release_date, rating, rating_5based, youtube_trailer, episode_run_time, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			legacyID, name, categoryID, cover, backdrop, plot, castList, director, genre,
			releaseDate, rating, rating5, trailer, runTime)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("series %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.seriesMap[legacyID] = id
		sec.Inserted++
		r.ensureLegacySeasons(id, mStr(row, "seasons"))
		return nil
	})
	return err
}

type seasonMeta struct {
	number   int
	name     string
	cover    string
	coverBig string
}

// ensureLegacySeasons parses series.seasons JSON and upserts seasons rows.
func (r *runner) ensureLegacySeasons(seriesID int64, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return
	}
	byNumber := map[int]seasonMeta{}
	add := func(m seasonMeta) {
		if m.number < 0 || m.number > 100000 {
			return
		}
		if prev, ok := byNumber[m.number]; ok {
			if prev.name == "" && m.name != "" {
				prev.name = m.name
			}
			if prev.cover == "" && m.cover != "" {
				prev.cover = m.cover
			}
			if prev.coverBig == "" && m.coverBig != "" {
				prev.coverBig = m.coverBig
			}
			byNumber[m.number] = prev
			return
		}
		byNumber[m.number] = m
	}

	var items []any
	if err := json.Unmarshal([]byte(raw), &items); err == nil {
		for _, it := range items {
			switch x := it.(type) {
			case float64:
				add(seasonMeta{number: int(x)})
			case string:
				if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
					add(seasonMeta{number: n})
				}
			case map[string]any:
				m := seasonMeta{}
				if v, ok := lookupFold(x, "season_number", "season_num", "number", "season"); ok {
					if f, ok := parseFloatAny(v); ok {
						m.number = int(f)
					}
				}
				if v, ok := lookupFold(x, "name", "season_name", "title"); ok {
					m.name = strings.TrimSpace(stringFromAny(v))
				}
				if v, ok := lookupFold(x, "cover", "cover_url", "poster"); ok {
					m.cover = truncate(strings.TrimSpace(stringFromAny(v)), 512)
				}
				if v, ok := lookupFold(x, "cover_big", "cover_big_url"); ok {
					m.coverBig = truncate(strings.TrimSpace(stringFromAny(v)), 512)
				}
				add(m)
			}
		}
	} else {
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			r.warnf("series %d has unparsable seasons JSON; seasons skipped", seriesID)
			return
		}
		for k, v := range obj {
			n, err := strconv.Atoi(strings.TrimSpace(k))
			if err != nil {
				continue
			}
			m := seasonMeta{number: n}
			if vm, ok := v.(map[string]any); ok {
				if x, ok := lookupFold(vm, "name", "season_name", "title"); ok {
					m.name = strings.TrimSpace(stringFromAny(x))
				}
				if x, ok := lookupFold(vm, "cover", "cover_url"); ok {
					m.cover = truncate(strings.TrimSpace(stringFromAny(x)), 512)
				}
				if x, ok := lookupFold(vm, "cover_big", "cover_big_url"); ok {
					m.coverBig = truncate(strings.TrimSpace(stringFromAny(x)), 512)
				}
			}
			add(m)
		}
	}
	numbers := make([]int, 0, len(byNumber))
	for n := range byNumber {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	for _, n := range numbers {
		m := byNumber[n]
		if _, err := r.ensureSeason(seriesID, m.number, m.name, m.cover, m.coverBig); err != nil {
			r.warnf("series %d season %d could not be stored: %v", seriesID, m.number, err)
		}
	}
}

// ensureSeason inserts (or reuses) a seasons row and caches its id.
func (r *runner) ensureSeason(seriesID int64, number int, name, cover, coverBig string) (int64, error) {
	if number < 0 {
		number = 0
	}
	key := [2]int64{seriesID, int64(number)}
	if id, ok := r.seasonPairs[key]; ok {
		return id, nil
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Season %d", number)
	}
	res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO seasons (series_id, season_number, name, cover_url, cover_big_url) VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE id = LAST_INSERT_ID(id)`,
		seriesID, number, truncate(name, 255), truncate(cover, 512), truncate(coverBig, 512))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil || id <= 0 {
		if qerr := r.tx.QueryRowContext(r.ctx, `SELECT id FROM seasons WHERE series_id = ? AND season_number = ?`, seriesID, number).Scan(&id); qerr != nil {
			return 0, qerr
		}
	}
	r.seasonPairs[key] = id
	if r.secSeasons != nil {
		r.secSeasons.Source++
		if n, _ := res.RowsAffected(); n == 1 {
			r.secSeasons.Inserted++
		} else {
			r.secSeasons.Skipped++
		}
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// series_episodes -> episodes
// ---------------------------------------------------------------------------

func (r *runner) migrateEpisodes() error {
	sec := r.section("episodes")
	legacyByID, err := r.loadLegacyMap("episodes")
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("series_episodes", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if _, ok := legacyByID[legacyID]; ok {
			sec.Skipped++
			return nil
		}
		seriesLegacy := mInt(row, "series_id")
		seriesID := r.seriesMap[seriesLegacy]
		if seriesID <= 0 {
			sec.Failed++
			r.warnf("series_episodes %d references unknown series %d; skipped", legacyID, seriesLegacy)
			return nil
		}
		streamLegacy := mInt(row, "stream_id")
		srow := r.legacyStreams[streamLegacy]
		if srow == nil {
			sec.Failed++
			r.warnf("series_episodes %d references unknown stream %d; skipped", legacyID, streamLegacy)
			return nil
		}
		sources := parseSources(mStr(srow, "stream_source"))
		if len(sources) == 0 {
			sec.Failed++
			r.warnf("series_episodes %d (stream %d) has no source; skipped", legacyID, streamLegacy)
			return nil
		}
		seasonNum := int(mInt(row, "season_num"))
		if seasonNum < 0 {
			seasonNum = 0
		}
		episodeNum := int(mInt(row, "sort"))
		if episodeNum <= 0 {
			episodeNum = 1
		}
		title := strings.TrimSpace(mStr(srow, "stream_display_name"))
		if title == "" {
			title = fmt.Sprintf("Episode %d", episodeNum)
		}
		title = truncate(title, 255)
		info := decodeMovieInfo(srow)
		added := optionalTime(mInt(srow, "added"))
		if added == nil {
			added = dbTime(r.now)
		}
		seasonID, err := r.ensureSeason(seriesID, seasonNum, fmt.Sprintf("Season %d", seasonNum), "", "")
		if err != nil {
			return err
		}
		logo := truncate(strings.TrimSpace(mStr(srow, "stream_icon")), 512)
		_, err = r.tx.ExecContext(r.ctx, `
INSERT INTO episodes (legacy_id, series_id, season_id, season_number, episode_num, title, source_url,
  container_extension, plot, duration_secs, rating, logo_url, enabled, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
			legacyID, seriesID, seasonID, seasonNum, episodeNum, title, sources[0],
			info.Container, info.Plot, info.DurationSecs, info.Rating, logo, added)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("series_episodes %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		sec.Inserted++
		r.seriesEpisodeCount++
		return nil
	})
	return err
}

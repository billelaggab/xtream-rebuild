package migrate

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// epg + epg_data -> epg_sources + epg_channels + epg_programmes
// ---------------------------------------------------------------------------

type epgChannelMeta struct {
	Name string
	Icon string
}

// parseEPGChannelMeta tolerantly extracts channel display names/icons from the
// legacy epg.data JSON blob. Older panels stored different shapes here.
func parseEPGChannelMeta(raw string) map[string]epgChannelMeta {
	out := map[string]epgChannelMeta{}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw[0] != '[' && raw[0] != '{' {
		return out
	}
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return out
	}
	addObj := func(m map[string]any) {
		id, ok := lookupFold(m, "id", "channel_id", "xmltv_id")
		if !ok {
			return
		}
		idStr := strings.TrimSpace(stringFromAny(id))
		if idStr == "" {
			return
		}
		var meta epgChannelMeta
		if v, ok := lookupFold(m, "display_name", "name", "title"); ok {
			meta.Name = truncate(strings.TrimSpace(stringFromAny(v)), 255)
		}
		if v, ok := lookupFold(m, "icon", "icon_url", "logo"); ok {
			meta.Icon = truncate(strings.TrimSpace(stringFromAny(v)), 512)
		}
		out[idStr] = meta
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, it := range x {
				walk(it)
			}
		case map[string]any:
			if _, hasID := lookupFold(x, "id", "channel_id", "xmltv_id"); hasID {
				addObj(x)
				return
			}
			if ch, ok := lookupFold(x, "channels"); ok {
				walk(ch)
				return
			}
			for k, val := range x {
				switch m := val.(type) {
				case map[string]any:
					if _, hasID := lookupFold(m, "id", "channel_id", "xmltv_id"); !hasID {
						// map entry keyed by channel id
						meta := epgChannelMeta{}
						if v, ok := lookupFold(m, "display_name", "name", "title"); ok {
							meta.Name = truncate(strings.TrimSpace(stringFromAny(v)), 255)
						}
						if v, ok := lookupFold(m, "icon", "icon_url", "logo"); ok {
							meta.Icon = truncate(strings.TrimSpace(stringFromAny(v)), 512)
						}
						out[k] = meta
					} else {
						addObj(m)
					}
				case string:
					out[k] = epgChannelMeta{Name: truncate(strings.TrimSpace(m), 255)}
				}
			}
		}
	}
	walk(doc)
	return out
}

func (r *runner) migrateEPG() error {
	secSources := r.section("epg_sources")
	secChannels := r.section("epg_channels")
	secProgrammes := r.section("epg_programmes")
	legacySourceByID, err := r.loadLegacyMap("epg_sources")
	if err != nil {
		return err
	}
	legacyProgrammeByID, err := r.loadLegacyMap("epg_programmes")
	if err != nil {
		return err
	}

	channelMeta := map[string]epgChannelMeta{}
	_, err = r.eachLegacy("epg", " ORDER BY id", func(row map[string]any) error {
		secSources.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(secSources.Source)
		}
		for k, v := range parseEPGChannelMeta(mStr(row, "data")) {
			channelMeta[k] = v
		}
		if id, ok := legacySourceByID[legacyID]; ok {
			r.epgSourceMap[legacyID] = id
			secSources.Skipped++
			return nil
		}
		name := strings.TrimSpace(mStr(row, "epg_name"))
		if name == "" {
			name = fmt.Sprintf("EPG %d", legacyID)
		}
		name = truncate(name, 191)
		url := truncate(strings.TrimSpace(mStr(row, "epg_file")), 512)
		lastImported := optionalTime(mInt(row, "last_updated"))
		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO epg_sources (legacy_id, name, url, last_imported_at) VALUES (?, ?, ?, ?)`,
			legacyID, name, url, lastImported)
		if err != nil {
			if isDupKey(err) {
				secSources.Failed++
				r.warnf("epg %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.epgSourceMap[legacyID] = id
		secSources.Inserted++
		return nil
	})
	if err != nil {
		return err
	}

	// Cache existing XMLTV channel ids so re-runs and pre-existing channels are
	// not double counted.
	existingChannels := map[string]bool{}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT xmltv_id FROM epg_channels`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		existingChannels[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	seenChannels := map[string]bool{}
	missingSourceWarned := false
	ensureChannel := func(epgLegacy int64, channelID string) error {
		if seenChannels[channelID] {
			return nil
		}
		seenChannels[channelID] = true
		secChannels.Source++
		if existingChannels[channelID] {
			secChannels.Skipped++
			return nil
		}
		meta := channelMeta[channelID]
		displayName := meta.Name
		if displayName == "" {
			displayName = truncate(channelID, 255)
		}
		var sourceArg any
		if srcID := r.epgSourceMap[epgLegacy]; srcID > 0 {
			sourceArg = srcID
		} else if !missingSourceWarned && epgLegacy > 0 {
			missingSourceWarned = true
			r.warnf("epg_data references unknown epg source %d; channels kept without a source", epgLegacy)
		}
		_, err := r.tx.ExecContext(r.ctx, `
INSERT INTO epg_channels (source_id, xmltv_id, display_name, icon_url) VALUES (?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
  source_id = COALESCE(source_id, VALUES(source_id)),
  display_name = IF(display_name = '', VALUES(display_name), display_name),
  icon_url = IF(icon_url = '', VALUES(icon_url), icon_url)`,
			sourceArg, channelID, displayName, meta.Icon)
		if err != nil {
			return err
		}
		existingChannels[channelID] = true
		secChannels.Inserted++
		return nil
	}

	_, err = r.eachLegacy("epg_data", " ORDER BY id", func(row map[string]any) error {
		secProgrammes.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(secProgrammes.Source)
		}
		epgLegacy := mInt(row, "epg_id")
		channelID := truncate(strings.TrimSpace(mStr(row, "channel_id")), 191)
		if channelID == "" {
			secProgrammes.Failed++
			r.warnf("epg_data %d has an empty channel_id; skipped", legacyID)
			return nil
		}
		if err := ensureChannel(epgLegacy, channelID); err != nil {
			return err
		}
		if _, ok := legacyProgrammeByID[legacyID]; ok {
			secProgrammes.Skipped++
			return nil
		}
		start, okStart := anyToTime(row["start"])
		stop, okStop := anyToTime(row["end"])
		if !okStart || !okStop {
			secProgrammes.Failed++
			r.warnf("epg_data %d has an invalid start/end timestamp; skipped", legacyID)
			return nil
		}
		if !stop.After(start) {
			secProgrammes.Failed++
			r.warnf("epg_data %d ends before it starts; skipped", legacyID)
			return nil
		}
		title := strings.TrimSpace(mStr(row, "title"))
		if title == "" {
			title = "Programme"
		}
		title = truncate(title, 512)
		var descArg any
		if d := strings.TrimSpace(mStr(row, "description")); d != "" {
			descArg = truncate(d, 16000)
		}
		lang := truncate(strings.TrimSpace(mStr(row, "lang")), 16)
		_, err := r.tx.ExecContext(r.ctx, `
INSERT INTO epg_programmes (legacy_id, epg_channel_id, title, description, lang, start_at, stop_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
			legacyID, channelID, title, descArg, lang, dbTime(start), dbTime(stop))
		if err != nil {
			if isDupKey(err) {
				secProgrammes.Failed++
				r.warnf("epg_data %d could not be imported: %v", legacyID, err)
				return nil
			}
			return err
		}
		secProgrammes.Inserted++
		return nil
	})
	if err != nil {
		return err
	}

	// Refresh source counters from the target tables so they reflect the full
	// imported data set (and stay correct on re-runs).
	for _, legacyID := range sortedKeys(r.epgSourceMap) {
		sourceID := r.epgSourceMap[legacyID]
		var channelCount, programmeCount int
		if err := r.tx.QueryRowContext(r.ctx, `SELECT COUNT(*) FROM epg_channels WHERE source_id = ?`, sourceID).Scan(&channelCount); err != nil {
			return err
		}
		if err := r.tx.QueryRowContext(r.ctx, `
SELECT COUNT(*) FROM epg_programmes p
JOIN epg_channels c ON c.xmltv_id = p.epg_channel_id
WHERE c.source_id = ?`, sourceID).Scan(&programmeCount); err != nil {
			return err
		}
		if _, err := r.tx.ExecContext(r.ctx, `
UPDATE epg_sources SET channel_count = ?, programme_count = ? WHERE id = ?`,
			channelCount, programmeCount, sourceID); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// blocked_ips + blocked_user_agents -> blocked_entities
// ---------------------------------------------------------------------------

func (r *runner) migrateBlocked() error {
	sec := r.section("blocked_entities")
	existing := map[string]bool{}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT kind, pattern FROM blocked_entities`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var kind, pattern string
		if err := rows.Scan(&kind, &pattern); err != nil {
			rows.Close()
			return err
		}
		existing[kind+"\x00"+strings.ToLower(strings.TrimSpace(pattern))] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	insert := func(kind, pattern, reason string, createdAt any) error {
		key := kind + "\x00" + strings.ToLower(pattern)
		if existing[key] {
			sec.Skipped++
			return nil
		}
		_, err := r.tx.ExecContext(r.ctx, `
INSERT INTO blocked_entities (kind, pattern, reason, created_at) VALUES (?, ?, ?, ?)`,
			kind, pattern, reason, createdAt)
		if err != nil {
			if isDupKey(err) {
				sec.Skipped++
				existing[key] = true
				return nil
			}
			return err
		}
		existing[key] = true
		sec.Inserted++
		return nil
	}

	_, err = r.eachLegacy("blocked_ips", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		ip := truncate(strings.TrimSpace(mStr(row, "ip")), 512)
		if ip == "" {
			sec.Failed++
			r.warnf("blocked_ips %d has an empty IP; skipped", mInt(row, "id"))
			return nil
		}
		reason := strings.TrimSpace(mStr(row, "notes"))
		if reason == "" {
			reason = "legacy blocked IP"
		}
		createdAt := optionalTime(mInt(row, "date"))
		if createdAt == nil {
			createdAt = dbTime(r.now)
		}
		return insert("ip", ip, truncate(reason, 255), createdAt)
	})
	if err != nil {
		return err
	}

	_, err = r.eachLegacy("blocked_user_agents", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		ua := truncate(strings.TrimSpace(mStr(row, "user_agent")), 512)
		if ua == "" {
			sec.Failed++
			r.warnf("blocked_user_agents %d has an empty user agent; skipped", mInt(row, "id"))
			return nil
		}
		kindLabel := "pattern"
		if legacyFlag(row, "exact_match", false) {
			kindLabel = "exact"
		}
		reason := fmt.Sprintf("legacy user-agent block (%s)", kindLabel)
		if n := mInt(row, "attempts_blocked"); n > 0 {
			reason = fmt.Sprintf("%s, %d attempts in legacy panel", reason, n)
		}
		return insert("ua", ua, truncate(reason, 255), dbTime(r.now))
	})
	return err
}

// ---------------------------------------------------------------------------
// settings (132 legacy columns) -> settings key/value
// ---------------------------------------------------------------------------

func legacySettingStr(row map[string]any, key string) (string, bool) {
	v, ok := row[key]
	if !ok || v == nil {
		return "", false
	}
	s := strings.TrimSpace(stringFromAny(v))
	if s == "" {
		return "", false
	}
	return s, true
}

func (r *runner) migrateSettings() error {
	sec := r.section("settings")
	exists, err := tableExists(r.ctx, r.src, "settings")
	if err != nil {
		return err
	}
	if !exists {
		r.warnf("legacy table %q not found; skipped", "settings")
		return nil
	}

	entries := map[string]any{}
	_, err = r.eachLegacy("settings", " ORDER BY id", func(row map[string]any) error {
		if hasKey(row, "disallow_2nd_ip_con") {
			enabled := legacyFlag(row, "disallow_2nd_ip_con", false)
			entries["security.anti_share_enabled"] = enabled
			if enabled {
				entries["security.anti_share_max_ips"] = 1
			} else {
				entries["security.anti_share_max_ips"] = 2
			}
		}
		if hasKey(row, "flood_apply_clients") || hasKey(row, "flood_max_attempts") || hasKey(row, "flood_limit") {
			limit := int64(0)
			apply := legacyFlag(row, "flood_apply_clients", true)
			attempts := mInt(row, "flood_max_attempts")
			seconds := mInt(row, "flood_seconds")
			legacyLimit := mInt(row, "flood_limit")
			if apply {
				if attempts > 0 && seconds > 0 {
					limit = ceilDiv(attempts*60, seconds)
				} else if legacyLimit > 0 {
					limit = legacyLimit
				}
			}
			if limit < 0 {
				limit = 0
			}
			entries["security.flood_limit_per_minute"] = limit
		}

		if s, ok := legacySettingStr(row, "server_name"); ok {
			entries["legacy.server_name"] = truncate(s, 255)
		}
		if s, ok := legacySettingStr(row, "default_timezone"); ok {
			entries["legacy.timezone"] = truncate(s, 64)
		}
		if s, ok := legacySettingStr(row, "default_locale"); ok {
			entries["legacy.locale"] = truncate(s, 32)
		}
		if s, ok := legacySettingStr(row, "default_lang"); ok {
			entries["legacy.default_lang"] = truncate(s, 32)
		}
		if s, ok := legacySettingStr(row, "mag_container"); ok {
			entries["legacy.mag_container"] = truncate(s, 32)
		}
		for _, k := range []string{"min_password", "username_strlen", "playback_limit", "probesize", "stream_max_analyze", "client_prebuffer"} {
			if s, ok := legacySettingStr(row, k); ok {
				if n, ok := parseIntLoose(s); ok {
					entries["legacy."+k] = n
				}
			}
		}
		if s, ok := legacySettingStr(row, "use_https"); ok {
			entries["legacy.use_https"] = legacyFlag(row, "use_https", false)
			_ = s
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Migration 0003 seeds default security.* values. Legacy security settings
	// replace only values that still equal those defaults; anything an operator
	// already customized is preserved, and legacy.* keys are insert-only.
	seedDefaults := map[string]string{
		"security.anti_share_enabled":     "true",
		"security.anti_share_max_ips":     "2",
		"security.flood_limit_per_minute": "0",
		"security.block_message":          `"Access denied"`,
	}
	existingSettings := map[string]string{}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT setting_key, value FROM settings`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return err
		}
		existingSettings[key] = strings.TrimSpace(value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		sec.Source++
		raw, err := json.Marshal(entries[key])
		if err != nil {
			return err
		}
		rawStr := string(raw)
		if current, exists := existingSettings[key]; exists {
			defaultValue, isSecurityDefault := seedDefaults[key]
			if isSecurityDefault && current == defaultValue && current != rawStr {
				if _, err := r.tx.ExecContext(r.ctx, `UPDATE settings SET value = ? WHERE setting_key = ?`, rawStr, key); err != nil {
					return err
				}
				existingSettings[key] = rawStr
				sec.Updated++
				continue
			}
			sec.Skipped++
			continue
		}
		if _, err := r.tx.ExecContext(r.ctx, `INSERT INTO settings (setting_key, value) VALUES (?, ?)`, key, rawStr); err != nil {
			if isDupKey(err) {
				sec.Skipped++
				continue
			}
			return err
		}
		existingSettings[key] = rawStr
		sec.Inserted++
	}
	if sec.Inserted+sec.Updated > 0 {
		r.repo.Notes = append(r.repo.Notes, "legacy settings were imported under legacy.* keys and mapped security.* values; review them in the panel")
	}
	return nil
}

// ---------------------------------------------------------------------------
// cronjobs (no target table; reported for manual recreation)
// ---------------------------------------------------------------------------

func (r *runner) migrateCronjobs() error {
	sec := r.section("cronjobs")
	var enabledJobs []string
	_, err := r.eachLegacy("cronjobs", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		sec.Skipped++
		if legacyFlag(row, "enabled", false) {
			desc := firstNonEmpty(mStr(row, "description"), mStr(row, "filename"), fmt.Sprintf("cronjob %d", mInt(row, "id")))
			enabledJobs = append(enabledJobs, desc)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(enabledJobs) > 0 {
		shown := enabledJobs
		if len(shown) > 5 {
			shown = shown[:5]
		}
		r.warnf("%d enabled legacy cronjob(s) were not imported automatically; recreate equivalent schedules in the new stack (%s)",
			len(enabledJobs), strings.Join(shown, "; "))
		r.repo.Notes = append(r.repo.Notes, "legacy cronjobs are not executed by the rebuild; equivalent schedules must be configured in the new stack")
	}
	return nil
}

package migrate

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// users -> subscribers (+ synthetic packages when legacy bouquet sets differ)
// ---------------------------------------------------------------------------

func (r *runner) migrateSubscribers() error {
	sec := r.section("subscribers")
	legacyByID, err := r.loadLegacyMap("subscribers")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("subscribers", "username")
	if err != nil {
		return err
	}
	pkgNames, err := r.loadNameIndex("packages", "name")
	if err != nil {
		return err
	}

	unmappedPkgWarned := false
	_, err = r.eachLegacy("users", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.subscriberMap[legacyID] = id
			sec.Skipped++
			return nil
		}

		username := strings.TrimSpace(mStr(row, "username"))
		if username == "" {
			username = fmt.Sprintf("user_%d", legacyID)
			r.warnf("users %d has an empty username; imported as %q", legacyID, username)
		}
		hash := r.convertPassword(mStr(row, "password"))

		legacyBouquets := parseIDList(mStr(row, "bouquet"))
		mappedBouquets := r.mapLegacyIDs(legacyBouquets, r.bouquetMap, fmt.Sprintf("users %d", legacyID), "bouquet")
		packageID, err := r.packageForBouquets(legacyBouquets, mappedBouquets, pkgNames, fmt.Sprintf("legacy user %d", legacyID), &unmappedPkgWarned)
		if err != nil {
			return err
		}

		var packageArg any
		if packageID > 0 {
			packageArg = packageID
		}
		var resellerArg any
		if resellerLegacy := mInt(row, "member_id"); resellerLegacy > 0 {
			if rid := r.staffMap[resellerLegacy]; rid > 0 {
				resellerArg = rid
			} else {
				r.warnf("users %d references unknown reseller member_id %d; left unassigned", legacyID, resellerLegacy)
			}
		}

		var expiresArg any
		if exp := mInt(row, "exp_date"); exp > 0 {
			expiresArg = optionalTime(exp)
		}
		maxConn := clampInt(int(mInt(row, "max_connections")), 1, 10000)
		active := legacyFlag(row, "enabled", true) && legacyFlag(row, "admin_enabled", true)

		token, truncated := normalizePlayToken(mStr(row, "play_token"))
		if truncated {
			r.warnf("users %d play_token is longer than 32 characters; truncated", legacyID)
		}

		notes := strings.TrimSpace(mStr(row, "admin_notes"))
		if notes == "" {
			notes = strings.TrimSpace(mStr(row, "reseller_notes"))
		}
		var notesArg any
		if notes != "" {
			notesArg = truncate(notes, 16000)
		}
		createdAt := optionalTime(mInt(row, "created_at"))
		if createdAt == nil {
			createdAt = dbTime(r.now)
		}

		target := truncate(username, 128)
		existing, found := names[nameKey(target)]
		var rowID int64
		inserted := false
		switch {
		case found && !existing.legacyID.Valid:
			// Adopt an unlinked row with the same username so legacy credentials
			// work immediately after cut-over.
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE subscribers SET legacy_id = ?, password_hash = ?, package_id = ?, reseller_id = ?, expires_at = ?,
  max_connections = ?, active = ?, play_token = ?, notes = ?, created_at = ? WHERE id = ?`,
				legacyID, hash, packageArg, resellerArg, expiresArg,
				maxConn, boolToInt(active), token, notesArg, createdAt, existing.id); err != nil {
				return err
			}
			rowID = existing.id
			names[nameKey(target)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Updated++
		case found:
			target = uniqueName(target, fmt.Sprintf("legacy %d", legacyID), 128, func(s string) bool { return taken(names, s) })
			r.warnf("users %d username %q conflicts with another subscriber; imported as %q", legacyID, username, target)
			inserted = true
		default:
			inserted = true
		}

		if inserted {
			res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO subscribers (legacy_id, username, password_hash, package_id, reseller_id, expires_at,
  max_connections, active, play_token, notes, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				legacyID, target, hash, packageArg, resellerArg, expiresArg,
				maxConn, boolToInt(active), token, notesArg, createdAt)
			if err != nil {
				if isDupKey(err) {
					sec.Failed++
					r.warnf("users %d could not be imported (duplicate username %q)", legacyID, target)
					return nil
				}
				return err
			}
			rowID, _ = res.LastInsertId()
			names[nameKey(target)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Inserted++
		}
		r.subscriberMap[legacyID] = rowID
		return nil
	})
	if err != nil {
		return err
	}
	if r.synthPkgCount > 0 {
		r.repo.Notes = append(r.repo.Notes, fmt.Sprintf("%d synthetic package(s) were created from legacy subscriber bouquet sets", r.synthPkgCount))
	}
	return nil
}

// legacyFlag reads a 0/1 legacy column, using def when the column is absent or NULL.
func legacyFlag(row map[string]any, key string, def bool) bool {
	v, ok := row[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		if strings.EqualFold(strings.TrimSpace(x), "true") {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(x), "false") {
			return false
		}
	}
	if _, ok := parseIntLoose(stringFromAny(v)); !ok {
		return def
	}
	return mInt(row, key) != 0
}

// packageForBouquets returns a package whose bouquet set matches the mapped
// legacy bouquet ids. If no existing package matches, a synthetic package is
// created and cached by canonical bouquet set.
func (r *runner) packageForBouquets(legacyIDs, mapped []int64, names map[string]nameRow, suffix string, warned *bool) (int64, error) {
	key := canonicalSetKey(mapped)
	if id, ok := r.packageBouquetSet[key]; ok {
		return id, nil
	}
	if len(mapped) == 0 && !*warned {
		*warned = true
		r.warnf("legacy subscriber(s) without any bouquet are linked to a package with no bouquets; under the current scope rules this grants unrestricted access")
	}

	legacySorted := make([]int64, len(legacyIDs))
	copy(legacySorted, legacyIDs)
	sort.Slice(legacySorted, func(i, j int) bool { return legacySorted[i] < legacySorted[j] })
	base := "Legacy Bouquets (none)"
	if len(legacySorted) > 0 {
		parts := make([]string, len(legacySorted))
		for i, id := range legacySorted {
			parts[i] = strconv.FormatInt(id, 10)
		}
		base = "Legacy Bouquets " + strings.Join(parts, "-")
	}
	name := truncate(base, 191)
	if taken(names, name) {
		name = uniqueName(base, suffix, 191, func(s string) bool { return taken(names, s) })
	}
	r.synthSeq++
	res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO packages (name, max_connections, duration_days, is_trial) VALUES (?, 1, 30, 0)`, name)
	if err != nil {
		if isDupKey(err) {
			// Extremely unlikely after the name index check; fall back to a numeric variant.
			name = uniqueName(base, fmt.Sprintf("legacy set %d", r.synthSeq), 191, func(s string) bool { return taken(names, s) })
			res, err = r.tx.ExecContext(r.ctx, `
INSERT INTO packages (name, max_connections, duration_days, is_trial) VALUES (?, 1, 30, 0)`, name)
		}
		if err != nil {
			return 0, fmt.Errorf("create synthetic package %q: %w", name, err)
		}
	}
	id, _ := res.LastInsertId()
	names[nameKey(name)] = nameRow{id: id}
	for _, bid := range mapped {
		if _, err := r.tx.ExecContext(r.ctx, `INSERT IGNORE INTO package_bouquets (package_id, bouquet_id) VALUES (?, ?)`, id, bid); err != nil {
			return 0, err
		}
	}
	r.packageBouquetSet[key] = id
	r.synthPkgCount++
	return id, nil
}

// ---------------------------------------------------------------------------
// mag_devices -> mag_devices
// ---------------------------------------------------------------------------

func (r *runner) migrateMAGDevices() error {
	sec := r.section("mag_devices")
	legacyByID, err := r.loadLegacyMap("mag_devices")
	if err != nil {
		return err
	}
	type existingMAC struct {
		id       int64
		legacyID sql.NullInt64
	}
	byMAC := map[string]existingMAC{}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT id, mac, legacy_id FROM mag_devices`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var mac string
		var legacy sql.NullInt64
		if err := rows.Scan(&id, &mac, &legacy); err != nil {
			rows.Close()
			return err
		}
		byMAC[strings.ToUpper(strings.TrimSpace(mac))] = existingMAC{id: id, legacyID: legacy}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	_, err = r.eachLegacy("mag_devices", " ORDER BY mag_id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "mag_id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if _, ok := legacyByID[legacyID]; ok {
			sec.Skipped++
			return nil
		}
		subLegacy := mInt(row, "user_id")
		subID := r.subscriberMap[subLegacy]
		if subID <= 0 {
			sec.Failed++
			r.warnf("mag_devices %d references unknown subscriber %d; skipped", legacyID, subLegacy)
			return nil
		}
		mac, ok := normalizeMAC(mStr(row, "mac"))
		if !ok {
			sec.Failed++
			r.warnf("mag_devices %d has invalid MAC %q; skipped", legacyID, mStr(row, "mac"))
			return nil
		}
		model := truncate(firstNonEmpty(mStr(row, "stb_type"), mStr(row, "ver")), 64)
		firmware := truncate(firstNonEmpty(mStr(row, "image_version"), mStr(row, "ver")), 64)
		lastSeen := optionalTime(mInt(row, "last_active"))
		lastIP := truncate(strings.TrimSpace(mStr(row, "ip")), 64)

		if ex, exists := byMAC[mac]; exists {
			if ex.legacyID.Valid {
				sec.Failed++
				r.warnf("mag_devices %d MAC %s conflicts with already imported device; skipped", legacyID, mac)
				return nil
			}
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE mag_devices SET legacy_id = ?, subscriber_id = ?, model = ?, firmware = ?, last_seen_at = ?, last_ip = ? WHERE id = ?`,
				legacyID, subID, model, firmware, lastSeen, lastIP, ex.id); err != nil {
				return err
			}
			byMAC[mac] = existingMAC{id: ex.id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Updated++
			return nil
		}

		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO mag_devices (legacy_id, subscriber_id, mac, model, firmware, status, last_seen_at, last_ip, last_ua)
VALUES (?, ?, ?, ?, ?, 'active', ?, ?, '')`,
			legacyID, subID, mac, model, firmware, lastSeen, lastIP)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("mag_devices %d MAC %s could not be imported: %v", legacyID, mac, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		byMAC[mac] = existingMAC{id: id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
		sec.Inserted++
		return nil
	})
	if err != nil {
		return err
	}
	if sec.Updated+sec.Inserted > 0 {
		r.repo.Notes = append(r.repo.Notes, "MAG devices keep their MAC binding; session tokens are re-issued on the next handshake")
	}
	return nil
}

// ---------------------------------------------------------------------------
// enigma2_devices -> enigma_devices
// ---------------------------------------------------------------------------

func (r *runner) migrateEnigmaDevices() error {
	sec := r.section("enigma_devices")
	legacyByID, err := r.loadLegacyMap("enigma_devices")
	if err != nil {
		return err
	}
	type existingKey struct {
		id       int64
		legacyID sql.NullInt64
	}
	byKey := map[string]existingKey{}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT id, device_key, legacy_id FROM enigma_devices`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var key string
		var legacy sql.NullInt64
		if err := rows.Scan(&id, &key, &legacy); err != nil {
			rows.Close()
			return err
		}
		byKey[strings.TrimSpace(key)] = existingKey{id: id, legacyID: legacy}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	_, err = r.eachLegacy("enigma2_devices", " ORDER BY device_id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "device_id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if _, ok := legacyByID[legacyID]; ok {
			sec.Skipped++
			return nil
		}
		subLegacy := mInt(row, "user_id")
		subID := r.subscriberMap[subLegacy]
		if subID <= 0 {
			sec.Failed++
			r.warnf("enigma2_devices %d references unknown subscriber %d; skipped", legacyID, subLegacy)
			return nil
		}
		rawMAC := mStr(row, "mac")
		mac, macOK := normalizeMAC(rawMAC)
		key := strings.TrimSpace(mStr(row, "key_auth"))
		if key == "" {
			key = strings.TrimSpace(mStr(row, "token"))
		}
		if key == "" && macOK {
			key = mac
		}
		if key == "" {
			key = fmt.Sprintf("legacy-e2-%d", legacyID)
		}
		key = truncate(key, 128)
		name := truncate(firstNonEmpty(mStr(row, "version"), mStr(row, "enigma_version"), mac, rawMAC, "Enigma2 "+key), 128)
		lastSeen := optionalTime(mInt(row, "last_updated"))
		lastIP := truncate(firstNonEmpty(mStr(row, "public_ip"), mStr(row, "local_ip")), 64)
		lastUA := truncate(firstNonEmpty(mStr(row, "lversion"), mStr(row, "version"), mStr(row, "enigma_version")), 512)

		if ex, exists := byKey[key]; exists {
			if ex.legacyID.Valid {
				// A key shared with another legacy device: derive a unique key.
				key = uniqueName(key, fmt.Sprintf("legacy %d", legacyID), 128, func(s string) bool {
					_, ok := byKey[s]
					return ok
				})
				r.warnf("enigma2_devices %d shared device key with another device; imported as %q", legacyID, key)
			} else {
				if _, err := r.tx.ExecContext(r.ctx, `
UPDATE enigma_devices SET legacy_id = ?, subscriber_id = ?, name = ?, last_seen_at = ?, last_ip = ?, last_ua = ? WHERE id = ?`,
					legacyID, subID, name, lastSeen, lastIP, lastUA, ex.id); err != nil {
					return err
				}
				byKey[key] = existingKey{id: ex.id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
				sec.Updated++
				return nil
			}
		}

		res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO enigma_devices (legacy_id, subscriber_id, device_key, name, status, last_seen_at, last_ip, last_ua)
VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`,
			legacyID, subID, key, name, lastSeen, lastIP, lastUA)
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("enigma2_devices %d could not be imported (duplicate device key): %v", legacyID, err)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		byKey[key] = existingKey{id: id, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
		sec.Inserted++
		return nil
	})
	return err
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

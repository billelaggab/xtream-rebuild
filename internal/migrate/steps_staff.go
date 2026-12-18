package migrate

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// member_groups -> roles
// ---------------------------------------------------------------------------

func (r *runner) migrateRoles() error {
	sec := r.section("roles")
	legacyByID, err := r.loadLegacyMap("roles")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("roles", "name")
	if err != nil {
		return err
	}
	resellerRoleAssigned := false
	if row, ok := names["reseller"]; ok && row.legacyID.Valid {
		resellerRoleAssigned = true
	}

	_, err = r.eachLegacy("member_groups", " ORDER BY group_id", func(row map[string]any) error {
		sec.Source++
		gid := mInt(row, "group_id")
		if gid <= 0 {
			gid = int64(sec.Source)
		}
		if id, ok := legacyByID[gid]; ok {
			r.roleMap[gid] = id
			sec.Skipped++
			return nil
		}

		banned := mInt(row, "is_banned") != 0
		admin := mInt(row, "is_admin") != 0
		reseller := mInt(row, "is_reseller") != 0
		r.bannedGroups[gid] = banned

		pages := parseStringList(mStr(row, "allowed_pages"))
		perms := legacyPermissions(admin, reseller, mInt(row, "create_sub_resellers") != 0, pages)
		permsJSON, _ := json.Marshal(perms)

		name := strings.TrimSpace(mStr(row, "group_name"))
		if name == "" {
			name = fmt.Sprintf("Legacy Group %d", gid)
		}
		if reseller && !resellerRoleAssigned {
			// The rebuild scopes resellers by the built-in "Reseller" role name.
			name = "Reseller"
		}
		name = truncate(name, 64)

		existing, found := names[nameKey(name)]
		if found {
			if !existing.legacyID.Valid {
				// Adopt an unlinked row (seeded bootstrap Admin/Reseller or a
				// manually created role with the same name).
				if _, err := r.tx.ExecContext(r.ctx, `UPDATE roles SET legacy_id = ?, permissions = ? WHERE id = ?`,
					gid, string(permsJSON), existing.id); err != nil {
					return err
				}
				names[nameKey(name)] = nameRow{id: existing.id, legacyID: sql.NullInt64{Int64: gid, Valid: true}}
				r.roleMap[gid] = existing.id
				if reseller && name == "Reseller" {
					resellerRoleAssigned = true
				}
				sec.Updated++
				return nil
			}
			// Name is held by another legacy role: derive a unique name.
			name = uniqueName(name, fmt.Sprintf("legacy %d", gid), 64, func(s string) bool { return taken(names, s) })
			if reseller {
				r.warnf("member_groups %d is reseller but the role name %q is not exactly 'Reseller'; reseller scoping will not apply", gid, name)
			}
		}

		res, err := r.tx.ExecContext(r.ctx, `INSERT INTO roles (legacy_id, name, permissions) VALUES (?, ?, ?)`,
			gid, name, string(permsJSON))
		if err != nil {
			if isDupKey(err) {
				sec.Failed++
				r.warnf("member_groups %d could not be imported (duplicate role name %q)", gid, name)
				return nil
			}
			return err
		}
		id, _ := res.LastInsertId()
		r.roleMap[gid] = id
		names[nameKey(name)] = nameRow{id: id, legacyID: sql.NullInt64{Int64: gid, Valid: true}}
		if reseller && name == "Reseller" {
			resellerRoleAssigned = true
		}
		sec.Inserted++
		return nil
	})
	return err
}

// legacyPermissions converts legacy member_groups flags and allowed_pages into
// the rebuild's permission catalog.
func legacyPermissions(admin, reseller, createSubResellers bool, pages []string) []string {
	if admin {
		return []string{"*"}
	}
	set := map[string]bool{"dashboard.read": true}
	add := func(ps ...string) {
		for _, p := range ps {
			set[p] = true
		}
	}
	if reseller {
		add("dashboard.read", "catalog.read", "subscribers.read", "subscribers.write", "tickets.read", "tickets.write")
		if createSubResellers {
			add("resellers.read", "resellers.write")
		}
	}
	for _, raw := range pages {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		switch {
		case p == "dashboard":
			add("dashboard.read")
		case strings.Contains(p, "ticket"):
			add("tickets.read")
			if p == "tickets" || strings.Contains(p, "edit") || strings.Contains(p, "add") || strings.Contains(p, "delete") {
				add("tickets.write")
			}
		case strings.Contains(p, "user") || strings.Contains(p, "sub"):
			add("subscribers.read")
			if p == "users" || strings.Contains(p, "edit") || strings.Contains(p, "add") || strings.Contains(p, "delete") || strings.Contains(p, "import") {
				add("subscribers.write")
			}
		case strings.Contains(p, "setting"):
			add("settings.read", "settings.write")
		case strings.Contains(p, "server"):
			add("servers.read", "servers.write")
		case strings.Contains(p, "epg"):
			add("epg.read")
			if strings.Contains(p, "edit") {
				add("epg.write", "catalog.read", "catalog.write")
			}
		case strings.Contains(p, "mag") || strings.Contains(p, "enigma") || strings.Contains(p, "stb") || strings.Contains(p, "device"):
			add("devices.read", "devices.write")
		case strings.Contains(p, "block") || strings.Contains(p, "security") || strings.Contains(p, "flood"):
			add("security.read", "security.write")
		case strings.Contains(p, "reseller"):
			add("resellers.read", "resellers.write")
		default:
			add("catalog.read")
			if legacyPageIsWrite(p) {
				add("catalog.write")
			}
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func legacyPageIsWrite(page string) bool {
	for _, kw := range []string{"add_", "edit", "delete", "import", "mass_", "manage_", "create_"} {
		if strings.Contains(page, kw) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// reg_users -> staff_accounts
// ---------------------------------------------------------------------------

func (r *runner) migrateStaff() error {
	sec := r.section("staff_accounts")
	legacyByID, err := r.loadLegacyMap("staff_accounts")
	if err != nil {
		return err
	}
	names, err := r.loadNameIndex("staff_accounts", "username")
	if err != nil {
		return err
	}

	type parentLink struct {
		staffID     int64
		ownerLegacy int64
	}
	var parents []parentLink

	_, err = r.eachLegacy("reg_users", " ORDER BY id", func(row map[string]any) error {
		sec.Source++
		legacyID := mInt(row, "id")
		if legacyID <= 0 {
			legacyID = int64(sec.Source)
		}
		if id, ok := legacyByID[legacyID]; ok {
			r.staffMap[legacyID] = id
			sec.Skipped++
			if owner := mInt(row, "owner_id"); owner > 0 && owner != legacyID {
				parents = append(parents, parentLink{id, owner})
			}
			return nil
		}

		username := strings.TrimSpace(mStr(row, "username"))
		if username == "" {
			sec.Failed++
			r.warnf("reg_users %d has an empty username; skipped", legacyID)
			return nil
		}
		groupID := mInt(row, "member_group_id")
		roleID := r.roleMap[groupID]
		if roleID == 0 {
			fallback, ferr := r.fallbackRoleID()
			if ferr != nil {
				return ferr
			}
			roleID = fallback
			r.warnf("reg_users %d references unknown member_group_id %d; assigned fallback role", legacyID, groupID)
		}
		hash := r.convertPassword(mStr(row, "password"))
		credits := mFloat(row, "credits")
		status := "active"
		if mInt(row, "status") == 0 || r.bannedGroups[groupID] {
			status = "disabled"
		}
		createdAt := optionalTime(mInt(row, "date_registered"))
		if createdAt == nil {
			createdAt = dbTime(r.now)
		}

		target := truncate(username, 64)
		existing, found := names[nameKey(target)]
		var rowID int64
		inserted := false
		switch {
		case found && !existing.legacyID.Valid:
			// Adopt the unlinked bootstrap/manual account: the legacy password
			// and role win so the operator can sign in with legacy credentials.
			if _, err := r.tx.ExecContext(r.ctx, `
UPDATE staff_accounts SET legacy_id = ?, password_hash = ?, role_id = ?, credits = ?, status = ? WHERE id = ?`,
				legacyID, hash, roleID, credits, status, existing.id); err != nil {
				return err
			}
			rowID = existing.id
			names[nameKey(target)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Updated++
		case found:
			target = uniqueName(target, fmt.Sprintf("legacy %d", legacyID), 64, func(s string) bool { return taken(names, s) })
			r.warnf("reg_users %d username %q conflicts with another account; imported as %q", legacyID, username, target)
			inserted = true
		default:
			inserted = true
		}

		if inserted {
			res, err := r.tx.ExecContext(r.ctx, `
INSERT INTO staff_accounts (legacy_id, username, password_hash, role_id, credits, status, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, legacyID, target, hash, roleID, credits, status, createdAt)
			if err != nil {
				if isDupKey(err) {
					sec.Failed++
					r.warnf("reg_users %d could not be imported (duplicate username %q)", legacyID, target)
					return nil
				}
				return err
			}
			rowID, _ = res.LastInsertId()
			names[nameKey(target)] = nameRow{id: rowID, legacyID: sql.NullInt64{Int64: legacyID, Valid: true}}
			sec.Inserted++
		}
		r.staffMap[legacyID] = rowID
		if owner := mInt(row, "owner_id"); owner > 0 && owner != legacyID {
			parents = append(parents, parentLink{rowID, owner})
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Second pass: resolve owner_id -> parent_id now that all staff exist.
	for _, p := range parents {
		parentID := r.staffMap[p.ownerLegacy]
		if parentID <= 0 || parentID == p.staffID {
			continue
		}
		if _, err := r.tx.ExecContext(r.ctx, `UPDATE staff_accounts SET parent_id = ? WHERE id = ?`, parentID, p.staffID); err != nil {
			return err
		}
	}

	return nil
}

func (r *runner) fallbackRoleID() (int64, error) {
	var id int64
	err := r.tx.QueryRowContext(r.ctx, `SELECT id FROM roles ORDER BY (name = 'Reseller') DESC, id LIMIT 1`).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, fmt.Errorf("lookup fallback role: %w", err)
	}
	res, err := r.tx.ExecContext(r.ctx, `INSERT INTO roles (name, permissions) VALUES ('Legacy Unassigned', '["dashboard.read"]')`)
	if err != nil {
		return 0, fmt.Errorf("create fallback role: %w", err)
	}
	id, _ = res.LastInsertId()
	return id, nil
}

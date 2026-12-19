package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"xtream-rebuild/internal/auth"
	"xtream-rebuild/internal/domain"
)

var permissionCatalog = []string{
	"dashboard.read",
	"catalog.read", "catalog.write",
	"subscribers.read", "subscribers.write",
	"servers.read", "servers.write",
	"epg.read", "epg.write",
	"tickets.read", "tickets.write",
	"resellers.read", "resellers.write",
	"roles.read", "roles.write",
	"settings.read", "settings.write",
	"devices.read", "devices.write",
	"security.read", "security.write",
	"radio.read", "radio.write",
}

func validPermission(p string) bool {
	if p == "*" {
		return true
	}
	for _, c := range permissionCatalog {
		if c == p {
			return true
		}
	}
	return false
}

// isReseller reports whether the current staff session should be scoped to its
// own subscribers and tickets.
func isReseller(info *AuthInfo) bool {
	return info != nil && info.RoleName == "Reseller"
}

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

const roleSelect = `
SELECT r.id, r.name, r.permissions, (SELECT COUNT(*) FROM staff_accounts a WHERE a.role_id = r.id), r.created_at
FROM roles r`

func scanRole(sc interface{ Scan(...any) error }) (domain.Role, error) {
	var r domain.Role
	var permsRaw []byte
	if err := sc.Scan(&r.ID, &r.Name, &permsRaw, &r.StaffCount, &r.CreatedAt); err != nil {
		return r, err
	}
	if err := json.Unmarshal(permsRaw, &r.Permissions); err != nil || r.Permissions == nil {
		r.Permissions = []string{}
	}
	return r, nil
}

func (s *Server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), roleSelect+` ORDER BY r.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load roles")
		return
	}
	defer rows.Close()
	out := make([]domain.Role, 0)
	for rows.Next() {
		role, err := scanRole(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read roles")
			return
		}
		out = append(out, role)
	}
	writeData(w, http.StatusOK, out)
}

type roleReq struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

func normalizePermissions(perms []string) ([]string, string) {
	if perms == nil {
		return []string{}, ""
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		if !validPermission(p) {
			return nil, "unknown permission: " + p
		}
		seen[p] = true
		out = append(out, p)
	}
	return out, ""
}

func (s *Server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var req roleReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	perms, msg := normalizePermissions(req.Permissions)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", msg)
		return
	}
	permsJSON, _ := json.Marshal(perms)
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO roles (name, permissions) VALUES (?, ?)`, req.Name, permsJSON)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "role name already exists")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "role.create", "role", id, map[string]any{"name": req.Name, "permissions": perms})
	role, err := scanRole(s.db.QueryRowContext(r.Context(), roleSelect+` WHERE r.id = ?`, id))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "role created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, role)
}

type roleUpdateReq struct {
	Name        *string  `json:"name"`
	Permissions []string `json:"permissions"`
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid role id")
		return
	}
	existing, err := scanRole(s.db.QueryRowContext(r.Context(), roleSelect+` WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "role not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load role")
		return
	}
	var req roleUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Permissions != nil {
		perms, msg := normalizePermissions(req.Permissions)
		if msg != "" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", msg)
			return
		}
		existing.Permissions = perms
	}
	if existing.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	permsJSON, _ := json.Marshal(existing.Permissions)
	if _, err := s.db.ExecContext(r.Context(), `UPDATE roles SET name = ?, permissions = ? WHERE id = ?`, existing.Name, permsJSON, id); err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not update role")
		return
	}
	s.audit(r, "role.update", "role", id, map[string]any{"name": existing.Name, "permissions": existing.Permissions})
	role, _ := scanRole(s.db.QueryRowContext(r.Context(), roleSelect+` WHERE r.id = ?`, id))
	writeData(w, http.StatusOK, role)
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid role id")
		return
	}
	role, err := scanRole(s.db.QueryRowContext(r.Context(), roleSelect+` WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "role not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load role")
		return
	}
	if role.Name == "Admin" || role.StaffCount > 0 {
		writeError(w, http.StatusConflict, "conflict", "role is in use or built-in")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM roles WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete role")
		return
	}
	s.audit(r, "role.delete", "role", id, map[string]any{"name": role.Name})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Resellers (staff accounts with reseller role)
// ---------------------------------------------------------------------------

const resellerSelect = `
SELECT a.id, a.username, a.role_id, r.name, a.parent_id, p.username, a.credits, a.status,
       a.created_at, a.updated_at
FROM staff_accounts a
JOIN roles r ON r.id = a.role_id
LEFT JOIN staff_accounts p ON p.id = a.parent_id`

func (s *Server) resellerPackages(ctx context.Context, resellerID int64) ([]domain.PackageLite, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT p.id, p.name FROM reseller_packages rp JOIN packages p ON p.id = rp.package_id
WHERE rp.reseller_id = ? ORDER BY p.id`, resellerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.PackageLite, 0)
	for rows.Next() {
		var p domain.PackageLite
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Server) scanReseller(ctx context.Context, sc interface{ Scan(...any) error }) (domain.Reseller, error) {
	var r domain.Reseller
	err := sc.Scan(&r.ID, &r.Username, &r.RoleID, &r.RoleName, &r.ParentID, &r.ParentName,
		&r.Credits, &r.Status, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return r, err
	}
	pkgs, err := s.resellerPackages(ctx, r.ID)
	if err != nil {
		return r, err
	}
	r.Packages = pkgs
	return r, nil
}

func (s *Server) getReseller(ctx context.Context, id int64) (domain.Reseller, error) {
	return s.scanReseller(ctx, s.db.QueryRowContext(ctx, resellerSelect+` WHERE a.id = ?`, id))
}

func (s *Server) handleListResellers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), resellerSelect+` WHERE r.name = 'Reseller' ORDER BY a.id DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load resellers")
		return
	}
	defer rows.Close()
	out := make([]domain.Reseller, 0)
	for rows.Next() {
		rs, err := s.scanReseller(r.Context(), rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read resellers")
			return
		}
		out = append(out, rs)
	}
	writeData(w, http.StatusOK, out)
}

type resellerCreateReq struct {
	Username   string  `json:"username"`
	Password   string  `json:"password"`
	ParentID   *int64  `json:"parent_id"`
	Credits    float64 `json:"credits"`
	Status     string  `json:"status"`
	PackageIDs []int64 `json:"package_ids"`
}

func (s *Server) handleCreateReseller(w http.ResponseWriter, r *http.Request) {
	var req resellerCreateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || len(req.Password) < 4 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "username and password (min 4 chars) are required")
		return
	}
	status := req.Status
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "disabled" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
		return
	}
	if req.ParentID != nil && *req.ParentID > 0 {
		var n int
		if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM staff_accounts WHERE id = ?`, *req.ParentID).Scan(&n); err != nil || n == 0 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "parent reseller not found")
			return
		}
	}
	var roleID int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT id FROM roles WHERE name = 'Reseller'`).Scan(&roleID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "reseller role is missing")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not hash password")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), `
INSERT INTO staff_accounts (username, password_hash, role_id, parent_id, credits, status)
VALUES (?, ?, ?, ?, ?, ?)`, req.Username, hash, roleID, req.ParentID, req.Credits, status)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "username already exists")
		return
	}
	id, _ := res.LastInsertId()
	for _, pkgID := range req.PackageIDs {
		if _, err := tx.ExecContext(r.Context(), `INSERT IGNORE INTO reseller_packages (reseller_id, package_id) VALUES (?, ?)`, id, pkgID); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid package id")
			return
		}
	}
	if req.Credits != 0 {
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO credit_transactions (staff_id, delta, balance_after, reason, actor_staff_id)
VALUES (?, ?, ?, 'initial credit', ?)`, id, req.Credits, req.Credits, staffIDOf(r)); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not record credit transaction")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit reseller")
		return
	}
	s.audit(r, "reseller.create", "staff", id, map[string]any{"username": req.Username})
	rs, err := s.getReseller(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "reseller created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, rs)
}

func staffIDOf(r *http.Request) any {
	if info := currentAuth(r); info != nil {
		return info.StaffID
	}
	return nil
}

type resellerUpdateReq struct {
	Password   *string `json:"password"`
	ParentID   *int64  `json:"parent_id"`
	Status     *string `json:"status"`
	PackageIDs []int64 `json:"package_ids"`
}

func (s *Server) handleUpdateReseller(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid reseller id")
		return
	}
	existing, err := s.getReseller(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "reseller not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load reseller")
		return
	}
	var req resellerUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	status := existing.Status
	if req.Status != nil {
		status = *req.Status
		if status != "active" && status != "disabled" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
			return
		}
	}
	parentID := existing.ParentID
	if req.ParentID != nil {
		if *req.ParentID == id {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "reseller cannot be its own parent")
			return
		}
		parentID = req.ParentID
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if req.Password != nil && *req.Password != "" {
		if len(*req.Password) < 4 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "password must be at least 4 characters")
			return
		}
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not hash password")
			return
		}
		if _, err := tx.ExecContext(r.Context(), `UPDATE staff_accounts SET password_hash = ?, parent_id = ?, status = ? WHERE id = ?`, hash, parentID, status, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update reseller")
			return
		}
	} else if _, err := tx.ExecContext(r.Context(), `UPDATE staff_accounts SET parent_id = ?, status = ? WHERE id = ?`, parentID, status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update reseller")
		return
	}
	if req.PackageIDs != nil {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM reseller_packages WHERE reseller_id = ?`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update reseller packages")
			return
		}
		for _, pkgID := range req.PackageIDs {
			if _, err := tx.ExecContext(r.Context(), `INSERT IGNORE INTO reseller_packages (reseller_id, package_id) VALUES (?, ?)`, id, pkgID); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid package id")
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit reseller")
		return
	}
	s.audit(r, "reseller.update", "staff", id, map[string]any{"username": existing.Username})
	rs, _ := s.getReseller(r.Context(), id)
	writeData(w, http.StatusOK, rs)
}

func (s *Server) handleDeleteReseller(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid reseller id")
		return
	}
	existing, err := s.getReseller(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "reseller not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load reseller")
		return
	}
	if info := currentAuth(r); info != nil && info.StaffID == id {
		writeError(w, http.StatusConflict, "conflict", "cannot delete your own account")
		return
	}
	if existing.RoleName == "Admin" {
		writeError(w, http.StatusConflict, "conflict", "cannot delete an admin account here")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM staff_accounts WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete reseller")
		return
	}
	s.audit(r, "reseller.delete", "staff", id, map[string]any{"username": existing.Username})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type resellerCreditsReq struct {
	Amount float64 `json:"amount"`
	Reason string  `json:"reason"`
}

func (s *Server) handleResellerCredits(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid reseller id")
		return
	}
	var req resellerCreditsReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Amount == 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "amount must not be zero")
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		req.Reason = "manual adjustment"
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	var balance float64
	err = tx.QueryRowContext(r.Context(), `SELECT credits FROM staff_accounts WHERE id = ? FOR UPDATE`, id).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "reseller not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load reseller balance")
		return
	}
	newBalance := balance + req.Amount
	if newBalance < 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "insufficient credits")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE staff_accounts SET credits = ? WHERE id = ?`, newBalance, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update credits")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO credit_transactions (staff_id, delta, balance_after, reason, actor_staff_id)
VALUES (?, ?, ?, ?, ?)`, id, req.Amount, newBalance, req.Reason, staffIDOf(r)); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not record credit transaction")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit credits")
		return
	}
	s.audit(r, "reseller.credits", "staff", id, map[string]any{"amount": req.Amount, "reason": req.Reason, "balance": newBalance})
	rs, _ := s.getReseller(r.Context(), id)
	writeData(w, http.StatusOK, rs)
}

type resellerPackagesReq struct {
	PackageIDs []int64 `json:"package_ids"`
}

func (s *Server) handleResellerPackages(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid reseller id")
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM staff_accounts WHERE id = ?`, id).Scan(&exists); err != nil || exists == 0 {
		writeError(w, http.StatusNotFound, "not_found", "reseller not found")
		return
	}
	var req resellerPackagesReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM reseller_packages WHERE reseller_id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update reseller packages")
		return
	}
	for _, pkgID := range req.PackageIDs {
		if _, err := tx.ExecContext(r.Context(), `INSERT IGNORE INTO reseller_packages (reseller_id, package_id) VALUES (?, ?)`, id, pkgID); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid package id")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit packages")
		return
	}
	s.audit(r, "reseller.packages", "staff", id, map[string]any{"package_ids": req.PackageIDs})
	rs, _ := s.getReseller(r.Context(), id)
	writeData(w, http.StatusOK, rs)
}

// ---------------------------------------------------------------------------
// Support tickets
// ---------------------------------------------------------------------------

const ticketSelect = `
SELECT t.id, t.subscriber_id, sub.username, t.staff_id, st.username, t.subject, t.status, t.priority,
       (SELECT COUNT(*) FROM ticket_messages m WHERE m.ticket_id = t.id), t.created_at, t.updated_at
FROM tickets t
LEFT JOIN subscribers sub ON sub.id = t.subscriber_id
LEFT JOIN staff_accounts st ON st.id = t.staff_id`

func scanTicket(sc interface{ Scan(...any) error }) (domain.Ticket, error) {
	var t domain.Ticket
	err := sc.Scan(&t.ID, &t.SubscriberID, &t.SubscriberUsername, &t.StaffID, &t.StaffUsername,
		&t.Subject, &t.Status, &t.Priority, &t.MessageCount, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (s *Server) getTicket(ctx context.Context, id int64) (domain.Ticket, error) {
	t, err := scanTicket(s.db.QueryRowContext(ctx, ticketSelect+` WHERE t.id = ?`, id))
	if err != nil {
		return t, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT m.id, m.ticket_id, m.sender, m.staff_id, st.username, m.body, m.created_at
FROM ticket_messages m LEFT JOIN staff_accounts st ON st.id = m.staff_id
WHERE m.ticket_id = ? ORDER BY m.created_at, m.id`, id)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	t.Messages = make([]domain.TicketMessage, 0)
	for rows.Next() {
		var m domain.TicketMessage
		if err := rows.Scan(&m.ID, &m.TicketID, &m.Sender, &m.StaffID, &m.StaffUsername, &m.Body, &m.CreatedAt); err != nil {
			return t, err
		}
		t.Messages = append(t.Messages, m)
	}
	return t, rows.Err()
}

func (s *Server) handleListTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := ticketSelect + ` WHERE 1 = 1`
	args := []any{}
	if status := strings.TrimSpace(q.Get("status")); status != "" {
		query += ` AND t.status = ?`
		args = append(args, status)
	}
	if subID := strings.TrimSpace(q.Get("subscriber_id")); subID != "" {
		if id, err := strconv.ParseInt(subID, 10, 64); err == nil {
			query += ` AND t.subscriber_id = ?`
			args = append(args, id)
		}
	}
	if search := strings.TrimSpace(q.Get("q")); search != "" {
		query += ` AND t.subject LIKE ?`
		args = append(args, "%"+search+"%")
	}
	if info := currentAuth(r); isReseller(info) {
		query += ` AND sub.reseller_id = ?`
		args = append(args, info.StaffID)
	}
	query += ` ORDER BY t.updated_at DESC, t.id DESC LIMIT 300`
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load tickets")
		return
	}
	defer rows.Close()
	out := make([]domain.Ticket, 0)
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read tickets")
			return
		}
		out = append(out, t)
	}
	writeData(w, http.StatusOK, out)
}

type ticketCreateReq struct {
	SubscriberID *int64 `json:"subscriber_id"`
	Subject      string `json:"subject"`
	Priority     string `json:"priority"`
	Body         string `json:"body"`
}

func validTicketPriority(p string) bool {
	return p == "low" || p == "normal" || p == "high"
}

func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	var req ticketCreateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Subject = strings.TrimSpace(req.Subject)
	if req.Subject == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "subject is required")
		return
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	if !validTicketPriority(req.Priority) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "priority must be low, normal or high")
		return
	}
	if req.SubscriberID != nil {
		var owner sql.NullInt64
		err := s.db.QueryRowContext(r.Context(), `SELECT reseller_id FROM subscribers WHERE id = ?`, *req.SubscriberID).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "subscriber not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load subscriber")
			return
		}
		info := currentAuth(r)
		if isReseller(info) && (!owner.Valid || owner.Int64 != info.StaffID) {
			writeError(w, http.StatusForbidden, "forbidden", "subscriber is not yours")
			return
		}
	}
	info := currentAuth(r)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	var staffID any
	if info != nil {
		staffID = info.StaffID
	}
	res, err := tx.ExecContext(r.Context(), `
INSERT INTO tickets (subscriber_id, staff_id, subject, priority, status) VALUES (?, ?, ?, ?, 'open')`,
		req.SubscriberID, staffID, req.Subject, req.Priority)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create ticket")
		return
	}
	id, _ := res.LastInsertId()
	body := strings.TrimSpace(req.Body)
	if body != "" {
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO ticket_messages (ticket_id, sender, staff_id, body) VALUES (?, 'staff', ?, ?)`,
			id, staffID, body); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not create ticket message")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit ticket")
		return
	}
	s.audit(r, "ticket.create", "ticket", id, map[string]any{"subject": req.Subject})
	ticket, _ := s.getTicket(r.Context(), id)
	writeData(w, http.StatusCreated, ticket)
}

func (s *Server) handleGetTicket(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid ticket id")
		return
	}
	ticket, err := s.getTicket(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load ticket")
		return
	}
	if info := currentAuth(r); isReseller(info) {
		allowed := false
		if ticket.SubscriberID != nil {
			var owner sql.NullInt64
			_ = s.db.QueryRowContext(r.Context(), `SELECT reseller_id FROM subscribers WHERE id = ?`, *ticket.SubscriberID).Scan(&owner)
			allowed = owner.Valid && owner.Int64 == info.StaffID
		}
		if !allowed && (ticket.StaffID == nil || *ticket.StaffID != info.StaffID) {
			writeError(w, http.StatusForbidden, "forbidden", "ticket is not yours")
			return
		}
	}
	writeData(w, http.StatusOK, ticket)
}

type ticketUpdateReq struct {
	Status   *string `json:"status"`
	Priority *string `json:"priority"`
	StaffID  *int64  `json:"staff_id"`
}

func (s *Server) handleUpdateTicket(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid ticket id")
		return
	}
	ticket, err := s.getTicket(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "ticket not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load ticket")
		return
	}
	var req ticketUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	status := ticket.Status
	if req.Status != nil {
		status = *req.Status
		if status != "open" && status != "answered" && status != "closed" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be open, answered or closed")
			return
		}
	}
	priority := ticket.Priority
	if req.Priority != nil {
		priority = *req.Priority
		if !validTicketPriority(priority) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "priority must be low, normal or high")
			return
		}
	}
	staffID := ticket.StaffID
	if req.StaffID != nil {
		staffID = req.StaffID
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE tickets SET status = ?, priority = ?, staff_id = ? WHERE id = ?`,
		status, priority, staffID, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update ticket")
		return
	}
	s.audit(r, "ticket.update", "ticket", id, map[string]any{"status": status, "priority": priority})
	updated, _ := s.getTicket(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

type ticketMessageReq struct {
	Body string `json:"body"`
}

func (s *Server) handleCreateTicketMessage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid ticket id")
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM tickets WHERE id = ?`, id).Scan(&exists); err != nil || exists == 0 {
		writeError(w, http.StatusNotFound, "not_found", "ticket not found")
		return
	}
	var req ticketMessageReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "body is required")
		return
	}
	info := currentAuth(r)
	var staffID any
	if info != nil {
		staffID = info.StaffID
	}
	if _, err := s.db.ExecContext(r.Context(), `
INSERT INTO ticket_messages (ticket_id, sender, staff_id, body) VALUES (?, 'staff', ?, ?)`,
		id, staffID, req.Body); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create message")
		return
	}
	_, _ = s.db.ExecContext(r.Context(), `UPDATE tickets SET status = 'answered', staff_id = COALESCE(staff_id, ?) WHERE id = ? AND status = 'open'`, staffID, id)
	s.audit(r, "ticket.reply", "ticket", id, nil)
	ticket, _ := s.getTicket(r.Context(), id)
	writeData(w, http.StatusCreated, ticket)
}

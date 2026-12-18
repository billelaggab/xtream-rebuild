package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"xtream-rebuild/internal/auth"
)

type pwCache struct {
	mu    sync.Mutex
	ttl   time.Duration
	items map[string]time.Time
}

func newPWCache(ttl time.Duration) *pwCache {
	return &pwCache{ttl: ttl, items: make(map[string]time.Time)}
}

func (c *pwCache) Valid(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	exp, ok := c.items[key]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(c.items, key)
		return false
	}
	return true
}

func (c *pwCache) Set(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) > 10000 {
		c.items = make(map[string]time.Time)
	}
	c.items[key] = time.Now().Add(c.ttl)
}

type subscriberAuth struct {
	ID             int64
	Username       string
	PasswordHash   string
	PackageID      *int64
	ExpiresAt      *time.Time
	MaxConnections int
	Active         bool
	PlayToken      string
	CreatedAt      time.Time
}

var (
	errSubscriberNotFound = errors.New("subscriber not found")
	errSubscriberInvalid  = errors.New("invalid credentials")
	errSubscriberDisabled = errors.New("account disabled")
	errSubscriberExpired  = errors.New("account expired")
)

func (s *Server) findSubscriberByUsername(ctx context.Context, username string) (*subscriberAuth, error) {
	var sub subscriberAuth
	err := s.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, package_id, expires_at, max_connections, active, play_token, created_at
FROM subscribers WHERE username = ?`, username).Scan(
		&sub.ID, &sub.Username, &sub.PasswordHash, &sub.PackageID, &sub.ExpiresAt,
		&sub.MaxConnections, &sub.Active, &sub.PlayToken, &sub.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errSubscriberNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *Server) authenticateSubscriber(ctx context.Context, username, password string) (*subscriberAuth, error) {
	sub, err := s.findSubscriberByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, errSubscriberNotFound) {
			return nil, errSubscriberInvalid
		}
		return nil, err
	}

	cacheKey := sub.Username + ":" + sub.PasswordHash + ":" + auth.HashToken(password)
	passwordOK := s.pw.Valid(cacheKey)
	if !passwordOK {
		passwordOK = auth.VerifyPassword(password, sub.PasswordHash)
		if passwordOK {
			s.pw.Set(cacheKey)
		}
	}
	if !passwordOK {
		return nil, errSubscriberInvalid
	}
	if !sub.Active {
		return nil, errSubscriberDisabled
	}
	if sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now().UTC()) {
		return nil, errSubscriberExpired
	}
	if auth.NeedsRehash(sub.PasswordHash) {
		if newHash, herr := auth.HashPassword(password); herr == nil {
			if _, uerr := s.db.ExecContext(ctx, `UPDATE subscribers SET password_hash = ? WHERE id = ?`, newHash, sub.ID); uerr != nil {
				log.Printf("subscriber password rehash error: %v", uerr)
			} else {
				sub.PasswordHash = newHash
			}
		}
	}
	return sub, nil
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "username and password are required")
		return
	}

	var (
		staffID      int64
		username     string
		passwordHash string
		roleID       int64
		roleName     string
		permsRaw     []byte
		status       string
	)
	err := s.db.QueryRowContext(r.Context(), `
SELECT a.id, a.username, a.password_hash, a.role_id, r.name, r.permissions, a.status
FROM staff_accounts a JOIN roles r ON r.id = a.role_id
WHERE a.username = ?`, req.Username).Scan(&staffID, &username, &passwordHash, &roleID, &roleName, &permsRaw, &status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	if err != nil {
		log.Printf("login query error: %v", err)
		writeError(w, http.StatusInternalServerError, "server_error", "login failed")
		return
	}
	if !auth.VerifyPassword(req.Password, passwordHash) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	if status != "active" {
		writeError(w, http.StatusForbidden, "account_disabled", "account is disabled")
		return
	}
	if auth.NeedsRehash(passwordHash) {
		if newHash, herr := auth.HashPassword(req.Password); herr == nil {
			if _, uerr := s.db.ExecContext(r.Context(), `UPDATE staff_accounts SET password_hash = ? WHERE id = ?`, newHash, staffID); uerr != nil {
				log.Printf("staff password rehash error: %v", uerr)
			}
		}
	}

	var permissions []string
	if err := json.Unmarshal(permsRaw, &permissions); err != nil {
		permissions = []string{}
	}

	token, err := auth.NewToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create session")
		return
	}
	csrfToken, err := auth.NewToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create session")
		return
	}
	expiresAt := time.Now().UTC().Add(s.cfg.SessionTTL)

	_, _ = s.db.ExecContext(r.Context(), `DELETE FROM admin_sessions WHERE expires_at < UTC_TIMESTAMP(6)`)
	if _, err := s.db.ExecContext(r.Context(), `
INSERT INTO admin_sessions (staff_id, token_hash, csrf_token, expires_at) VALUES (?, ?, ?, ?)`,
		staffID, auth.HashToken(token), csrfToken, expiresAt); err != nil {
		log.Printf("create session error: %v", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not create session")
		return
	}

	secureCookie := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     "xtream_session",
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(s.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   secureCookie,
		SameSite: http.SameSiteLaxMode,
	})

	writeData(w, http.StatusOK, map[string]any{
		"token":      token,
		"csrf_token": csrfToken,
		"expires_at": expiresAt,
		"user": map[string]any{
			"id":          staffID,
			"username":    username,
			"role_id":     roleID,
			"role_name":   roleName,
			"permissions": permissions,
		},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	info := currentAuth(r)
	if info != nil {
		_, _ = s.db.ExecContext(r.Context(), `DELETE FROM admin_sessions WHERE id = ?`, info.SessionID)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "xtream_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeData(w, http.StatusOK, map[string]bool{"logged_out": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	info := currentAuth(r)
	writeData(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":          info.StaffID,
			"username":    info.Username,
			"role_id":     info.RoleID,
			"role_name":   info.RoleName,
			"permissions": info.Permissions,
		},
		"csrf_token": info.CSRF,
	})
}

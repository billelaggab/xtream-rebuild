package api_test

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestEndToEndPhase4LegacyLogin verifies that migrated legacy password hashes
// authenticate, are upgraded to Argon2id on first successful login, and that
// disabled accounts do not get their hashes touched. Set XTREAM_E2E_DSN like
// TestEndToEndPhase1.
func TestEndToEndPhase4LegacyLogin(t *testing.T) {
	dsn := os.Getenv("XTREAM_E2E_DSN")
	if dsn == "" {
		t.Skip("XTREAM_E2E_DSN not set; skipping end-to-end test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	conn, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	resetDatabase(t, conn)

	migrationsDir := filepath.Join("..", "..", "migrations")
	cfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          migrationsDir,
		PublicHost:             "example.test",
		PublicHTTPPort:         "8080",
		InternalToken:          "test-internal-token",
		BootstrapAdminUser:     "admin",
		BootstrapAdminPassword: "test-admin-pass",
		SessionTTL:             time.Hour,
	}
	if err := db.Migrate(ctx, conn, cfg.MigrationsDir); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := api.Bootstrap(ctx, conn, cfg); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	md5Hex := func(s string) string {
		sum := md5.Sum([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	var adminRoleID int64
	if err := conn.QueryRowContext(ctx, `SELECT id FROM roles WHERE name = 'Admin'`).Scan(&adminRoleID); err != nil {
		t.Fatalf("lookup admin role: %v", err)
	}
	legacyStaffPass := "legacy-staff-pass"
	if _, err := conn.ExecContext(ctx, `
INSERT INTO staff_accounts (username, password_hash, role_id, status) VALUES
('legacy_staff', ?, ?, 'active'),
('legacy_disabled', ?, ?, 'disabled')`,
		md5Hex(legacyStaffPass), adminRoleID, md5Hex(legacyStaffPass), adminRoleID); err != nil {
		t.Fatalf("insert legacy staff: %v", err)
	}

	legacySubPass := "legacy-sub-pass"
	if _, err := conn.ExecContext(ctx, `
INSERT INTO subscribers (username, password_hash, max_connections, active, play_token)
VALUES ('legacy_sub', ?, 1, 1, '0123456789abcdef0123456789abcdef')`,
		md5Hex(legacySubPass)); err != nil {
		t.Fatalf("insert legacy subscriber: %v", err)
	}

	srv := httptest.NewServer(api.New(conn, cfg).Handler())
	defer srv.Close()
	client := srv.Client()

	// Wrong password keeps the legacy hash untouched.
	resp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "legacy_staff", "password": "wrong"}, nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()
	var hash string
	if err := conn.QueryRowContext(ctx, `SELECT password_hash FROM staff_accounts WHERE username = 'legacy_staff'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash != md5Hex(legacyStaffPass) {
		t.Fatalf("wrong password changed staff hash to %q", hash)
	}

	// Disabled staff cannot log in and their hash is not rehashed.
	resp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "legacy_disabled", "password": legacyStaffPass}, nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	if err := conn.QueryRowContext(ctx, `SELECT password_hash FROM staff_accounts WHERE username = 'legacy_disabled'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash != md5Hex(legacyStaffPass) {
		t.Fatalf("disabled staff hash was unexpectedly changed to %q", hash)
	}

	// Valid legacy staff login succeeds and upgrades the stored hash.
	resp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "legacy_staff", "password": legacyStaffPass}, nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	if err := conn.QueryRowContext(ctx, `SELECT password_hash FROM staff_accounts WHERE username = 'legacy_staff'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("staff hash was not upgraded to argon2id: %q", hash)
	}
	resp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "legacy_staff", "password": legacyStaffPass}, nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Legacy subscriber authenticates through player_api.php and rehashes.
	playerURL := srv.URL + "/player_api.php?username=legacy_sub&password=" + legacySubPass
	resp = get(t, client, playerURL, nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	if err := conn.QueryRowContext(ctx, `SELECT password_hash FROM subscribers WHERE username = 'legacy_sub'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("subscriber hash was not upgraded to argon2id: %q", hash)
	}
	resp = get(t, client, playerURL, nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
}

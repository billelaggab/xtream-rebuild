package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/auth"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestEndToEndPhase4SecurityHardening verifies the defensive controls around
// admin auth, CSRF, internal endpoints, proxy header trust, legacy input
// handling and metrics exposure. Set XTREAM_E2E_DSN like TestEndToEndPhase1.
func TestEndToEndPhase4SecurityHardening(t *testing.T) {
	dsn := os.Getenv("XTREAM_E2E_DSN")
	if dsn == "" {
		t.Skip("XTREAM_E2E_DSN not set; skipping end-to-end test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	conn, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	resetDatabase(t, conn)

	migrationsDir := filepath.Join("..", "..", "migrations")
	baseCfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          migrationsDir,
		HLSDir:                 t.TempDir(),
		PublicHost:             "example.test",
		PublicHTTPPort:         "8080",
		InternalToken:          "test-internal-token",
		BootstrapAdminUser:     "admin",
		BootstrapAdminPassword: "test-admin-pass",
		SessionTTL:             time.Hour,
		TrustedProxies:         []string{"127.0.0.0/8", "::1/128"},
	}
	if err := db.Migrate(ctx, conn, baseCfg.MigrationsDir); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := api.Bootstrap(ctx, conn, baseCfg); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	// srv trusts loopback (tests connect from 127.0.0.1) as a proxy; srvDirect
	// trusts no proxy headers at all, simulating direct client exposure.
	srv := httptest.NewServer(api.New(conn, baseCfg).Handler())
	defer srv.Close()
	directCfg := baseCfg
	directCfg.TrustedProxies = []string{"none"}
	direct := httptest.NewServer(api.New(conn, directCfg).Handler())
	defer direct.Close()
	client := srv.Client()
	directClient := direct.Client()

	// --- login cookie flags ------------------------------------------------
	loginResp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, loginResp, http.StatusOK)
	var loginOut struct {
		Data struct {
			Token     string `json:"token"`
			CSRF      string `json:"csrf_token"`
			ExpiresAt string `json:"expires_at"`
		} `json:"data"`
	}
	decodeBody(t, loginResp, &loginOut)
	sessionCookie := findCookie(t, loginResp.Cookies(), "xtream_session")
	if !sessionCookie.HttpOnly || sessionCookie.Path != "/" || sessionCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie missing hardening flags: %+v", sessionCookie)
	}
	if sessionCookie.Secure {
		t.Fatal("session cookie must not be Secure on plain HTTP")
	}
	authHeaders := map[string]string{"Authorization": "Bearer " + loginOut.Data.Token}

	httpsLogin := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, map[string]string{"X-Forwarded-Proto": "https"})
	assertStatus(t, httpsLogin, http.StatusOK)
	httpsCookie := findCookie(t, httpsLogin.Cookies(), "xtream_session")
	httpsLogin.Body.Close()
	if !httpsCookie.Secure {
		t.Fatal("session cookie must be Secure behind an HTTPS proxy")
	}

	// --- error envelope and unauth ----------------------------------------
	resp := doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, nil)
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, map[string]string{"Authorization": "Bearer not-a-real-token"})
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/login", strings.NewReader("{broken"), map[string]string{"Content-Type": "application/json"})
	assertErrorEnvelope(t, resp, http.StatusBadRequest, "invalid_json")
	resp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "", "password": ""}, nil)
	assertErrorEnvelope(t, resp, http.StatusUnprocessableEntity, "validation_error")
	resp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "wrong"}, nil)
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "invalid_credentials")

	// --- CSRF for cookie-authenticated writes -----------------------------
	cookieHeader := map[string]string{"Cookie": "xtream_session=" + loginOut.Data.Token}
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, cookieHeader)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	body := `{"name":"Csrf Cat","type":"live"}`
	post := func(headers map[string]string) *http.Response {
		h := map[string]string{"Content-Type": "application/json"}
		for k, v := range headers {
			h[k] = v
		}
		return doReq(t, client, http.MethodPost, srv.URL+"/api/v1/categories", strings.NewReader(body), h)
	}
	resp = post(cookieHeader)
	assertErrorEnvelope(t, resp, http.StatusForbidden, "csrf_error")
	withWrong := map[string]string{"Cookie": cookieHeader["Cookie"], "X-CSRF-Token": "wrong"}
	resp = post(withWrong)
	assertErrorEnvelope(t, resp, http.StatusForbidden, "csrf_error")
	withGood := map[string]string{"Cookie": cookieHeader["Cookie"], "X-CSRF-Token": loginOut.Data.CSRF}
	resp = post(withGood)
	assertStatus(t, resp, http.StatusCreated)
	var catOut struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &catOut)
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/categories/%d", srv.URL, catOut.Data.ID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Logout invalidates the session token.
	logoutLogin := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, logoutLogin, http.StatusOK)
	var logoutSession struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decodeBody(t, logoutLogin, &logoutSession)
	logoutHeaders := map[string]string{"Authorization": "Bearer " + logoutSession.Data.Token}
	resp = doReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/logout", nil, logoutHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, logoutHeaders)
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")

	// --- seeding for legacy checks ----------------------------------------
	category := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "Sec Live", "type": "live"})
	categoryID := idOf(t, category)
	stream := createResource(t, client, srv.URL+"/api/v1/streams", authHeaders, map[string]any{
		"name": "Sec Channel", "type": "live", "category_id": categoryID, "source_url": "http://example.com/sec.m3u8", "enabled": true,
	})
	streamID := idOf(t, stream)
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username": "sec_viewer", "password": "sec-pass-1", "max_connections": 1,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	resp.Body.Close()

	// --- security headers on API and legacy responses ---------------------
	for _, u := range []string{
		srv.URL + "/api/v1/dashboard",
		srv.URL + "/player_api.php?username=sec_viewer&password=sec-pass-1",
		srv.URL + "/does-not-exist",
	} {
		resp = get(t, client, u, authHeaders)
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options=%q", u, got)
		}
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options=%q", u, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy=%q", u, got)
		}
		resp.Body.Close()
	}

	// --- internal control plane -------------------------------------------
	internalHeaders := map[string]string{"X-Internal-Token": baseCfg.InternalToken}
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, nil)
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, map[string]string{"X-Internal-Token": "wrong"})
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired?internal_token="+baseCfg.InternalToken, nil, nil)
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, internalHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Query fallback is scoped to /stream-auth/ only.
	resp = doReq(t, client, http.MethodPost, srv.URL+"/stream-auth/play", strings.NewReader(`{}`), map[string]string{"Content-Type": "application/json"})
	assertErrorEnvelope(t, resp, http.StatusUnauthorized, "unauthorized")
	resp = doReq(t, client, http.MethodPost, srv.URL+"/stream-auth/play?internal_token="+baseCfg.InternalToken, strings.NewReader(`{}`), map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode == http.StatusUnauthorized {
		t.Fatal("stream-auth query token should be accepted as an internal credential")
	}
	resp.Body.Close()

	// --- metrics hygiene ---------------------------------------------------
	resp = get(t, client, srv.URL+"/metrics", nil)
	assertStatus(t, resp, http.StatusOK)
	metricsBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	metrics := string(metricsBody)
	for _, want := range []string{"xtream_build_info", "xtream_auth_failures_total", "xtream_flood_blocks_total"} {
		if !strings.Contains(metrics, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
	for _, secret := range []string{"sec-pass-1", "$argon2id$", baseCfg.InternalToken, "test-admin-pass"} {
		if strings.Contains(metrics, secret) {
			t.Errorf("metrics leaked secret %q", secret)
		}
	}

	// --- role-based access control ----------------------------------------
	role := createResource(t, client, srv.URL+"/api/v1/roles", authHeaders, map[string]any{"name": "Read Only", "permissions": []string{"dashboard.read"}})
	roleID := idOf(t, role)
	limitedHash, err := auth.HashPassword("limited-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO staff_accounts (username, password_hash, role_id, status) VALUES ('limited_staff', ?, ?, 'active')`, limitedHash, roleID); err != nil {
		t.Fatalf("insert limited staff: %v", err)
	}
	limitedLogin := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "limited_staff", "password": "limited-pass-1"}, nil)
	assertStatus(t, limitedLogin, http.StatusOK)
	var limitedOut struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decodeBody(t, limitedLogin, &limitedOut)
	limitedHeaders := map[string]string{"Authorization": "Bearer " + limitedOut.Data.Token}
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, limitedHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/categories", nil, limitedHeaders)
	assertErrorEnvelope(t, resp, http.StatusForbidden, "forbidden")
	resp = doReq(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.anti_share_enabled", strings.NewReader(`"false"`), map[string]string{
		"Authorization": limitedHeaders["Authorization"], "Content-Type": "application/json",
	})
	assertErrorEnvelope(t, resp, http.StatusForbidden, "forbidden")

	// --- proxy header trust ------------------------------------------------
	// A client direct to the API cannot spoof its IP to evade flood limits.
	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.flood_limit_per_minute", 2, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	for i, ip := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3"} {
		resp = get(t, directClient, direct.URL+"/player_api.php?username=sec_viewer&password=sec-pass-1", map[string]string{"X-Forwarded-For": ip})
		want := http.StatusOK
		if i == 2 {
			want = http.StatusTooManyRequests
		}
		if resp.StatusCode != want {
			body, _ := io.ReadAll(resp.Body)
			t.Errorf("direct flood request %d: status %d want %d body=%s", i+1, resp.StatusCode, want, body)
		}
		if i == 2 && resp.Header.Get("Retry-After") == "" {
			t.Error("flood rejection missing Retry-After header")
		}
		resp.Body.Close()
	}
	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.flood_limit_per_minute", 0, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Conversely, behind a trusted proxy the client IP is honoured: blocked
	// IP via X-Forwarded-For is rejected, while direct clients cannot spoof it.
	block := createResource(t, client, srv.URL+"/api/v1/security/blocked", authHeaders, map[string]any{
		"kind": "ip", "pattern": "203.0.113.50", "reason": "security test",
	})
	blockID := idOf(t, block)
	resp = get(t, client, srv.URL+"/player_api.php?username=sec_viewer&password=sec-pass-1", map[string]string{"X-Forwarded-For": "203.0.113.50"})
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = get(t, directClient, direct.URL+"/player_api.php?username=sec_viewer&password=sec-pass-1", map[string]string{"X-Forwarded-For": "203.0.113.50"})
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/security/blocked/%d", srv.URL, blockID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// --- legacy input handling --------------------------------------------
	// SQL injection in credentials must fail authentication cleanly.
	inj := "/player_api.php?username=" + "sec_viewer%27%20OR%20%271%27%3D%271" + "&password=x"
	resp = get(t, directClient, direct.URL+inj, nil)
	assertStatus(t, resp, http.StatusOK)
	var injOut struct {
		UserInfo struct {
			Auth   int    `json:"auth"`
			Status string `json:"status"`
		} `json:"user_info"`
	}
	decodeBody(t, resp, &injOut)
	if injOut.UserInfo.Auth != 0 {
		t.Fatalf("SQL-injection credentials should not authenticate: %+v", injOut)
	}
	resp = get(t, directClient, direct.URL+"/panel_api.php?username=sec_viewer%27%20OR%201%3D1--&password=x", nil)
	if resp.StatusCode == http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(body), "sec_viewer") || strings.Contains(string(body), "max_connections") {
			t.Fatalf("panel_api leaked subscriber data for injection attempt: %s", body)
		}
	}
	resp.Body.Close()

	// Path traversal attempts across legacy delivery routes.
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	traversal := []string{
		"/live/sec_viewer/sec-pass-1/..%2f..%2f..%2fetc%2fpasswd",
		fmt.Sprintf("/live/sec_viewer/sec-pass-1/%d/..%%2f..%%2f..%%2fetc%%2fpasswd", streamID),
		"/movie/sec_viewer/sec-pass-1/..%2f..%2fetc%2fpasswd",
		"/series/sec_viewer/sec-pass-1/..%2f..%2fetc%2fpasswd",
		"/timeshift/sec_viewer/sec-pass-1/60/..%2f..%2fetc%2fpasswd",
	}
	for _, path := range traversal {
		resp = doReq(t, noRedirect, http.MethodGet, srv.URL+path, nil, nil)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s returned 200", path)
		}
		if strings.Contains(string(body), "root:") {
			t.Errorf("%s leaked file contents", path)
		}
		if resp.StatusCode >= 500 {
			t.Errorf("%s returned server error %d", path, resp.StatusCode)
		}
	}
	for _, badSegment := range []string{"shell.sh", "evil.m3u8", "..%2fsecret.ts"} {
		path := fmt.Sprintf("/live/sec_viewer/sec-pass-1/%d/%s", streamID, badSegment)
		resp = get(t, client, srv.URL+path, nil)
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s returned 200", path)
		}
		if resp.StatusCode >= 500 {
			t.Errorf("%s returned server error %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func findCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("cookie %q not found", name)
	return nil
}

func assertErrorEnvelope(t *testing.T, resp *http.Response, wantStatus int, wantCode string) {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read error body: %v", err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("unexpected status %d (want %d): %s", resp.StatusCode, wantStatus, raw)
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("error response is not JSON envelope: %v: %s", err, raw)
	}
	if env.Error.Code != wantCode {
		t.Fatalf("error code %q (want %q): %s", env.Error.Code, wantCode, raw)
	}
	if strings.TrimSpace(env.Error.Message) == "" {
		t.Fatalf("error envelope missing message: %s", raw)
	}
}

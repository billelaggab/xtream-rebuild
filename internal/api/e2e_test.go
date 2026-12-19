package api_test

import (
	"bytes"
	"context"
	"database/sql"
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

	_ "github.com/go-sql-driver/mysql"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestEndToEndPhase1 runs against a real MariaDB/MySQL database.
// Set XTREAM_E2E_DSN to a disposable database DSN, e.g.:
//
//	xtream:xtream@tcp(127.0.0.1:3306)/xtream_test?parseTime=true&multiStatements=true&charset=utf8mb4
//
// All tables in that database are dropped at the start of the test.
func TestEndToEndPhase1(t *testing.T) {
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
	if _, err := os.Stat(migrationsDir); err != nil {
		t.Fatalf("migrations dir not found: %v", err)
	}

	hlsDir := t.TempDir()
	cfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          migrationsDir,
		HLSDir:                 hlsDir,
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

	srv := httptest.NewServer(api.New(conn, cfg).Handler())
	defer srv.Close()
	client := srv.Client()

	// --- health -----------------------------------------------------------
	mustStatus(t, client, http.MethodGet, srv.URL+"/healthz", nil, nil, http.StatusOK)
	mustStatus(t, client, http.MethodGet, srv.URL+"/readyz", nil, nil, http.StatusOK)

	// --- admin login ------------------------------------------------------
	loginResp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "wrong"}, nil)
	assertStatus(t, loginResp, http.StatusUnauthorized)
	loginResp.Body.Close()

	loginResp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, loginResp, http.StatusOK)
	var loginData struct {
		Data struct {
			Token string `json:"token"`
			CSRF  string `json:"csrf_token"`
			User  struct {
				Username string `json:"username"`
			} `json:"user"`
		} `json:"data"`
	}
	decodeBody(t, loginResp, &loginData)
	adminToken := loginData.Data.Token
	csrf := loginData.Data.CSRF
	if adminToken == "" || csrf == "" {
		t.Fatal("login did not return token and csrf_token")
	}

	authHeaders := map[string]string{"Authorization": "Bearer " + adminToken}

	// Unauthenticated admin call must be rejected.
	resp := get(t, client, srv.URL+"/api/v1/dashboard", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	// CSRF enforcement for cookie-authenticated writes.
	loginResp = postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, loginResp, http.StatusOK)
	var cookies []*http.Cookie
	cookies = append(cookies, loginResp.Cookies()...)
	var secondLogin struct {
		Data struct {
			CSRF string `json:"csrf_token"`
		} `json:"data"`
	}
	decodeBody(t, loginResp, &secondLogin)
	csrf2 := secondLogin.Data.CSRF
	if len(cookies) == 0 || csrf2 == "" {
		t.Fatal("login did not set session cookie and csrf token")
	}
	csrfResp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/categories", map[string]any{"name": "CSRF probe", "type": "live"}, cookies, nil)
	assertStatus(t, csrfResp, http.StatusForbidden)
	csrfResp.Body.Close()
	csrfResp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/categories", map[string]any{"name": "CSRF probe", "type": "live"}, cookies, map[string]string{"X-CSRF-Token": csrf2})
	assertStatus(t, csrfResp, http.StatusCreated)
	var catProbe struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, csrfResp, &catProbe)
	// Remove probe category again with bearer auth.
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/categories/%d", srv.URL, catProbe.Data.ID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// --- catalog CRUD -----------------------------------------------------
	category := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "News", "type": "live", "sort_order": 1})
	categoryID := idOf(t, category)

	// Invalid placeholder sources, series via /streams, and mismatched
	// categories are rejected at creation time.
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/streams", map[string]any{
		"name": "Placeholder", "type": "live", "source_url": "#",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/streams", map[string]any{
		"name": "Wrong Category", "type": "vod", "source_url": "http://example.com/movie.mp4", "category_id": categoryID,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/streams", map[string]any{
		"name": "Series Via Streams", "type": "series", "source_url": "http://example.com/episode.mp4",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	stream := createResource(t, client, srv.URL+"/api/v1/streams", authHeaders, map[string]any{
		"name":           "News HD",
		"type":           "live",
		"category_id":    categoryID,
		"source_url":     "http://example.com/live.m3u8",
		"logo_url":       "http://example.com/logo.png",
		"epg_channel_id": "news.hd",
	})
	streamID := idOf(t, stream)

	bouquet := createResource(t, client, srv.URL+"/api/v1/bouquets", authHeaders, map[string]any{"name": "Basic"})
	bouquetID := idOf(t, bouquet)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/items", srv.URL, bouquetID), map[string]any{"stream_id": streamID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	pkg := createResource(t, client, srv.URL+"/api/v1/packages", authHeaders, map[string]any{"name": "Monthly", "max_connections": 1, "duration_days": 30})
	pkgID := idOf(t, pkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, pkgID), map[string]any{"bouquet_id": bouquetID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	subResp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":        "viewer1",
		"password":        "viewer-pass-1",
		"package_id":      pkgID,
		"max_connections": 1,
	}, nil, authHeaders)
	assertStatus(t, subResp, http.StatusCreated)
	subResp.Body.Close()

	// --- start stream & streamd control plane -----------------------------
	resp = doReq(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/streams/%d/start", srv.URL, streamID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, map[string]string{"X-Internal-Token": cfg.InternalToken})
	assertStatus(t, resp, http.StatusOK)
	var desired struct {
		ServerID int64 `json:"server_id"`
		Streams  []struct {
			ID        int64  `json:"id"`
			SourceURL string `json:"source_url"`
		} `json:"streams"`
	}
	decodeBody(t, resp, &desired)
	if desired.ServerID == 0 || len(desired.Streams) != 1 || desired.Streams[0].ID != streamID {
		t.Fatalf("unexpected desired streams: %+v", desired)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	hb := map[string]any{
		"server_id": desired.ServerID,
		"version":   "test",
		"processes": []map[string]any{
			{"stream_id": streamID, "pid": 4321, "status": "running", "last_error": nil, "started_at": now},
		},
	}
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/internal/streamd/heartbeat", hb, nil, map[string]string{"X-Internal-Token": cfg.InternalToken})
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Server should now be online and stream instance running.
	resp = get(t, client, srv.URL+"/api/v1/servers", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var serversResp struct {
		Data []struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	decodeBody(t, resp, &serversResp)
	if len(serversResp.Data) == 0 || serversResp.Data[0].Status != "online" {
		t.Fatalf("expected online server, got %+v", serversResp.Data)
	}

	// --- simulate streamd HLS output --------------------------------------
	streamDir := filepath.Join(hlsDir, "live", fmt.Sprintf("%d", streamID))
	if err := os.MkdirAll(streamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streamDir, "index.m3u8"), []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:4.0,\nseg_00000.ts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streamDir, "seg_00000.ts"), []byte("TS-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}

	// --- legacy player_api.php --------------------------------------------
	legacyQuery := fmt.Sprintf("username=viewer1&password=viewer-pass-1")
	resp = get(t, client, srv.URL+"/player_api.php?"+legacyQuery, nil)
	assertStatus(t, resp, http.StatusOK)
	var userInfo struct {
		UserInfo struct {
			Auth           int    `json:"auth"`
			Username       string `json:"username"`
			Status         string `json:"status"`
			MaxConnections string `json:"max_connections"`
		} `json:"user_info"`
		ServerInfo struct {
			URL  string `json:"url"`
			Port string `json:"port"`
		} `json:"server_info"`
	}
	decodeBody(t, resp, &userInfo)
	if userInfo.UserInfo.Auth != 1 || userInfo.UserInfo.Username != "viewer1" || userInfo.UserInfo.Status != "Active" {
		t.Fatalf("unexpected user_info: %+v", userInfo)
	}
	if userInfo.ServerInfo.URL != "example.test" || userInfo.ServerInfo.Port != "8080" {
		t.Fatalf("unexpected server_info: %+v", userInfo.ServerInfo)
	}

	resp = get(t, client, srv.URL+"/player_api.php?"+legacyQuery+"&action=get_live_categories", nil)
	assertStatus(t, resp, http.StatusOK)
	var cats []map[string]any
	decodeBody(t, resp, &cats)
	if len(cats) != 1 || cats[0]["category_name"] != "News" {
		t.Fatalf("unexpected live categories: %+v", cats)
	}

	resp = get(t, client, srv.URL+"/player_api.php?"+legacyQuery+"&action=get_live_streams&category_id="+fmt.Sprint(categoryID), nil)
	assertStatus(t, resp, http.StatusOK)
	var liveStreams []map[string]any
	decodeBody(t, resp, &liveStreams)
	if len(liveStreams) != 1 || liveStreams[0]["name"] != "News HD" {
		t.Fatalf("unexpected live streams: %+v", liveStreams)
	}

	// Invalid credentials get auth=0.
	resp = get(t, client, srv.URL+"/player_api.php?username=viewer1&password=nope", nil)
	assertStatus(t, resp, http.StatusOK)
	var badAuth struct {
		UserInfo struct {
			Auth int `json:"auth"`
		} `json:"user_info"`
	}
	decodeBody(t, resp, &badAuth)
	if badAuth.UserInfo.Auth != 0 {
		t.Fatal("expected auth=0 for invalid credentials")
	}

	// --- get.php M3U ------------------------------------------------------
	resp = get(t, client, srv.URL+"/get.php?"+legacyQuery+"&type=m3u_plus&output=ts", nil)
	assertStatus(t, resp, http.StatusOK)
	playlist, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{"#EXTM3U", `tvg-id="news.hd"`, "group-title=\"News\"", fmt.Sprintf("http://example.test:8080/live/viewer1/viewer-pass-1/%d.ts", streamID)} {
		if !strings.Contains(string(playlist), want) {
			t.Errorf("playlist missing %q:\n%s", want, playlist)
		}
	}
	resp = get(t, client, srv.URL+"/get.php?username=viewer1&password=bad&type=m3u_plus", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	// --- live HLS delivery + connection limits ----------------------------
	playlistURL := fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d.m3u8", srv.URL, streamID)
	req := mustReq(t, http.MethodGet, playlistURL, nil)
	req.Header.Set("User-Agent", "TestPlayer/1.0")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, resp, http.StatusOK)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "seg_00000.ts") {
		t.Fatalf("unexpected playlist body: %q", body)
	}

	// Second distinct device must hit max_connections=1.
	req = mustReq(t, http.MethodGet, playlistURL, nil)
	req.Header.Set("User-Agent", "OtherDevice/2.0")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// Segment fetch works for the active session.
	req = mustReq(t, http.MethodGet, fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d/seg_00000.ts", srv.URL, streamID), nil)
	req.Header.Set("User-Agent", "TestPlayer/1.0")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, resp, http.StatusOK)
	segBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(segBytes) != "TS-DATA" {
		t.Fatalf("unexpected segment data: %q", segBytes)
	}

	// .ts direct request redirects to HLS playlist.
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = noRedirect.Get(fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d.ts", srv.URL, streamID))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusFound || !strings.HasSuffix(resp.Header.Get("Location"), fmt.Sprintf("/%d.m3u8", streamID)) {
		t.Fatalf("expected redirect to m3u8, got %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp.Body.Close()

	// Wrong password and path traversal attempts are rejected.
	resp = get(t, client, fmt.Sprintf("%s/live/viewer1/wrong/%d.m3u8", srv.URL, streamID), nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = get(t, client, fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d/..%%2f..%%2fsecret.ts", srv.URL, streamID), nil)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("path traversal must not return 200")
	}
	resp.Body.Close()

	// Active sessions should include viewer1.
	resp = get(t, client, srv.URL+"/api/v1/sessions", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var sessionsResp struct {
		Data []struct {
			Username string `json:"username"`
			StreamID int64  `json:"stream_id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &sessionsResp)
	if len(sessionsResp.Data) != 1 || sessionsResp.Data[0].Username != "viewer1" || sessionsResp.Data[0].StreamID != streamID {
		t.Fatalf("unexpected active sessions: %+v", sessionsResp.Data)
	}

	// --- heartbeat with no processes marks instance stopped ---------------
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/internal/streamd/heartbeat", map[string]any{"server_id": desired.ServerID, "version": "test", "processes": []any{}}, nil, map[string]string{"X-Internal-Token": cfg.InternalToken})
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = get(t, client, fmt.Sprintf("%s/api/v1/streams/%d", srv.URL, streamID), authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var streamResp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	decodeBody(t, resp, &streamResp)
	if streamResp.Data.Status != "stopped" {
		t.Fatalf("expected stopped instance after empty heartbeat, got %q", streamResp.Data.Status)
	}

	// --- stop stream: disappears from desired -----------------------------
	resp = doReq(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/streams/%d/stop", srv.URL, streamID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, map[string]string{"X-Internal-Token": cfg.InternalToken})
	assertStatus(t, resp, http.StatusOK)
	decodeBody(t, resp, &desired)
	if len(desired.Streams) != 0 {
		t.Fatalf("expected no desired streams after stop, got %+v", desired.Streams)
	}

	// Enabling a VOD stream is rejected.
	vod := createResource(t, client, srv.URL+"/api/v1/streams", authHeaders, map[string]any{
		"name":       "Movie 1",
		"type":       "vod",
		"source_url": "http://example.com/movie.mp4",
	})
	vodID := idOf(t, vod)
	resp = doReq(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/streams/%d/start", srv.URL, vodID), nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	// --- logout invalidates session ---------------------------------------
	resp = doReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/logout", nil, map[string]string{"Authorization": "Bearer " + adminToken, "X-CSRF-Token": csrf})
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodGet, srv.URL+"/api/v1/dashboard", nil, authHeaders)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func resetDatabase(t *testing.T, conn *sql.DB) {
	t.Helper()
	rows, err := conn.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if _, err := conn.Exec(`SET FOREIGN_KEY_CHECKS = 0`); err != nil {
		t.Fatalf("disable fk checks: %v", err)
	}
	for _, name := range tables {
		if _, err := conn.Exec("DROP TABLE IF EXISTS `" + strings.ReplaceAll(name, "`", "``") + "`"); err != nil {
			t.Fatalf("drop table %s: %v", name, err)
		}
	}
	if _, err := conn.Exec(`SET FOREIGN_KEY_CHECKS = 1`); err != nil {
		t.Fatalf("enable fk checks: %v", err)
	}
}

func mustReq(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func doReq(t *testing.T, client *http.Client, method, url string, body io.Reader, headers map[string]string) *http.Response {
	t.Helper()
	req := mustReq(t, method, url, body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func get(t *testing.T, client *http.Client, url string, headers map[string]string) *http.Response {
	t.Helper()
	return doReq(t, client, http.MethodGet, url, nil, headers)
}

func sendJSON(t *testing.T, client *http.Client, method, url string, payload any, cookies []*http.Cookie, headers map[string]string) *http.Response {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := mustReq(t, method, url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func postJSON(t *testing.T, client *http.Client, url string, payload any, headers map[string]string) *http.Response {
	t.Helper()
	return sendJSON(t, client, http.MethodPost, url, payload, nil, headers)
}

func assertStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("unexpected status: got %d want %d; body=%s", resp.StatusCode, want, body)
	}
}

func mustStatus(t *testing.T, client *http.Client, method, url string, body io.Reader, headers map[string]string, want int) {
	t.Helper()
	resp := doReq(t, client, method, url, body, headers)
	assertStatus(t, resp, want)
	resp.Body.Close()
}

func decodeBody(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode body %q: %v", raw, err)
	}
}

func createResource(t *testing.T, client *http.Client, url string, headers map[string]string, payload any) map[string]any {
	t.Helper()
	resp := sendJSON(t, client, http.MethodPost, url, payload, nil, headers)
	assertStatus(t, resp, http.StatusCreated)
	var out struct {
		Data map[string]any `json:"data"`
	}
	decodeBody(t, resp, &out)
	return out.Data
}

func idOf(t *testing.T, resource map[string]any) int64 {
	t.Helper()
	id, ok := resource["id"].(float64)
	if !ok || id <= 0 {
		t.Fatalf("resource has no numeric id: %+v", resource)
	}
	return int64(id)
}

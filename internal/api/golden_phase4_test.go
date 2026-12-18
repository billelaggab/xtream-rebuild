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
	"regexp"
	"strings"
	"testing"
	"time"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestGoldenLegacyContracts locks the wire format of every legacy client
// surface (player_api, panel_api, get.php, xmltv.php, portal.php, enigma2.php
// and the playback redirects) against golden files in testdata/golden.
//
// Set XTREAM_E2E_DSN to a disposable database and run:
//
//	XTREAM_E2E_DSN=... go test ./internal/api -run TestGoldenLegacyContracts
//
// Regenerate the golden files after an intentional contract change with:
//
//	XTREAM_UPDATE_GOLDEN=1 XTREAM_E2E_DSN=... go test ./internal/api -run TestGoldenLegacyContracts
func TestGoldenLegacyContracts(t *testing.T) {
	dsn := os.Getenv("XTREAM_E2E_DSN")
	if dsn == "" {
		t.Skip("XTREAM_E2E_DSN not set; skipping golden contract test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	conn, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer conn.Close()
	resetDatabase(t, conn)

	cfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          filepath.Join("..", "..", "migrations"),
		HLSDir:                 t.TempDir(),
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

	// --- deterministic catalog -------------------------------------------
	resp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, resp, http.StatusOK)
	var loginOut struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decodeBody(t, resp, &loginOut)
	authHeaders := map[string]string{"Authorization": "Bearer " + loginOut.Data.Token}

	liveCat := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "News", "type": "live", "sort_order": 1})
	liveCatID := idOf(t, liveCat)
	vodCat := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "Action Movies", "type": "vod", "sort_order": 1})
	vodCatID := idOf(t, vodCat)
	seriesCat := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "Drama", "type": "series", "sort_order": 1})
	seriesCatID := idOf(t, seriesCat)

	liveStream := createResource(t, client, srv.URL+"/api/v1/streams", authHeaders, map[string]any{
		"name":           "News HD",
		"type":           "live",
		"category_id":    liveCatID,
		"source_url":     "http://example.com/live.m3u8",
		"logo_url":       "http://example.com/logo.png",
		"epg_channel_id": "news.hd",
		"enabled":        true,
	})
	liveStreamID := idOf(t, liveStream)

	vod := createResource(t, client, srv.URL+"/api/v1/vod", authHeaders, map[string]any{
		"name":                "Big Movie",
		"category_id":         vodCatID,
		"source_url":          "http://example.com/movie.mp4",
		"logo_url":            "http://example.com/poster.jpg",
		"container_extension": "mp4",
		"rating":              7.5,
		"rating_5based":       3.8,
		"plot":                "An action movie",
		"cast":                "Actor One",
		"director":            "Director One",
		"genre":               "Action",
		"release_date":        "2024-01-02",
		"duration_secs":       5400,
	})
	vodID := idOf(t, vod)

	series := createResource(t, client, srv.URL+"/api/v1/series", authHeaders, map[string]any{
		"name":        "Night Show",
		"category_id": seriesCatID,
		"cover_url":   "http://example.com/series.jpg",
		"plot":        "A drama series",
		"rating":      8.1,
	})
	seriesID := idOf(t, series)

	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/series/%d/seasons", srv.URL, seriesID), map[string]any{"season_number": 1, "name": "Season 1"}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	resp.Body.Close()

	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/series/%d/episodes", srv.URL, seriesID), map[string]any{
		"season_number":       1,
		"episode_num":         1,
		"title":               "Pilot",
		"source_url":          "http://example.com/ep1.mp4",
		"container_extension": "mp4",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	var epOut struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epOut)
	episodeID := epOut.Data.ID

	fullBouquet := createResource(t, client, srv.URL+"/api/v1/bouquets", authHeaders, map[string]any{"name": "Full"})
	fullBouquetID := idOf(t, fullBouquet)
	for _, streamID := range []int64{liveStreamID, vodID} {
		resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/items", srv.URL, fullBouquetID), map[string]any{"stream_id": streamID}, nil, authHeaders)
		assertStatus(t, resp, http.StatusOK)
		resp.Body.Close()
	}
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/series", srv.URL, fullBouquetID), map[string]any{"series_id": seriesID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	resp.Body.Close()

	fullPkg := createResource(t, client, srv.URL+"/api/v1/packages", authHeaders, map[string]any{"name": "Full Monthly", "max_connections": 1, "duration_days": 30})
	fullPkgID := idOf(t, fullPkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, fullPkgID), map[string]any{"bouquet_id": fullBouquetID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":        "viewer1",
		"password":        "viewer-pass-1",
		"package_id":      fullPkgID,
		"max_connections": 1,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	var subOut struct {
		Data struct {
			Subscriber struct {
				ID int64 `json:"id"`
			} `json:"subscriber"`
		} `json:"data"`
	}
	decodeBody(t, resp, &subOut)
	subscriberID := subOut.Data.Subscriber.ID

	// Freeze values that would otherwise change between runs.
	if _, err := conn.ExecContext(ctx, `
UPDATE subscribers SET play_token = '0123456789abcdef0123456789abcdef',
  expires_at = '2030-01-01 00:00:00', created_at = '2026-01-01 00:00:00'
WHERE id = ?`, subscriberID); err != nil {
		t.Fatalf("freeze subscriber: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE streams SET created_at = '2026-01-01 00:00:00'`); err != nil {
		t.Fatalf("freeze streams: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO epg_sources (name, url, last_status, programme_count, channel_count)
VALUES ('Golden EPG', 'http://example.com/epg.xml', 'ok', 1, 1)`); err != nil {
		t.Fatalf("insert epg source: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO epg_channels (source_id, xmltv_id, display_name, icon_url)
VALUES (1, 'news.hd', 'News HD', 'http://example.com/logo.png')`); err != nil {
		t.Fatalf("insert epg channel: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO epg_programmes (epg_channel_id, title, description, lang, start_at, stop_at)
VALUES ('news.hd', 'Evening News', 'Daily bulletin', 'en', '2030-01-01 10:00:00', '2030-01-01 11:00:00')`); err != nil {
		t.Fatalf("insert epg programme: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO mag_devices (subscriber_id, mac, model, firmware)
VALUES (?, '00:1A:79:12:34:56', 'MAG254', '218')`, subscriberID); err != nil {
		t.Fatalf("insert mag device: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO enigma_devices (subscriber_id, device_key, name)
VALUES (?, 'ENIGMA-1', 'Living room')`, subscriberID); err != nil {
		t.Fatalf("insert enigma device: %v", err)
	}

	goldenDir := filepath.Join("testdata", "golden")
	q := "username=viewer1&password=viewer-pass-1"
	legacy := func(name, query string, want int) {
		t.Helper()
		goldenGet(t, client, goldenDir, name, srv.URL+"/player_api.php?"+q+query, nil, want)
	}

	// --- player_api.php ---------------------------------------------------
	legacy("player_api_info", "", http.StatusOK)
	legacy("player_api_live_categories", "&action=get_live_categories", http.StatusOK)
	legacy("player_api_live_streams", "&action=get_live_streams", http.StatusOK)
	legacy("player_api_live_streams_category", "&action=get_live_streams&category_id="+fmt.Sprint(liveCatID), http.StatusOK)
	legacy("player_api_vod_categories", "&action=get_vod_categories", http.StatusOK)
	legacy("player_api_vod_streams", "&action=get_vod_streams", http.StatusOK)
	legacy("player_api_vod_info", "&action=get_vod_info&vod_id="+fmt.Sprint(vodID), http.StatusOK)
	legacy("player_api_series_categories", "&action=get_series_categories", http.StatusOK)
	legacy("player_api_series", "&action=get_series", http.StatusOK)
	legacy("player_api_series_info", "&action=get_series_info&series_id="+fmt.Sprint(seriesID), http.StatusOK)
	legacy("player_api_short_epg", "&action=get_short_epg&stream_id="+fmt.Sprint(liveStreamID)+"&limit=4", http.StatusOK)
	legacy("player_api_simple_data_table", "&action=get_simple_data_table&stream_id="+fmt.Sprint(liveStreamID), http.StatusOK)
	legacy("player_api_unknown_action", "&action=not_a_real_action", http.StatusOK)
	goldenGet(t, client, goldenDir, "player_api_bad_credentials",
		srv.URL+"/player_api.php?username=viewer1&password=wrong", nil, http.StatusOK)

	// --- panel_api.php ----------------------------------------------------
	goldenGet(t, client, goldenDir, "panel_api", srv.URL+"/panel_api.php?"+q, nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "panel_api_bad_credentials",
		srv.URL+"/panel_api.php?username=viewer1&password=wrong", nil, http.StatusOK)

	// --- get.php / xmltv.php ---------------------------------------------
	goldenGet(t, client, goldenDir, "get_php_m3u", srv.URL+"/get.php?"+q+"&type=m3u_plus&output=ts", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "get_php_m3u_hls", srv.URL+"/get.php?"+q+"&type=m3u_plus&output=hls", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "get_php_bad_credentials",
		srv.URL+"/get.php?username=viewer1&password=wrong&type=m3u_plus", nil, http.StatusUnauthorized)
	goldenGet(t, client, goldenDir, "xmltv", srv.URL+"/xmltv.php?"+q, nil, http.StatusOK)

	// --- playback redirects ----------------------------------------------
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	goldenGet(t, noRedirect, goldenDir, "live_ts_redirect",
		fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d.ts", srv.URL, liveStreamID), nil, http.StatusFound)
	goldenGet(t, noRedirect, goldenDir, "movie_redirect",
		fmt.Sprintf("%s/movie/viewer1/viewer-pass-1/%d.mp4", srv.URL, vodID), nil, http.StatusFound)
	goldenGet(t, noRedirect, goldenDir, "series_redirect",
		fmt.Sprintf("%s/series/viewer1/viewer-pass-1/%d.mp4", srv.URL, episodeID), nil, http.StatusFound)

	// --- portal.php (MAG/Stalker) ----------------------------------------
	portalBase := srv.URL + "/portal.php?mac=00:1A:79:12:34:56&JsHttpRequest=1-xml"
	handshakeResp := get(t, client, portalBase+"&action=handshake", nil)
	handshakeRaw, _ := io.ReadAll(handshakeResp.Body)
	handshakeResp.Body.Close()
	recordGolden(t, goldenDir, "portal_handshake", handshakeResp, handshakeRaw, http.StatusOK)
	var handshake struct {
		Js struct {
			Token string `json:"token"`
		} `json:"js"`
	}
	if err := json.Unmarshal(handshakeRaw, &handshake); err != nil {
		t.Fatalf("decode handshake: %v", err)
	}
	if handshake.Js.Token == "" {
		t.Fatal("portal handshake returned no token")
	}
	portalHeaders := map[string]string{"X-Token": handshake.Js.Token}
	portal := func(name, query string) {
		t.Helper()
		goldenGet(t, client, goldenDir, name, portalBase+query, portalHeaders, http.StatusOK)
	}
	portal("portal_get_profile", "&action=get_profile")
	portal("portal_get_account_info", "&action=get_account_info")
	portal("portal_get_genres", "&action=get_genres")
	portal("portal_get_all_channels", "&action=get_all_channels")
	portal("portal_get_ordered_list", "&action=get_ordered_list&genre="+fmt.Sprint(liveCatID))
	portal("portal_create_link", "&action=create_link&stream_id="+fmt.Sprint(liveStreamID))
	portal("portal_get_vod_categories", "&action=get_vod_categories")
	portal("portal_get_vod_list", "&action=get_vod_list")
	portal("portal_get_series_categories", "&action=get_series_categories")
	portal("portal_get_series", "&action=get_series")
	goldenGet(t, client, goldenDir, "portal_bad_token", portalBase+"&action=get_profile",
		map[string]string{"X-Token": "invalid-token"}, http.StatusUnauthorized)

	// --- enigma2.php ------------------------------------------------------
	enigmaQuery := "username=viewer1&password=viewer-pass-1&device_key=ENIGMA-1"
	goldenGet(t, client, goldenDir, "enigma_live_categories",
		srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_live_categories", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "enigma_live_streams",
		srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_live_streams", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "enigma_vod_categories",
		srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_vod_categories", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "enigma_series",
		srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_series", nil, http.StatusOK)
	goldenGet(t, client, goldenDir, "enigma_bad_credentials",
		srv.URL+"/enigma2.php?username=viewer1&password=wrong&type=get_live_categories", nil, http.StatusUnauthorized)
}

// ---------------------------------------------------------------------------
// Golden helpers
// ---------------------------------------------------------------------------

// Keys whose values change between runs (timestamps, issued tokens, counters).
var goldenDynamicKeys = map[string]bool{
	"added":            true,
	"created_at":       true,
	"updated_at":       true,
	"last_modified":    true,
	"exp_date":         true,
	"expires":          true,
	"expires_at":       true,
	"end_date":         true,
	"timestamp_now":    true,
	"time_now":         true,
	"start":            true,
	"stop":             true,
	"start_timestamp":  true,
	"stop_timestamp":   true,
	"token":            true,
	"random":           true,
	"last_seen_at":     true,
	"last_imported_at": true,
}

var goldenDateTimeRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})?$`)
var goldenXMLTimeRE = regexp.MustCompile(`(start|stop)="[^"]*"`)

func goldenGet(t *testing.T, client *http.Client, dir, name, url string, headers map[string]string, wantStatus int) {
	t.Helper()
	resp := doReq(t, client, http.MethodGet, url, nil, headers)
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("%s: read body: %v", name, err)
	}
	recordGolden(t, dir, name, resp, raw, wantStatus)
}

func recordGolden(t *testing.T, dir, name string, resp *http.Response, raw []byte, wantStatus int) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s: unexpected status %d (want %d): %s", name, resp.StatusCode, wantStatus, raw)
	}
	contentType := resp.Header.Get("Content-Type")
	body := normalizeGoldenBody(contentType, raw)
	result := fmt.Sprintf("status: %d\ncontent-type: %s\nlocation: %s\n---\n%s",
		resp.StatusCode, contentType, resp.Header.Get("Location"), body)

	path := filepath.Join(dir, name+".golden")
	if os.Getenv("XTREAM_UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create golden dir: %v", err)
		}
		if err := os.WriteFile(path, []byte(result), 0o644); err != nil {
			t.Fatalf("write golden %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: golden file missing (%v); run with XTREAM_UPDATE_GOLDEN=1 to create it", name, err)
	}
	if string(want) != result {
		t.Errorf("%s: response no longer matches %s\n--- want ---\n%s\n--- got ---\n%s", name, path, want, result)
	}
}

func normalizeGoldenBody(contentType string, raw []byte) string {
	body := string(raw)
	trimmed := strings.TrimSpace(body)
	if strings.Contains(contentType, "json") || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return body
		}
		v = normalizeGoldenValue("", v)
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return body
		}
		return buf.String()
	}
	if strings.Contains(contentType, "xml") || strings.HasPrefix(trimmed, "<") {
		return goldenXMLTimeRE.ReplaceAllString(body, `$1="<datetime>"`)
	}
	return body
}

func normalizeGoldenValue(key string, v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, vv := range x {
			x[k] = normalizeGoldenValue(k, vv)
		}
		return x
	case []any:
		for i := range x {
			x[i] = normalizeGoldenValue("", x[i])
		}
		return x
	case string:
		if goldenDynamicKeys[key] || goldenDateTimeRE.MatchString(x) {
			return "<dynamic>"
		}
		return x
	case float64:
		if goldenDynamicKeys[key] {
			return "<dynamic>"
		}
		return x
	default:
		return v
	}
}

package api_test

import (
	"context"
	"encoding/base64"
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
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestEndToEndPhase3 covers multi-server telemetry, transcoding profiles,
// on-demand/TV archive flags, the MAG portal, Enigma2, security controls and
// the streaming auth hooks against a real database.
// Set XTREAM_E2E_DSN like TestEndToEndPhase1.
func TestEndToEndPhase3(t *testing.T) {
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

	internalHeaders := map[string]string{"X-Internal-Token": cfg.InternalToken}

	// --- admin login ------------------------------------------------------
	resp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, resp, http.StatusOK)
	var loginOut struct {
		Data struct {
			Token string `json:"token"`
			CSRF  string `json:"csrf_token"`
		} `json:"data"`
	}
	decodeBody(t, resp, &loginOut)
	if loginOut.Data.Token == "" {
		t.Fatal("login returned no token")
	}
	authHeaders := map[string]string{"Authorization": "Bearer " + loginOut.Data.Token}

	decodeData := func(resp *http.Response, dst any) {
		t.Helper()
		assertStatus(t, resp, http.StatusOK)
		decodeBody(t, resp, dst)
	}

	// --- second load-balancing server -------------------------------------
	secondServer := createResource(t, client, srv.URL+"/api/v1/servers", authHeaders, map[string]any{
		"name": "Edge 2", "host": "127.0.0.1", "http_port": 9, "https_port": 9, "rtmp_port": 9,
	})
	secondServerID := idOf(t, secondServer)
	if secondServer["is_main"] != false {
		t.Fatalf("second server must not be main: %+v", secondServer)
	}

	var serverOut struct {
		Data struct {
			ID       int64   `json:"id"`
			Name     string  `json:"name"`
			Status   string  `json:"status"`
			CPU      float64 `json:"cpu_percent"`
			Max      int     `json:"max_streams"`
			Agent    string  `json:"agent_version"`
			Streams  int     `json:"active_streams"`
			Clients  int     `json:"active_clients"`
			IsMain   bool    `json:"is_main"`
			LastBeat *string `json:"last_heartbeat_at"`
		} `json:"data"`
	}
	decodeData(get(t, client, fmt.Sprintf("%s/api/v1/servers/%d", srv.URL, secondServerID), authHeaders), &serverOut)
	if serverOut.Data.ID != secondServerID || serverOut.Data.Name != "Edge 2" {
		t.Fatalf("unexpected server: %+v", serverOut.Data)
	}
	resp = get(t, client, fmt.Sprintf("%s/api/v1/servers/%d", srv.URL, 999999), authHeaders)
	assertStatus(t, resp, http.StatusNotFound)
	resp.Body.Close()

	// Connection test is informational and must not fail for an offline host.
	var testOut struct {
		Data struct {
			ServerID     int64 `json:"server_id"`
			Reachable    bool  `json:"reachable"`
			TCPReachable bool  `json:"tcp_reachable"`
		} `json:"data"`
	}
	decodeData(doReq(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/servers/%d/test", srv.URL, secondServerID), nil, authHeaders), &testOut)
	if testOut.Data.ServerID != secondServerID || testOut.Data.Reachable {
		t.Fatalf("unexpected server test result: %+v", testOut.Data)
	}

	// --- transcoding profile ---------------------------------------------
	profile := createResource(t, client, srv.URL+"/api/v1/transcoding", authHeaders, map[string]any{
		"name": "720p", "video_codec": "libx264", "audio_codec": "aac",
		"video_bitrate_kbps": 2500, "audio_bitrate_kbps": 128,
		"width": 1280, "height": 720, "preset": "veryfast",
	})
	profileID := idOf(t, profile)
	if profile["video_bitrate_kbps"] != float64(2500) {
		t.Fatalf("unexpected transcoding profile: %+v", profile)
	}

	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/transcoding", map[string]any{
		"name": "720p", "video_bitrate_kbps": 1000, "audio_bitrate_kbps": 128,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusConflict)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/transcoding", map[string]any{
		"name": "broken", "video_bitrate_kbps": 10, "audio_bitrate_kbps": 128,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	// --- catalog + subscriber --------------------------------------------
	category := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "News", "type": "live"})
	categoryID := idOf(t, category)

	stream := createResource(t, client, srv.URL+"/api/v1/streams", authHeaders, map[string]any{
		"name":                 "News HD",
		"type":                 "live",
		"category_id":          categoryID,
		"source_url":           "http://example.com/live.m3u8",
		"logo_url":             "http://example.com/logo.png",
		"epg_channel_id":       "news.hd",
		"enabled":              true,
		"server_id":            secondServerID,
		"transcode_profile_id": profileID,
		"on_demand":            true,
		"tv_archive":           true,
		"tv_archive_duration":  3,
	})
	streamID := idOf(t, stream)
	if stream["on_demand"] != true || stream["tv_archive"] != true {
		t.Fatalf("phase 3 stream flags not stored: %+v", stream)
	}

	bouquet := createResource(t, client, srv.URL+"/api/v1/bouquets", authHeaders, map[string]any{"name": "Basic"})
	bouquetID := idOf(t, bouquet)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/items", srv.URL, bouquetID), map[string]any{"stream_id": streamID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	pkg := createResource(t, client, srv.URL+"/api/v1/packages", authHeaders, map[string]any{"name": "Monthly", "max_connections": 5, "duration_days": 30})
	pkgID := idOf(t, pkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, pkgID), map[string]any{"bouquet_id": bouquetID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	var subOut struct {
		Data struct {
			Subscriber struct {
				ID        int64  `json:"id"`
				Username  string `json:"username"`
				PlayToken string `json:"play_token"`
			} `json:"subscriber"`
		} `json:"data"`
	}
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username": "viewer1", "password": "viewer-pass-1", "package_id": pkgID, "max_connections": 5,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	decodeBody(t, resp, &subOut)
	subscriberID := subOut.Data.Subscriber.ID
	playToken := subOut.Data.Subscriber.PlayToken
	if subscriberID == 0 || playToken == "" {
		t.Fatalf("subscriber create returned no id/play_token: %+v", subOut.Data)
	}

	// --- desired streams: per-server assignment ---------------------------
	resp = get(t, client, srv.URL+"/internal/streamd/desired", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()
	resp = get(t, client, srv.URL+"/internal/streamd/desired", map[string]string{"X-Internal-Token": "wrong"})
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	type desiredStream struct {
		ID                 int64  `json:"id"`
		Name               string `json:"name"`
		ServerID           int64  `json:"server_id"`
		OnDemand           bool   `json:"on_demand"`
		TVArchive          bool   `json:"tv_archive"`
		TVArchiveDuration  int    `json:"tv_archive_duration"`
		TranscodeProfileID *int64 `json:"transcode_profile_id"`
		TranscodeProfile   *struct {
			ID               int64  `json:"id"`
			Name             string `json:"name"`
			VideoBitrateKbps int    `json:"video_bitrate_kbps"`
			Width            int    `json:"width"`
			Height           int    `json:"height"`
		} `json:"transcode_profile"`
	}
	type desiredOut struct {
		ServerID int64           `json:"server_id"`
		Streams  []desiredStream `json:"streams"`
	}

	var mainDesired desiredOut
	decodeData(get(t, client, srv.URL+"/internal/streamd/desired", internalHeaders), &mainDesired)
	if mainDesired.ServerID == secondServerID {
		t.Fatalf("default server must be the main server, got %d", mainDesired.ServerID)
	}
	if len(mainDesired.Streams) != 0 {
		t.Fatalf("main server must not receive streams assigned to another server: %+v", mainDesired.Streams)
	}

	var edgeDesired desiredOut
	decodeData(get(t, client, fmt.Sprintf("%s/internal/streamd/desired?server_id=%d", srv.URL, secondServerID), internalHeaders), &edgeDesired)
	if edgeDesired.ServerID != secondServerID || len(edgeDesired.Streams) != 1 {
		t.Fatalf("unexpected edge desired streams: %+v", edgeDesired)
	}
	ds := edgeDesired.Streams[0]
	if ds.ID != streamID || !ds.OnDemand || !ds.TVArchive || ds.TVArchiveDuration != 3 {
		t.Fatalf("unexpected desired stream flags: %+v", ds)
	}
	if ds.TranscodeProfile == nil || ds.TranscodeProfile.Name != "720p" || ds.TranscodeProfile.Width != 1280 {
		t.Fatalf("desired stream missing transcode profile: %+v", ds)
	}

	var headerDesired desiredOut
	decodeData(get(t, client, srv.URL+"/internal/streamd/desired", map[string]string{
		"X-Internal-Token": cfg.InternalToken,
		"X-Server-Id":      fmt.Sprintf("%d", secondServerID),
	}), &headerDesired)
	if headerDesired.ServerID != secondServerID || len(headerDesired.Streams) != 1 {
		t.Fatalf("X-Server-Id selection failed: %+v", headerDesired)
	}

	// --- heartbeat + telemetry -------------------------------------------
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/internal/streamd/heartbeat", map[string]any{}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	startedAt := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/internal/streamd/heartbeat", map[string]any{
		"server_id":      secondServerID,
		"agent_version":  "0.3.0-test",
		"cpu_percent":    42.5,
		"load_avg":       1.25,
		"mem_percent":    61.5,
		"net_mbps":       120.5,
		"active_streams": 1,
		"active_clients": 3,
		"max_streams":    10,
		"processes": []map[string]any{
			{
				"stream_id": streamID, "pid": 4321, "status": "running",
				"restart_count": 2, "bitrate_kbps": 2500, "started_at": startedAt,
				"source": "http://example.com/live.m3u8",
			},
		},
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	decodeData(get(t, client, fmt.Sprintf("%s/api/v1/servers/%d", srv.URL, secondServerID), authHeaders), &serverOut)
	if serverOut.Data.Status != "online" || serverOut.Data.CPU != 42.5 || serverOut.Data.Agent != "0.3.0-test" ||
		serverOut.Data.Streams != 1 || serverOut.Data.Clients != 3 || serverOut.Data.Max != 10 || serverOut.Data.LastBeat == nil {
		t.Fatalf("server telemetry not recorded: %+v", serverOut.Data)
	}

	// Events endpoint accepts agent reports.
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/internal/streamd/events", map[string]any{
		"server_id": secondServerID, "stream_id": streamID, "kind": "error", "message": "ffmpeg restarted",
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// --- health dashboard + metrics --------------------------------------
	var healthOut struct {
		Data struct {
			Version       string         `json:"version"`
			ServersTotal  int            `json:"servers_total"`
			ServersOnline int            `json:"servers_online"`
			Streams       map[string]int `json:"streams"`
			Instances     []struct {
				StreamID     int64  `json:"stream_id"`
				StreamName   string `json:"stream_name"`
				ServerID     int64  `json:"server_id"`
				Status       string `json:"status"`
				RestartCount int    `json:"restart_count"`
				BitrateKbps  int    `json:"bitrate_kbps"`
				LastError    string `json:"last_error"`
			} `json:"instances"`
			InstanceCounts map[string]int `json:"instance_counts"`
		} `json:"data"`
	}
	decodeData(get(t, client, srv.URL+"/api/v1/health", authHeaders), &healthOut)
	if healthOut.Data.Version != "0.3.0" || healthOut.Data.ServersOnline < 1 {
		t.Fatalf("unexpected health summary: %+v", healthOut.Data)
	}
	if healthOut.Data.Streams["live"] != 1 || healthOut.Data.Streams["live_enabled"] != 1 {
		t.Fatalf("unexpected stream counters: %+v", healthOut.Data.Streams)
	}
	foundInstance := false
	for _, inst := range healthOut.Data.Instances {
		if inst.StreamID == streamID {
			foundInstance = true
			if inst.StreamName != "News HD" || inst.ServerID != secondServerID || inst.Status != "running" ||
				inst.RestartCount != 2 || inst.BitrateKbps != 2500 {
				t.Fatalf("unexpected instance telemetry: %+v", inst)
			}
		}
	}
	if !foundInstance || healthOut.Data.InstanceCounts["running"] < 1 {
		t.Fatalf("health dashboard missing running instance: %+v", healthOut.Data)
	}

	resp = get(t, client, srv.URL+"/metrics", nil)
	assertStatus(t, resp, http.StatusOK)
	metrics, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{
		`xtream_build_info{version="0.3.0"} 1`,
		"xtream_servers_total",
		"xtream_servers_online",
		`xtream_stream_instances{status="running"}`,
		`xtream_server_up{server="Edge 2",host="127.0.0.1"} 1`,
		"xtream_server_cpu_percent",
		"xtream_active_sessions",
	} {
		if !strings.Contains(string(metrics), want) {
			t.Errorf("metrics missing %q", want)
		}
	}

	// --- stream-auth hooks -----------------------------------------------
	playBody := map[string]any{"username": "viewer1", "password": "viewer-pass-1", "stream_id": streamID}
	var playOut struct {
		Data struct {
			Allowed   bool   `json:"allowed"`
			PlayURL   string `json:"play_url"`
			StreamID  int64  `json:"stream_id"`
			Container string `json:"container"`
		} `json:"data"`
	}
	decodeData(sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/play", playBody, nil, internalHeaders), &playOut)
	wantPlayURL := fmt.Sprintf("/live/viewer1/viewer-pass-1/%d.m3u8", streamID)
	if !playOut.Data.Allowed || playOut.Data.PlayURL != wantPlayURL {
		t.Fatalf("unexpected stream-auth play response: %+v", playOut.Data)
	}

	// nginx-rtmp cannot send headers: query-token fallback must work.
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/play?internal_token="+cfg.InternalToken,
		map[string]any{"token": playToken, "stream_id": streamID, "container": "ts"}, nil, nil)
	assertStatus(t, resp, http.StatusOK)
	var tokenPlay struct {
		Data struct {
			PlayURL string `json:"play_url"`
		} `json:"data"`
	}
	decodeBody(t, resp, &tokenPlay)
	if !strings.Contains(tokenPlay.Data.PlayURL, playToken) || !strings.HasSuffix(tokenPlay.Data.PlayURL, ".ts") {
		t.Fatalf("play_token playback URL not generated: %+v", tokenPlay.Data)
	}

	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/play", map[string]any{
		"username": "viewer1", "password": "nope", "stream_id": streamID,
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// Blocked IP must be rejected before authentication.
	blockedIP := createResource(t, client, srv.URL+"/api/v1/security/blocked", authHeaders, map[string]any{
		"kind": "ip", "pattern": "203.0.113.9", "reason": "abuse",
	})
	blockedIPID := idOf(t, blockedIP)
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/play", map[string]any{
		"username": "viewer1", "password": "viewer-pass-1", "stream_id": streamID, "ip": "203.0.113.9",
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/security/blocked/%d", srv.URL, blockedIPID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Publish hook is disabled until rtmp.publish_token is configured.
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/publish", map[string]any{
		"app": "live", "name": "cam1", "token": "pub-secret",
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/rtmp.publish_token", "pub-secret", nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/publish", map[string]any{
		"app": "live", "name": "cam1", "token": "wrong",
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/publish?internal_token="+cfg.InternalToken+"&token=pub-secret",
		map[string]any{"app": "live", "name": "cam1"}, nil, nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/stream-auth/publish", map[string]any{
		"app": "live", "token": "pub-secret",
	}, nil, internalHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	// --- MAG / Stalker portal --------------------------------------------
	mag := createResource(t, client, srv.URL+"/api/v1/mag", authHeaders, map[string]any{
		"subscriber_id": subscriberID, "mac": "00:1A:79:12:34:56", "model": "MAG254", "firmware": "218",
	})
	magID := idOf(t, mag)
	if mag["mac"] != "00:1A:79:12:34:56" || mag["status"] != "active" {
		t.Fatalf("unexpected MAG device: %+v", mag)
	}
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/mag", map[string]any{
		"subscriber_id": subscriberID, "mac": "00:1A:79:12:34:56",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusConflict)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/mag", map[string]any{
		"subscriber_id": subscriberID, "mac": "not-a-mac",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	var magList struct {
		Data []struct {
			ID             int64  `json:"id"`
			MAC            string `json:"mac"`
			SubscriberName string `json:"subscriber_username"`
		} `json:"data"`
	}
	decodeData(get(t, client, srv.URL+"/api/v1/mag", authHeaders), &magList)
	if len(magList.Data) != 1 || magList.Data[0].MAC != "00:1A:79:12:34:56" || magList.Data[0].SubscriberName != "viewer1" {
		t.Fatalf("unexpected MAG list: %+v", magList.Data)
	}

	portalBase := srv.URL + "/portal.php?mac=00:1A:79:12:34:56"
	var rawHandshake struct {
		Token  string `json:"token"`
		Random string `json:"random"`
	}
	decodeData(get(t, client, portalBase+"&action=handshake", nil), &rawHandshake)
	if rawHandshake.Token == "" {
		t.Fatal("portal handshake returned no token")
	}

	var wrappedHandshake struct {
		Js struct {
			Token  string `json:"token"`
			Random string `json:"random"`
		} `json:"js"`
	}
	decodeData(get(t, client, portalBase+"&action=handshake&type=stb&JsHttpRequest=1-xml", nil), &wrappedHandshake)
	magToken := wrappedHandshake.Js.Token
	if magToken == "" || wrappedHandshake.Js.Random == "" {
		t.Fatalf("wrapped portal handshake returned no token: %+v", wrappedHandshake)
	}

	// Every other action requires the token.
	resp = get(t, client, portalBase+"&action=get_profile&JsHttpRequest=1-xml", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	var profileOut struct {
		Js map[string]any `json:"js"`
	}
	decodeData(get(t, client, portalBase+"&action=get_profile&JsHttpRequest=1-xml", map[string]string{"X-Token": magToken}), &profileOut)
	if profileOut.Js["mac"] != "00:1A:79:12:34:56" || profileOut.Js["name"] != "viewer1" {
		t.Fatalf("unexpected portal profile: %+v", profileOut.Js)
	}

	var genresOut struct {
		Js struct {
			Data       []map[string]any `json:"data"`
			TotalItems int              `json:"total_items"`
		} `json:"js"`
	}
	decodeData(get(t, client, portalBase+"&action=get_genres&JsHttpRequest=1-xml", map[string]string{"X-Token": magToken}), &genresOut)
	if genresOut.Js.TotalItems != 1 || len(genresOut.Js.Data) != 1 || genresOut.Js.Data[0]["title"] != "News" {
		t.Fatalf("unexpected portal genres: %+v", genresOut.Js)
	}

	var channelsOut struct {
		Js struct {
			Data       []map[string]any `json:"data"`
			TotalItems int              `json:"total_items"`
		} `json:"js"`
	}
	decodeData(get(t, client, portalBase+"&action=get_all_channels&JsHttpRequest=1-xml", map[string]string{"X-Token": magToken}), &channelsOut)
	if channelsOut.Js.TotalItems != 1 || channelsOut.Js.Data[0]["name"] != "News HD" {
		t.Fatalf("unexpected portal channels: %+v", channelsOut.Js)
	}
	if cmd, _ := channelsOut.Js.Data[0]["cmd"].(string); cmd != fmt.Sprintf("/ch/%d_", streamID) {
		t.Fatalf("unexpected portal channel cmd %q", cmd)
	}

	var linkOut struct {
		Js struct {
			Cmd       string `json:"cmd"`
			StreamURL string `json:"stream_url"`
		} `json:"js"`
	}
	decodeData(get(t, client, portalBase+fmt.Sprintf("&action=create_link&stream_id=%d&JsHttpRequest=1-xml", streamID),
		map[string]string{"X-Token": magToken}), &linkOut)
	if !strings.Contains(linkOut.Js.Cmd, fmt.Sprintf("/live/viewer1/%s/%d.m3u8", playToken, streamID)) {
		t.Fatalf("unexpected portal link: %+v", linkOut.Js)
	}

	// 12-hex MAC form is normalized by the portal.
	resp = get(t, client, srv.URL+"/portal.php?mac=001A79123456&action=handshake", nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Disabling the device blocks the handshake until it is re-enabled.
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/mag/%d", srv.URL, magID), map[string]any{"status": "disabled"}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = get(t, client, portalBase+"&action=handshake", nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/mag/%d", srv.URL, magID), map[string]any{"status": "active", "reset_token": true}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = get(t, client, portalBase+"&action=handshake", nil)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Unknown MAC is rejected.
	resp = get(t, client, srv.URL+"/portal.php?mac=00:00:00:00:00:01&action=handshake", nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// --- Enigma2 ----------------------------------------------------------
	enigma := createResource(t, client, srv.URL+"/api/v1/enigma", authHeaders, map[string]any{
		"subscriber_id": subscriberID, "device_key": "ENIGMA-1", "name": "Living room",
	})
	enigmaID := idOf(t, enigma)
	if enigma["device_key"] != "ENIGMA-1" || enigma["status"] != "active" {
		t.Fatalf("unexpected Enigma2 device: %+v", enigma)
	}
	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/enigma", map[string]any{
		"subscriber_id": subscriberID, "device_key": "ENIGMA-1",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusConflict)
	resp.Body.Close()

	var enigmaList struct {
		Data []struct {
			ID             int64  `json:"id"`
			DeviceKey      string `json:"device_key"`
			SubscriberName string `json:"subscriber_username"`
		} `json:"data"`
	}
	decodeData(get(t, client, srv.URL+"/api/v1/enigma", authHeaders), &enigmaList)
	if len(enigmaList.Data) != 1 || enigmaList.Data[0].DeviceKey != "ENIGMA-1" || enigmaList.Data[0].SubscriberName != "viewer1" {
		t.Fatalf("unexpected Enigma2 list: %+v", enigmaList.Data)
	}

	readXML := func(url string, headers map[string]string) (int, string) {
		t.Helper()
		resp := get(t, client, url, headers)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(body)
	}
	enigmaQuery := "username=viewer1&password=viewer-pass-1"

	status, body := readXML(srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_live_categories&device_key=ENIGMA-1", nil)
	if status != http.StatusOK || !strings.Contains(body, "<items><channel>") || !strings.Contains(body, "<category_id>"+fmt.Sprint(categoryID)+"</category_id>") {
		t.Fatalf("unexpected enigma categories (%d): %s", status, body)
	}
	status, body = readXML(srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_live_streams&device_key=ENIGMA-1", nil)
	if status != http.StatusOK || !strings.Contains(body, "<stream_id>"+fmt.Sprint(streamID)+"</stream_id>") ||
		!strings.Contains(body, fmt.Sprintf("/live/viewer1/viewer-pass-1/%d.ts", streamID)) {
		t.Fatalf("unexpected enigma live streams (%d): %s", status, body)
	}

	// HTTP Basic authentication is accepted too.
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("viewer1:viewer-pass-1"))
	status, body = readXML(srv.URL+"/enigma2.php?type=get_live_categories", map[string]string{"Authorization": basic})
	if status != http.StatusOK || !strings.Contains(body, "<items>") {
		t.Fatalf("enigma basic auth failed (%d): %s", status, body)
	}

	// Bad credentials and disabled devices are rejected.
	status, _ = readXML(srv.URL+"/enigma2.php?username=viewer1&password=wrong&type=get_live_categories", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad enigma credentials, got %d", status)
	}
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/enigma/%d", srv.URL, enigmaID), map[string]any{"status": "disabled"}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	status, _ = readXML(srv.URL+"/enigma2.php?"+enigmaQuery+"&type=get_live_categories&device_key=ENIGMA-1", nil)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled enigma device, got %d", status)
	}
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/enigma/%d", srv.URL, enigmaID), map[string]any{"status": "active"}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// --- security: blocked UA, flood limit, anti-sharing ------------------
	blockedUA := createResource(t, client, srv.URL+"/api/v1/security/blocked", authHeaders, map[string]any{
		"kind": "ua", "pattern": "%BadBot%", "reason": "scraper",
	})
	blockedUAID := idOf(t, blockedUA)
	req := mustReq(t, http.MethodGet, srv.URL+"/player_api.php?username=viewer1&password=viewer-pass-1", nil)
	req.Header.Set("User-Agent", "BadBot/1.0")
	blockedResp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, blockedResp, http.StatusForbidden)
	blockedResp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/security/blocked/%d", srv.URL, blockedUAID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.flood_limit_per_minute", 2, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	for i := 1; i <= 3; i++ {
		floodResp := get(t, client, srv.URL+"/player_api.php?username=viewer1&password=viewer-pass-1",
			map[string]string{"X-Forwarded-For": "198.51.100.7"})
		want := http.StatusOK
		if i == 3 {
			want = http.StatusTooManyRequests
		}
		if floodResp.StatusCode != want {
			body, _ := io.ReadAll(floodResp.Body)
			floodResp.Body.Close()
			t.Fatalf("flood request %d: got %d want %d; body=%s", i, floodResp.StatusCode, want, body)
		}
		floodResp.Body.Close()
	}
	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.flood_limit_per_minute", 0, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// Simulate the streamd HLS output for the anti-sharing check.
	streamDir := filepath.Join(hlsDir, "live", fmt.Sprintf("%d", streamID))
	if err := os.MkdirAll(streamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streamDir, "index.m3u8"), []byte("#EXTM3U\n#EXTINF:4.0,\nseg_00000.ts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.anti_share_max_ips", 1, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	playlistURL := fmt.Sprintf("%s/live/viewer1/viewer-pass-1/%d.m3u8", srv.URL, streamID)
	first := get(t, client, playlistURL, map[string]string{"X-Forwarded-For": "10.0.0.1", "User-Agent": "PlayerA/1.0"})
	assertStatus(t, first, http.StatusOK)
	first.Body.Close()
	second := get(t, client, playlistURL, map[string]string{"X-Forwarded-For": "10.0.0.2", "User-Agent": "PlayerA/1.0"})
	assertStatus(t, second, http.StatusForbidden)
	second.Body.Close()

	var eventsOut struct {
		Data []struct {
			Kind       string `json:"kind"`
			ClientIP   string `json:"client_ip"`
			Subscriber string `json:"username"`
			StreamID   *int64 `json:"stream_id"`
		} `json:"data"`
	}
	decodeData(get(t, client, srv.URL+"/api/v1/security/events?kind=anti_share", authHeaders), &eventsOut)
	if len(eventsOut.Data) == 0 || eventsOut.Data[0].Kind != "anti_share" || eventsOut.Data[0].ClientIP != "10.0.0.2" {
		t.Fatalf("anti-share event not recorded: %+v", eventsOut.Data)
	}

	var summaryOut struct {
		Data struct {
			EventsByKind map[string]int `json:"events_by_kind"`
			Last24h      map[string]int `json:"last_24h"`
			BlockedTotal int            `json:"blocked_total"`
			AntiShare    struct {
				Enabled   bool `json:"enabled"`
				MaxIPs    int  `json:"max_ips"`
				HitsTotal int  `json:"hits_total"`
			} `json:"anti_share"`
			Flood struct {
				LimitPerMinute int `json:"limit_per_minute"`
				BlocksTotal    int `json:"blocks_total"`
			} `json:"flood"`
		} `json:"data"`
	}
	decodeData(get(t, client, srv.URL+"/api/v1/security/summary", authHeaders), &summaryOut)
	if !summaryOut.Data.AntiShare.Enabled || summaryOut.Data.AntiShare.MaxIPs != 1 ||
		summaryOut.Data.AntiShare.HitsTotal < 1 || summaryOut.Data.EventsByKind["anti_share"] < 1 ||
		summaryOut.Data.Flood.BlocksTotal < 1 || summaryOut.Data.Last24h["flood"] < 1 {
		t.Fatalf("unexpected security summary: %+v", summaryOut.Data)
	}

	resp = sendJSON(t, client, http.MethodPut, srv.URL+"/api/v1/settings/security.anti_share_max_ips", 2, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	// --- transcoding update/delete ---------------------------------------
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/transcoding/%d", srv.URL, profileID), map[string]any{
		"name": "720p-hq", "preset": "medium", "video_bitrate_kbps": 3000,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var updatedProfile struct {
		Data struct {
			Name             string `json:"name"`
			Preset           string `json:"preset"`
			VideoBitrateKbps int    `json:"video_bitrate_kbps"`
		} `json:"data"`
	}
	decodeBody(t, resp, &updatedProfile)
	if updatedProfile.Data.Name != "720p-hq" || updatedProfile.Data.Preset != "medium" || updatedProfile.Data.VideoBitrateKbps != 3000 {
		t.Fatalf("unexpected transcoding update: %+v", updatedProfile.Data)
	}

	// --- device deletion --------------------------------------------------
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/mag/%d", srv.URL, magID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = get(t, client, portalBase+"&action=handshake", nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/enigma/%d", srv.URL, enigmaID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/transcoding/%d", srv.URL, profileID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/transcoding/%d", srv.URL, profileID), nil, authHeaders)
	assertStatus(t, resp, http.StatusNotFound)
	resp.Body.Close()
}

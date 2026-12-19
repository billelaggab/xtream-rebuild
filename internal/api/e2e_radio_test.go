package api_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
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

func uploadMultipart(t *testing.T, client *http.Client, url string, headers map[string]string, field, filename string, content []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := mustReq(t, http.MethodPost, url, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

// TestEndToEndRadioUploads covers artwork/audio uploads, radio station CRUD,
// ordered playlist management, streamd desired-state output and legacy
// get.php/radio delivery. Requires XTREAM_E2E_DSN (disposable database).
func TestEndToEndRadioUploads(t *testing.T) {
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
	uploadDir := t.TempDir()
	cfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          migrationsDir,
		HLSDir:                 hlsDir,
		UploadDir:              uploadDir,
		MaxUploadBytes:         64,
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

	loginResp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, loginResp, http.StatusOK)
	var loginData struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decodeBody(t, loginResp, &loginData)
	auth := map[string]string{"Authorization": "Bearer " + loginData.Data.Token}

	// --- uploads ----------------------------------------------------------
	type uploadData struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
		URL  string `json:"url"`
		Name string `json:"name"`
		Size int64  `json:"size"`
		Mime string `json:"mime"`
	}
	decodeUpload := func(resp *http.Response, wantStatus int) uploadData {
		t.Helper()
		assertStatus(t, resp, wantStatus)
		if wantStatus >= 400 {
			resp.Body.Close()
			return uploadData{}
		}
		var out struct {
			Data uploadData `json:"data"`
		}
		decodeBody(t, resp, &out)
		return out.Data
	}

	// Invalid kind and disallowed extension are rejected before writing.
	decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=video", auth, "file", "a.mp3", []byte("x")), http.StatusUnprocessableEntity)
	decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=artwork", auth, "file", "song.mp3", []byte("x")), http.StatusUnprocessableEntity)
	// Missing file field.
	decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=artwork", auth, "other", "logo.png", []byte("PNG")), http.StatusUnprocessableEntity)

	art := decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=artwork", auth, "file", "logo.png", []byte("PNGDATA")), http.StatusCreated)
	if art.Kind != "artwork" || !strings.HasPrefix(art.Path, "/uploads/artwork/") || art.Mime != "image/png" || art.Size != 7 {
		t.Fatalf("unexpected artwork upload: %+v", art)
	}
	if art.URL != "http://example.test:8080"+art.Path {
		t.Fatalf("artwork url = %q, want host-prefixed %q", art.URL, art.Path)
	}

	audio1 := decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=audio", auth, "file", "track1.mp3", []byte("ID3-FAKE-AUDIO-ONE")), http.StatusCreated)
	audio2 := decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=audio", auth, "file", "track2.ogg", []byte("OggS-FAKE-AUDIO-TWO")), http.StatusCreated)
	if audio1.Kind != "audio" || !strings.HasPrefix(audio1.Path, "/uploads/audio/") || audio1.Mime != "audio/mpeg" {
		t.Fatalf("unexpected audio upload: %+v", audio1)
	}
	if audio2.Mime != "audio/ogg" {
		t.Fatalf("unexpected ogg mime: %+v", audio2)
	}

	// Public serving (no auth) with the stored bytes.
	resp := get(t, client, srv.URL+audio1.Path, nil)
	assertStatus(t, resp, http.StatusOK)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ID3-FAKE-AUDIO-ONE" {
		t.Fatalf("served audio body = %q", body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/mpeg" {
		t.Fatalf("served audio content-type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("served audio cache-control = %q", cc)
	}

	// Oversize upload (limit 64 bytes).
	decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=audio", auth, "file", "big.mp3", bytes.Repeat([]byte("x"), 100)), http.StatusRequestEntityTooLarge)

	// Delete upload.
	extra := decodeUpload(uploadMultipart(t, client, srv.URL+"/api/v1/uploads?kind=audio", auth, "file", "delete-me.wav", []byte("RIFF")), http.StatusCreated)
	resp = doReq(t, client, http.MethodDelete, srv.URL+"/api/v1/uploads/audio/"+filepath.Base(extra.Path), nil, auth)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = get(t, client, srv.URL+extra.Path, nil)
	assertStatus(t, resp, http.StatusNotFound)
	resp.Body.Close()

	// --- radio categories & stations --------------------------------------
	radioCat := createResource(t, client, srv.URL+"/api/v1/categories", auth, map[string]any{"name": "Radio", "type": "radio", "sort_order": 1})
	radioCatID := idOf(t, radioCat)
	liveCat := createResource(t, client, srv.URL+"/api/v1/categories", auth, map[string]any{"name": "TV", "type": "live", "sort_order": 2})
	liveCatID := idOf(t, liveCat)

	resp = postJSON(t, client, srv.URL+"/api/v1/radio", map[string]any{
		"name":        "Bad Cat",
		"category_id": liveCatID,
		"enabled":     true,
	}, auth)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()

	type stationData struct {
		ID         int64  `json:"id"`
		Name       string `json:"name"`
		CategoryID *int64 `json:"category_id"`
		LogoURL    string `json:"logo_url"`
		Enabled    bool   `json:"enabled"`
		TrackCount int    `json:"track_count"`
		Tracks     []struct {
			ID        int64  `json:"id"`
			Position  int    `json:"position"`
			Title     string `json:"title"`
			SourceURL string `json:"source_url"`
		} `json:"tracks"`
	}
	stationResp := postJSON(t, client, srv.URL+"/api/v1/radio", map[string]any{
		"name":        "Radio One",
		"category_id": radioCatID,
		"logo_url":    art.URL,
		"enabled":     true,
	}, auth)
	assertStatus(t, stationResp, http.StatusCreated)
	var created struct {
		Data stationData `json:"data"`
	}
	decodeBody(t, stationResp, &created)
	stationID := created.Data.ID
	if stationID == 0 || created.Data.Name != "Radio One" || !created.Data.Enabled {
		t.Fatalf("unexpected created station: %+v", created.Data)
	}

	resp = get(t, client, srv.URL+"/api/v1/radio", auth)
	assertStatus(t, resp, http.StatusOK)
	var list struct {
		Data []stationData `json:"data"`
	}
	decodeBody(t, resp, &list)
	if len(list.Data) != 1 || list.Data[0].ID != stationID {
		t.Fatalf("unexpected radio list: %+v", list.Data)
	}

	// --- ordered tracks ---------------------------------------------------
	type trackData struct {
		ID        int64  `json:"id"`
		Position  int    `json:"position"`
		Title     string `json:"title"`
		SourceURL string `json:"source_url"`
	}
	addTrack := func(title, source string, want int) trackData {
		t.Helper()
		resp := postJSON(t, client, fmt.Sprintf("%s/api/v1/radio/%d/tracks", srv.URL, stationID), map[string]any{
			"title": title, "source_url": source,
		}, auth)
		assertStatus(t, resp, want)
		if want >= 400 {
			resp.Body.Close()
			return trackData{}
		}
		var out struct {
			Data trackData `json:"data"`
		}
		decodeBody(t, resp, &out)
		return out.Data
	}
	t1 := addTrack("First", audio1.Path, http.StatusCreated)
	t2 := addTrack("Second", "https://example.com/live.mp3", http.StatusCreated)
	t3 := addTrack("Third", audio2.Path, http.StatusCreated)
	if t1.Position != 1 || t2.Position != 2 || t3.Position != 3 {
		t.Fatalf("unexpected initial positions: %+v %+v %+v", t1, t2, t3)
	}
	addTrack("Bad", "file:///etc/passwd", http.StatusUnprocessableEntity)
	addTrack("Bad", "/uploads/artwork/1700000000-0123456789abcdef.png", http.StatusUnprocessableEntity)

	getStation := func() stationData {
		t.Helper()
		resp := get(t, client, fmt.Sprintf("%s/api/v1/radio/%d", srv.URL, stationID), auth)
		assertStatus(t, resp, http.StatusOK)
		var out struct {
			Data stationData `json:"data"`
		}
		decodeBody(t, resp, &out)
		return out.Data
	}
	st := getStation()
	if len(st.Tracks) != 3 || st.Tracks[0].ID != t1.ID || st.Tracks[1].ID != t2.ID || st.Tracks[2].ID != t3.ID {
		t.Fatalf("unexpected tracks after add: %+v", st.Tracks)
	}

	// Reorder validation: missing and duplicate ids.
	orderReq := func(ids []int64, want int) []trackData {
		t.Helper()
		resp := sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/radio/%d/tracks/order", srv.URL, stationID), map[string]any{"ids": ids}, nil, auth)
		assertStatus(t, resp, want)
		if want >= 400 {
			resp.Body.Close()
			return nil
		}
		var out struct {
			Data []trackData `json:"data"`
		}
		decodeBody(t, resp, &out)
		return out.Data
	}
	orderReq([]int64{t3.ID, t1.ID}, http.StatusUnprocessableEntity)
	orderReq([]int64{t3.ID, t1.ID, t1.ID}, http.StatusUnprocessableEntity)

	ordered := orderReq([]int64{t3.ID, t1.ID, t2.ID}, http.StatusOK)
	if len(ordered) != 3 || ordered[0].ID != t3.ID || ordered[1].ID != t1.ID || ordered[2].ID != t2.ID ||
		ordered[0].Position != 1 || ordered[2].Position != 3 {
		t.Fatalf("unexpected order after reorder: %+v", ordered)
	}

	// Delete the middle-of-original track and verify positions are repacked.
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/radio/tracks/%d", srv.URL, t2.ID), nil, auth)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	st = getStation()
	if len(st.Tracks) != 2 || st.Tracks[0].ID != t3.ID || st.Tracks[1].ID != t1.ID ||
		st.Tracks[0].Position != 1 || st.Tracks[1].Position != 2 || st.TrackCount != 2 {
		t.Fatalf("unexpected tracks after delete: %+v", st.Tracks)
	}

	// --- streamd desired state includes the radio station playlist --------
	resp = doReq(t, client, http.MethodGet, srv.URL+"/internal/streamd/desired", nil, map[string]string{"X-Internal-Token": cfg.InternalToken})
	assertStatus(t, resp, http.StatusOK)
	var desired struct {
		Streams []struct {
			ID     int64  `json:"id"`
			Kind   string `json:"kind"`
			Tracks []struct {
				Position  int    `json:"position"`
				Title     string `json:"title"`
				SourceURL string `json:"source_url"`
			} `json:"tracks"`
		} `json:"streams"`
	}
	decodeBody(t, resp, &desired)
	found := false
	for _, s := range desired.Streams {
		if s.ID != stationID {
			continue
		}
		found = true
		if s.Kind != "radio" || len(s.Tracks) != 2 || s.Tracks[0].SourceURL != audio2.Path || s.Tracks[1].SourceURL != audio1.Path ||
			s.Tracks[0].Title != "Third" || s.Tracks[1].Title != "First" {
			t.Fatalf("unexpected desired radio entry: %+v", s)
		}
	}
	if !found {
		t.Fatalf("radio station %d missing from desired streams: %+v", stationID, desired.Streams)
	}

	// --- legacy get.php + /radio delivery ---------------------------------
	bouquet := createResource(t, client, srv.URL+"/api/v1/bouquets", auth, map[string]any{"name": "Radio Bouquet"})
	bouquetID := idOf(t, bouquet)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/items", srv.URL, bouquetID), map[string]any{"stream_id": stationID}, nil, auth)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	pkg := createResource(t, client, srv.URL+"/api/v1/packages", auth, map[string]any{"name": "Radio Monthly", "max_connections": 1, "duration_days": 30})
	pkgID := idOf(t, pkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, pkgID), map[string]any{"bouquet_id": bouquetID}, nil, auth)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	subResp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":        "radio_viewer",
		"password":        "radio-pass-1",
		"package_id":      pkgID,
		"max_connections": 1,
	}, nil, auth)
	assertStatus(t, subResp, http.StatusCreated)
	subResp.Body.Close()

	resp = get(t, client, srv.URL+"/get.php?username=radio_viewer&password=radio-pass-1&type=m3u_plus&output=ts", nil)
	assertStatus(t, resp, http.StatusOK)
	m3u, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	text := string(m3u)
	wantRadio := fmt.Sprintf(`group-title="RADIO | Radio",Radio One`)
	if !strings.Contains(text, wantRadio) || !strings.Contains(text, fmt.Sprintf("/radio/radio_viewer/radio-pass-1/%d.m3u8", stationID)) {
		t.Fatalf("get.php missing radio entry: %s", text)
	}
	if !strings.Contains(text, `tvg-logo="`+art.URL+`"`) {
		t.Fatalf("get.php missing uploaded logo url: %s", text)
	}

	// Simulated streamd HLS output served through /radio/.
	streamDir := filepath.Join(hlsDir, "live", fmt.Sprintf("%d", stationID))
	if err := os.MkdirAll(streamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streamDir, "index.m3u8"), []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:4.0,\nseg_00000.ts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streamDir, "seg_00000.ts"), []byte("TS-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	radioBase := fmt.Sprintf("%s/radio/radio_viewer/radio-pass-1/%d", srv.URL, stationID)
	resp = get(t, client, radioBase+".m3u8", nil)
	assertStatus(t, resp, http.StatusOK)
	playlist, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(playlist), "seg_00000.ts") {
		t.Fatalf("unexpected radio playlist: %q", playlist)
	}
	resp = get(t, client, radioBase+"/seg_00000.ts", nil)
	assertStatus(t, resp, http.StatusOK)
	seg, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(seg) != "TS-DATA" {
		t.Fatalf("unexpected radio segment: %q", seg)
	}

	// Legacy .ts request redirects to the .m3u8 on the /radio/ prefix.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp = doReq(t, noRedirect, http.MethodGet, radioBase+".ts", nil, nil)
	assertStatus(t, resp, http.StatusFound)
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if loc != fmt.Sprintf("/radio/radio_viewer/radio-pass-1/%d.m3u8", stationID) {
		t.Fatalf("radio .ts redirect location = %q", loc)
	}
}

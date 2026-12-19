package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

// TestEndToEndMediaSelection covers the server-side media file browser and
// local playback of VOD and series episodes stored under MEDIA_ROOTS.
// Set XTREAM_E2E_DSN like TestEndToEndPhase1.
func TestEndToEndMediaSelection(t *testing.T) {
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

	mediaDir := t.TempDir()
	actionDir := filepath.Join(mediaDir, "movies", "action")
	if err := os.MkdirAll(actionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actionDir, "Example Movie.mp4"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "movies", "ep1.mkv"), []byte("abcdefghij"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrationsDir := filepath.Join("..", "..", "migrations")
	cfg := config.Config{
		DBDSN:                  dsn,
		MigrationsDir:          migrationsDir,
		HLSDir:                 t.TempDir(),
		PublicHost:             "example.test",
		PublicHTTPPort:         "8080",
		InternalToken:          "test-internal-token",
		BootstrapAdminUser:     "admin",
		BootstrapAdminPassword: "test-admin-pass",
		SessionTTL:             time.Hour,
		MediaRoots:             map[string]string{"media": mediaDir},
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

	resp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": "admin", "password": "test-admin-pass"}, nil)
	assertStatus(t, resp, http.StatusOK)
	var loginOut struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decodeBody(t, resp, &loginOut)
	authHeaders := map[string]string{"Authorization": "Bearer " + loginOut.Data.Token}

	// --- media roots and browsing ----------------------------------------
	resp = get(t, client, srv.URL+"/api/v1/media/roots", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var rootsOut struct {
		Data []struct {
			Key  string `json:"key"`
			Path string `json:"path"`
		} `json:"data"`
	}
	decodeBody(t, resp, &rootsOut)
	if len(rootsOut.Data) != 1 || rootsOut.Data[0].Key != "media" {
		t.Fatalf("unexpected media roots: %+v", rootsOut.Data)
	}

	type mediaEntry struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		IsDir     bool   `json:"is_dir"`
		Size      int64  `json:"size"`
		Extension string `json:"extension"`
		SourceURL string `json:"source_url"`
	}
	listingOf := func(root, path string) []mediaEntry {
		t.Helper()
		u := srv.URL + "/api/v1/media/browse?root=" + url.QueryEscape(root)
		if path != "" {
			u += "&path=" + url.QueryEscape(path)
		}
		resp := get(t, client, u, authHeaders)
		assertStatus(t, resp, http.StatusOK)
		var out struct {
			Data struct {
				Root    string       `json:"root"`
				Path    string       `json:"path"`
				Entries []mediaEntry `json:"entries"`
			} `json:"data"`
		}
		decodeBody(t, resp, &out)
		return out.Data.Entries
	}

	top := listingOf("media", "")
	if len(top) != 1 || !top[0].IsDir || top[0].Name != "movies" {
		t.Fatalf("unexpected top listing: %+v", top)
	}
	movies := listingOf("media", "movies")
	var epEntry *mediaEntry
	foundDir := false
	for i := range movies {
		if movies[i].Name == "action" && movies[i].IsDir {
			foundDir = true
		}
		if movies[i].Name == "ep1.mkv" {
			epEntry = &movies[i]
		}
	}
	if !foundDir || epEntry == nil || epEntry.Extension != "mkv" || !strings.HasPrefix(epEntry.SourceURL, "file://") {
		t.Fatalf("unexpected movies listing: %+v", movies)
	}
	action := listingOf("media", "movies/action")
	if len(action) != 1 {
		t.Fatalf("unexpected action listing: %+v", action)
	}
	movieEntry := action[0]
	if movieEntry.Name != "Example Movie.mp4" || movieEntry.Extension != "mp4" || movieEntry.Size != 10 || !strings.HasPrefix(movieEntry.SourceURL, "file://") {
		t.Fatalf("unexpected movie entry: %+v", movieEntry)
	}

	// Path traversal and unknown roots are rejected.
	resp = get(t, client, srv.URL+"/api/v1/media/browse?root=media&path="+url.QueryEscape("../"), authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()
	resp = get(t, client, srv.URL+"/api/v1/media/browse?root=media&path="+url.QueryEscape("movies/../../"), authHeaders)
	assertStatus(t, resp, http.StatusUnprocessableEntity)
	resp.Body.Close()
	resp = get(t, client, srv.URL+"/api/v1/media/browse?root=unknown", authHeaders)
	assertStatus(t, resp, http.StatusNotFound)
	resp.Body.Close()
	resp = get(t, client, srv.URL+"/api/v1/media/browse?root=media", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	// --- create VOD, series episode and subscriber ------------------------
	vodCat := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "Action", "type": "vod"})
	vodCatID := idOf(t, vodCat)
	seriesCat := createResource(t, client, srv.URL+"/api/v1/categories", authHeaders, map[string]any{"name": "Drama", "type": "series"})
	seriesCatID := idOf(t, seriesCat)

	vod := createResource(t, client, srv.URL+"/api/v1/vod", authHeaders, map[string]any{
		"name":                "Example Movie",
		"category_id":         vodCatID,
		"source_url":          movieEntry.SourceURL,
		"container_extension": movieEntry.Extension,
	})
	vodID := idOf(t, vod)

	series := createResource(t, client, srv.URL+"/api/v1/series", authHeaders, map[string]any{
		"name":        "Local Series",
		"category_id": seriesCatID,
	})
	seriesID := idOf(t, series)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/series/%d/seasons", srv.URL, seriesID), map[string]any{"season_number": 1}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	resp.Body.Close()
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/series/%d/episodes", srv.URL, seriesID), map[string]any{
		"season_number":       1,
		"episode_num":         1,
		"title":               "Pilot",
		"source_url":          epEntry.SourceURL,
		"container_extension": "mkv",
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	var epResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epResp)
	episodeID := epResp.Data.ID

	resp = sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":        "viewer1",
		"password":        "viewer-pass-1",
		"max_connections": 1,
	}, nil, authHeaders)
	assertStatus(t, resp, http.StatusCreated)
	resp.Body.Close()

	// --- local playback with Range and HEAD -------------------------------
	movieURL := fmt.Sprintf("%s/movie/viewer1/viewer-pass-1/%d.mp4", srv.URL, vodID)
	req := mustReq(t, http.MethodGet, movieURL, nil)
	req.Header.Set("Range", "bytes=2-5")
	req.Header.Set("User-Agent", "TestPlayer/1.0")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("movie request: %v", err)
	}
	assertStatus(t, resp, http.StatusPartialContent)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "2345" {
		t.Fatalf("movie range body = %q, want 2345", body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("movie content-type = %q", ct)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "bytes 2-5/10" {
		t.Fatalf("movie content-range = %q", cr)
	}

	req = mustReq(t, http.MethodHead, movieURL, nil)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("movie HEAD: %v", err)
	}
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	if cl := resp.Header.Get("Content-Length"); cl != "10" {
		t.Fatalf("movie HEAD content-length = %q, want 10", cl)
	}

	seriesURL := fmt.Sprintf("%s/series/viewer1/viewer-pass-1/%d.mkv", srv.URL, episodeID)
	req = mustReq(t, http.MethodGet, seriesURL, nil)
	req.Header.Set("Range", "bytes=2-5")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("episode request: %v", err)
	}
	assertStatus(t, resp, http.StatusPartialContent)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "cdef" {
		t.Fatalf("episode range body = %q, want cdef", body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/x-matroska" {
		t.Fatalf("episode content-type = %q", ct)
	}
}

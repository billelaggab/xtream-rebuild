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

// TestEndToEndPhase2 covers VOD, series, EPG/XMLTV, panel_api.php,
// playback redirects, roles, resellers and support tickets against a real
// database. Set XTREAM_E2E_DSN like TestEndToEndPhase1.
func TestEndToEndPhase2(t *testing.T) {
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

	login := func(username, password string) (string, string) {
		t.Helper()
		resp := postJSON(t, client, srv.URL+"/api/v1/auth/login", map[string]string{"username": username, "password": password}, nil)
		assertStatus(t, resp, http.StatusOK)
		var out struct {
			Data struct {
				Token string `json:"token"`
				CSRF  string `json:"csrf_token"`
			} `json:"data"`
		}
		decodeBody(t, resp, &out)
		if out.Data.Token == "" {
			t.Fatalf("login %s returned no token", username)
		}
		return out.Data.Token, out.Data.CSRF
	}

	adminToken, _ := login("admin", "test-admin-pass")
	authHeaders := map[string]string{"Authorization": "Bearer " + adminToken}

	// --- catalog setup ----------------------------------------------------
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

	resp := sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/series/%d/seasons", srv.URL, seriesID), map[string]any{"season_number": 1, "name": "Season 1"}, nil, authHeaders)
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
	var epResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epResp)
	episodeID := epResp.Data.ID
	if episodeID == 0 {
		t.Fatal("episode create returned no id")
	}

	// Full bouquet includes live, VOD and the series.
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

	// Live-only bouquet for restriction checks.
	liveBouquet := createResource(t, client, srv.URL+"/api/v1/bouquets", authHeaders, map[string]any{"name": "Live Only"})
	liveBouquetID := idOf(t, liveBouquet)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/bouquets/%d/items", srv.URL, liveBouquetID), map[string]any{"stream_id": liveStreamID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	fullPkg := createResource(t, client, srv.URL+"/api/v1/packages", authHeaders, map[string]any{"name": "Full Monthly", "max_connections": 1, "duration_days": 30})
	fullPkgID := idOf(t, fullPkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, fullPkgID), map[string]any{"bouquet_id": fullBouquetID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	livePkg := createResource(t, client, srv.URL+"/api/v1/packages", authHeaders, map[string]any{"name": "Live Monthly", "max_connections": 1, "duration_days": 30})
	livePkgID := idOf(t, livePkg)
	resp = sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/packages/%d/bouquets", srv.URL, livePkgID), map[string]any{"bouquet_id": liveBouquetID}, nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()

	createSubscriber := func(username, password string, pkgID int64) int64 {
		t.Helper()
		resp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
			"username":        username,
			"password":        password,
			"package_id":      pkgID,
			"max_connections": 1,
		}, nil, authHeaders)
		assertStatus(t, resp, http.StatusCreated)
		var out struct {
			Data struct {
				Subscriber struct {
					ID int64 `json:"id"`
				} `json:"subscriber"`
			} `json:"data"`
		}
		decodeBody(t, resp, &out)
		if out.Data.Subscriber.ID == 0 {
			t.Fatalf("subscriber %s create returned no id", username)
		}
		return out.Data.Subscriber.ID
	}
	createSubscriber("viewer1", "viewer-pass-1", fullPkgID)
	liveOnlySubID := createSubscriber("liveonly", "live-pass-1", livePkgID)

	// --- EPG source + XMLTV import ---------------------------------------
	now := time.Now().UTC()
	xmltvBody := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="news.hd"><display-name>News HD</display-name><icon src="http://example.com/logo.png"/></channel>
  <channel id="other.ch"><display-name>Other Channel</display-name></channel>
  <programme start="%s +0000" stop="%s +0000" channel="news.hd">
    <title lang="en">Evening News</title>
    <desc lang="en">Daily bulletin</desc>
  </programme>
  <programme start="%s +0000" stop="%s +0000" channel="other.ch">
    <title lang="en">Other Show</title>
  </programme>
</tv>`,
		now.Add(-10*time.Minute).Format("20060102150405"),
		now.Add(2*time.Hour).Format("20060102150405"),
		now.Add(-10*time.Minute).Format("20060102150405"),
		now.Add(1*time.Hour).Format("20060102150405"),
	)
	xmltvServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, xmltvBody)
	}))
	defer xmltvServer.Close()

	epgSource := createResource(t, client, srv.URL+"/api/v1/epg/sources", authHeaders, map[string]any{
		"name": "Local EPG",
		"url":  xmltvServer.URL + "/epg.xml",
	})
	epgSourceID := idOf(t, epgSource)

	importResp := doReq(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/epg/sources/%d/import", srv.URL, epgSourceID), nil, authHeaders)
	assertStatus(t, importResp, http.StatusOK)
	var importOut struct {
		Data struct {
			Channels   int `json:"channels"`
			Programmes int `json:"programmes"`
		} `json:"data"`
	}
	decodeBody(t, importResp, &importOut)
	if importOut.Data.Channels != 2 || importOut.Data.Programmes != 2 {
		t.Fatalf("unexpected EPG import counts: %+v", importOut.Data)
	}

	// Admin EPG listings.
	resp = get(t, client, srv.URL+"/api/v1/epg/channels", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var epgChannels struct {
		Data []struct {
			XmltvID        string `json:"xmltv_id"`
			DisplayName    string `json:"display_name"`
			ProgrammeCount int    `json:"programme_count"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epgChannels)
	if len(epgChannels.Data) != 2 {
		t.Fatalf("expected 2 EPG channels, got %+v", epgChannels.Data)
	}
	resp = get(t, client, srv.URL+"/api/v1/epg/programmes?channel_id=news.hd", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var epgProgrammes struct {
		Data []struct {
			EpgChannelID string `json:"epg_channel_id"`
			Title        string `json:"title"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epgProgrammes)
	if len(epgProgrammes.Data) != 1 || epgProgrammes.Data[0].Title != "Evening News" {
		t.Fatalf("unexpected EPG programmes: %+v", epgProgrammes.Data)
	}
	resp = get(t, client, srv.URL+"/api/v1/epg/sources", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var epgSources struct {
		Data []struct {
			LastStatus     string `json:"last_status"`
			ChannelCount   int    `json:"channel_count"`
			ProgrammeCount int    `json:"programme_count"`
		} `json:"data"`
	}
	decodeBody(t, resp, &epgSources)
	if len(epgSources.Data) != 1 || epgSources.Data[0].LastStatus != "ok" || epgSources.Data[0].ChannelCount != 2 || epgSources.Data[0].ProgrammeCount != 2 {
		t.Fatalf("unexpected EPG source state: %+v", epgSources.Data)
	}

	// --- legacy player_api.php: VOD / series / EPG -----------------------
	q := "username=viewer1&password=viewer-pass-1"
	decodeOK := func(resp *http.Response, dst any) {
		t.Helper()
		assertStatus(t, resp, http.StatusOK)
		decodeBody(t, resp, dst)
	}

	var vodCats []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+q+"&action=get_vod_categories", nil), &vodCats)
	if len(vodCats) != 1 || vodCats[0]["category_name"] != "Action Movies" {
		t.Fatalf("unexpected vod categories: %+v", vodCats)
	}

	var vodStreams []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+q+"&action=get_vod_streams", nil), &vodStreams)
	if len(vodStreams) != 1 || vodStreams[0]["name"] != "Big Movie" || vodStreams[0]["container_extension"] != "mp4" {
		t.Fatalf("unexpected vod streams: %+v", vodStreams)
	}
	if fmt.Sprint(vodStreams[0]["stream_id"]) != fmt.Sprint(vodID) {
		t.Fatalf("unexpected vod stream id: %+v", vodStreams[0])
	}

	var vodInfo struct {
		Info struct {
			Name  string `json:"name"`
			Plot  string `json:"plot"`
			Genre string `json:"genre"`
		} `json:"info"`
		MovieData struct {
			StreamID           int64  `json:"stream_id"`
			ContainerExtension string `json:"container_extension"`
		} `json:"movie_data"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_vod_info&vod_id=%d", srv.URL, q, vodID), nil), &vodInfo)
	if vodInfo.Info.Name != "Big Movie" || vodInfo.MovieData.StreamID != vodID || vodInfo.MovieData.ContainerExtension != "mp4" {
		t.Fatalf("unexpected vod info: %+v", vodInfo)
	}

	var seriesCats []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+q+"&action=get_series_categories", nil), &seriesCats)
	if len(seriesCats) != 1 || seriesCats[0]["category_name"] != "Drama" {
		t.Fatalf("unexpected series categories: %+v", seriesCats)
	}

	var seriesList []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+q+"&action=get_series", nil), &seriesList)
	if len(seriesList) != 1 || seriesList[0]["name"] != "Night Show" {
		t.Fatalf("unexpected series list: %+v", seriesList)
	}

	var seriesInfo struct {
		Seasons []struct {
			SeasonNumber int `json:"season_number"`
			EpisodeCount int `json:"episode_count"`
		} `json:"seasons"`
		Episodes map[string][]struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"episodes"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_series_info&series_id=%d", srv.URL, q, seriesID), nil), &seriesInfo)
	if len(seriesInfo.Seasons) != 1 || seriesInfo.Seasons[0].SeasonNumber != 1 || seriesInfo.Seasons[0].EpisodeCount != 1 {
		t.Fatalf("unexpected series seasons: %+v", seriesInfo.Seasons)
	}
	eps := seriesInfo.Episodes["1"]
	if len(eps) != 1 || eps[0].Title != "Pilot" || eps[0].ID != fmt.Sprint(episodeID) {
		t.Fatalf("unexpected series episodes: %+v", seriesInfo.Episodes)
	}

	var shortEPG struct {
		EPGListings []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			ChannelID   string `json:"channel_id"`
		} `json:"epg_listings"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_short_epg&stream_id=%d&limit=4", srv.URL, q, liveStreamID), nil), &shortEPG)
	if len(shortEPG.EPGListings) != 1 {
		t.Fatalf("expected 1 short EPG listing, got %+v", shortEPG.EPGListings)
	}
	titleBytes, _ := base64.StdEncoding.DecodeString(shortEPG.EPGListings[0].Title)
	if string(titleBytes) != "Evening News" || shortEPG.EPGListings[0].ChannelID != "news.hd" {
		t.Fatalf("unexpected EPG listing: %+v (decoded title %q)", shortEPG.EPGListings[0], titleBytes)
	}

	var simpleTable struct {
		EPGListings []map[string]any `json:"epg_listings"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_simple_data_table&stream_id=%d", srv.URL, q, liveStreamID), nil), &simpleTable)
	if len(simpleTable.EPGListings) != 1 {
		t.Fatalf("expected 1 simple data table listing, got %+v", simpleTable.EPGListings)
	}

	// --- panel_api.php ----------------------------------------------------
	var panel struct {
		UserInfo struct {
			Auth     int    `json:"auth"`
			Username string `json:"username"`
		} `json:"user_info"`
		Categories map[string][]map[string]any `json:"categories"`
		Available  map[string]map[string]any   `json:"available_channels"`
	}
	decodeOK(get(t, client, srv.URL+"/panel_api.php?"+q, nil), &panel)
	if panel.UserInfo.Auth != 1 || panel.UserInfo.Username != "viewer1" {
		t.Fatalf("unexpected panel user_info: %+v", panel.UserInfo)
	}
	if _, ok := panel.Categories["live"]; !ok {
		t.Fatalf("panel categories missing live group: %+v", panel.Categories)
	}
	if len(panel.Available) < 3 {
		t.Fatalf("expected live + movie + series channels in panel, got %+v", panel.Available)
	}
	seenTypes := map[string]bool{}
	for _, ch := range panel.Available {
		st, _ := ch["stream_type"].(string)
		seenTypes[st] = true
		if st == "live" && fmt.Sprint(ch["stream_id"]) != fmt.Sprint(liveStreamID) {
			t.Fatalf("unexpected live stream_id in panel: %+v", ch)
		}
		if st == "series" && fmt.Sprint(ch["stream_id"]) != fmt.Sprint(episodeID) {
			t.Fatalf("unexpected series stream_id in panel: %+v", ch)
		}
	}
	if !seenTypes["live"] || !seenTypes["movie"] || !seenTypes["series"] {
		t.Fatalf("panel available_channels missing stream types: %+v", panel.Available)
	}

	// panel_api.php with bad credentials keeps legacy auth=0 shape.
	var panelBad struct {
		UserInfo struct {
			Auth int `json:"auth"`
		} `json:"user_info"`
	}
	decodeOK(get(t, client, srv.URL+"/panel_api.php?username=viewer1&password=bad", nil), &panelBad)
	if panelBad.UserInfo.Auth != 0 {
		t.Fatalf("expected panel auth=0 for bad credentials, got %+v", panelBad.UserInfo)
	}

	// --- xmltv.php --------------------------------------------------------
	resp = get(t, client, srv.URL+"/xmltv.php?"+q, nil)
	assertStatus(t, resp, http.StatusOK)
	xmlOut, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{`<channel id="news.hd">`, `<display-name>News HD</display-name>`, `<title lang="en">Evening News</title>`, `channel="news.hd"`} {
		if !strings.Contains(string(xmlOut), want) {
			t.Errorf("xmltv output missing %q:\n%s", want, xmlOut)
		}
	}
	// The subscriber's package only exposes news.hd; other.ch must not leak.
	if strings.Contains(string(xmlOut), "other.ch") {
		t.Errorf("xmltv leaked a channel outside the subscriber package:\n%s", xmlOut)
	}
	resp = get(t, client, srv.URL+"/xmltv.php?username=viewer1&password=wrong", nil)
	assertStatus(t, resp, http.StatusUnauthorized)
	resp.Body.Close()

	// --- playback routes redirect to source ------------------------------
	noRedirect := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	movieResp, err := noRedirect.Get(fmt.Sprintf("%s/movie/viewer1/viewer-pass-1/%d.mp4", srv.URL, vodID))
	if err != nil {
		t.Fatal(err)
	}
	if movieResp.StatusCode != http.StatusFound || movieResp.Header.Get("Location") != "http://example.com/movie.mp4" {
		t.Fatalf("unexpected movie redirect: %d %q", movieResp.StatusCode, movieResp.Header.Get("Location"))
	}
	movieResp.Body.Close()

	seriesResp, err := noRedirect.Get(fmt.Sprintf("%s/series/viewer1/viewer-pass-1/%d.mp4", srv.URL, episodeID))
	if err != nil {
		t.Fatal(err)
	}
	if seriesResp.StatusCode != http.StatusFound || seriesResp.Header.Get("Location") != "http://example.com/ep1.mp4" {
		t.Fatalf("unexpected series redirect: %d %q", seriesResp.StatusCode, seriesResp.Header.Get("Location"))
	}
	seriesResp.Body.Close()

	// Wrong password rejected.
	resp = get(t, client, fmt.Sprintf("%s/movie/viewer1/wrong/%d.mp4", srv.URL, vodID), nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// --- get.php includes VOD + series entries ----------------------------
	resp = get(t, client, srv.URL+"/get.php?"+q+"&type=m3u_plus&output=ts", nil)
	assertStatus(t, resp, http.StatusOK)
	playlistBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	playlist := string(playlistBytes)
	for _, want := range []string{
		fmt.Sprintf("http://example.test:8080/movie/viewer1/viewer-pass-1/%d.mp4", vodID),
		fmt.Sprintf("http://example.test:8080/series/viewer1/viewer-pass-1/%d.mp4", episodeID),
	} {
		if !strings.Contains(playlist, want) {
			t.Errorf("playlist missing %q:\n%s", want, playlist)
		}
	}

	// --- package restriction for live-only subscriber ---------------------
	lq := "username=liveonly&password=live-pass-1"
	var liveOnlyVOD []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+lq+"&action=get_vod_streams", nil), &liveOnlyVOD)
	if len(liveOnlyVOD) != 0 {
		t.Fatalf("live-only subscriber must not see VOD streams: %+v", liveOnlyVOD)
	}
	var liveOnlySeries []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+lq+"&action=get_series", nil), &liveOnlySeries)
	if len(liveOnlySeries) != 0 {
		t.Fatalf("live-only subscriber must not see series: %+v", liveOnlySeries)
	}
	var liveOnlyVODInfo struct {
		MovieData map[string]any `json:"movie_data"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_vod_info&vod_id=%d", srv.URL, lq, vodID), nil), &liveOnlyVODInfo)
	if len(liveOnlyVODInfo.MovieData) != 0 {
		t.Fatalf("live-only subscriber must not see VOD info: %+v", liveOnlyVODInfo.MovieData)
	}
	var liveOnlySeriesInfo struct {
		Seasons []map[string]any `json:"seasons"`
		Info    map[string]any   `json:"info"`
	}
	decodeOK(get(t, client, fmt.Sprintf("%s/player_api.php?%s&action=get_series_info&series_id=%d", srv.URL, lq, seriesID), nil), &liveOnlySeriesInfo)
	if len(liveOnlySeriesInfo.Seasons) != 0 || len(liveOnlySeriesInfo.Info) != 0 {
		t.Fatalf("live-only subscriber must not see series info: %+v", liveOnlySeriesInfo)
	}
	resp = get(t, client, fmt.Sprintf("%s/movie/liveonly/live-pass-1/%d.mp4", srv.URL, vodID), nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = get(t, client, fmt.Sprintf("%s/series/liveonly/live-pass-1/%d.mp4", srv.URL, episodeID), nil)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// Live-only subscriber still sees its live stream.
	var liveOnlyLive []map[string]any
	decodeOK(get(t, client, srv.URL+"/player_api.php?"+lq+"&action=get_live_streams", nil), &liveOnlyLive)
	if len(liveOnlyLive) != 1 {
		t.Fatalf("live-only subscriber should still see its live stream: %+v", liveOnlyLive)
	}

	// --- roles ------------------------------------------------------------
	resp = get(t, client, srv.URL+"/api/v1/roles", authHeaders)
	assertStatus(t, resp, http.StatusOK)
	var rolesOut struct {
		Data []struct {
			Name        string   `json:"name"`
			Permissions []string `json:"permissions"`
		} `json:"data"`
	}
	decodeBody(t, resp, &rolesOut)
	foundResellerRole := false
	for _, role := range rolesOut.Data {
		if role.Name == "Reseller" {
			foundResellerRole = true
		}
	}
	if !foundResellerRole {
		t.Fatalf("Reseller role not seeded: %+v", rolesOut.Data)
	}
	badRole := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/roles", map[string]any{"name": "Bad", "permissions": []string{"nope.write"}}, nil, authHeaders)
	assertStatus(t, badRole, http.StatusUnprocessableEntity)
	badRole.Body.Close()

	customRole := createResource(t, client, srv.URL+"/api/v1/roles", authHeaders, map[string]any{
		"name":        "Support",
		"permissions": []string{"dashboard.read", "tickets.read", "tickets.write"},
	})
	customRoleID := idOf(t, customRole)
	updRole := sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/roles/%d", srv.URL, customRoleID), map[string]any{
		"permissions": []string{"dashboard.read", "tickets.read"},
	}, nil, authHeaders)
	assertStatus(t, updRole, http.StatusOK)
	updRole.Body.Close()
	delRole := doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/roles/%d", srv.URL, customRoleID), nil, authHeaders)
	assertStatus(t, delRole, http.StatusOK)
	delRole.Body.Close()

	// --- resellers --------------------------------------------------------
	reseller := createResource(t, client, srv.URL+"/api/v1/resellers", authHeaders, map[string]any{
		"username":    "reseller1",
		"password":    "reseller-pass-1",
		"credits":     100,
		"package_ids": []int64{fullPkgID},
	})
	resellerID := idOf(t, reseller)

	resellerToken, _ := login("reseller1", "reseller-pass-1")
	resellerHeaders := map[string]string{"Authorization": "Bearer " + resellerToken}

	// Reseller sees no subscribers initially.
	resp = get(t, client, srv.URL+"/api/v1/subscribers", resellerHeaders)
	assertStatus(t, resp, http.StatusOK)
	var resellerSubs struct {
		Data []map[string]any `json:"data"`
	}
	decodeBody(t, resp, &resellerSubs)
	if len(resellerSubs.Data) != 0 {
		t.Fatalf("new reseller should see no subscribers, got %+v", resellerSubs.Data)
	}

	// Reseller cannot use a package that was not assigned.
	forbiddenCreate := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":   "nope1",
		"password":   "nope-pass-1",
		"package_id": livePkgID,
	}, nil, resellerHeaders)
	assertStatus(t, forbiddenCreate, http.StatusForbidden)
	forbiddenCreate.Body.Close()

	// Reseller creates an owned subscriber with an allowed package.
	ownedCreate := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/subscribers", map[string]any{
		"username":   "res-sub1",
		"password":   "res-sub-pass",
		"package_id": fullPkgID,
	}, nil, resellerHeaders)
	assertStatus(t, ownedCreate, http.StatusCreated)
	var ownedOut struct {
		Data struct {
			Subscriber struct {
				ID         int64  `json:"id"`
				ResellerID *int64 `json:"reseller_id"`
			} `json:"subscriber"`
		} `json:"data"`
	}
	decodeBody(t, ownedCreate, &ownedOut)
	ownedSubID := ownedOut.Data.Subscriber.ID
	if ownedSubID == 0 || ownedOut.Data.Subscriber.ResellerID == nil || *ownedOut.Data.Subscriber.ResellerID != resellerID {
		t.Fatalf("reseller subscriber not scoped to reseller: %+v", ownedOut.Data)
	}

	// Admin creates a subscriber not owned by the reseller.
	adminSubID := createSubscriber("admin-sub1", "admin-sub-pass", fullPkgID)

	// Reseller list contains only its own subscriber.
	resp = get(t, client, srv.URL+"/api/v1/subscribers", resellerHeaders)
	assertStatus(t, resp, http.StatusOK)
	decodeBody(t, resp, &resellerSubs)
	if len(resellerSubs.Data) != 1 || fmt.Sprint(resellerSubs.Data[0]["id"]) != fmt.Sprint(ownedSubID) {
		t.Fatalf("reseller should only see its own subscriber, got %+v", resellerSubs.Data)
	}

	// Reseller cannot modify or delete the admin subscriber.
	resp = sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/subscribers/%d", srv.URL, adminSubID), map[string]any{"active": false}, nil, resellerHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/subscribers/%d", srv.URL, adminSubID), nil, resellerHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// Admin adjusts reseller credits (+50, then a too-large deduction).
	creditResp := sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/resellers/%d/credits", srv.URL, resellerID), map[string]any{"amount": 50, "reason": "top up"}, nil, authHeaders)
	assertStatus(t, creditResp, http.StatusOK)
	var creditOut struct {
		Data struct {
			Credits float64 `json:"credits"`
		} `json:"data"`
	}
	decodeBody(t, creditResp, &creditOut)
	if creditOut.Data.Credits != 150 {
		t.Fatalf("expected credits 150, got %v", creditOut.Data.Credits)
	}
	overdraw := sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/resellers/%d/credits", srv.URL, resellerID), map[string]any{"amount": -1000, "reason": "too much"}, nil, authHeaders)
	assertStatus(t, overdraw, http.StatusUnprocessableEntity)
	overdraw.Body.Close()

	// Admin updates reseller package assignment.
	pkgUpdate := sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/resellers/%d/packages", srv.URL, resellerID), map[string]any{
		"package_ids": []int64{fullPkgID, livePkgID},
	}, nil, authHeaders)
	assertStatus(t, pkgUpdate, http.StatusOK)
	pkgUpdate.Body.Close()

	// --- tickets ----------------------------------------------------------
	resellerTicketResp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/tickets", map[string]any{
		"subscriber_id": ownedSubID,
		"subject":       "Stream drops",
		"priority":      "high",
		"body":          "Please check my stream",
	}, nil, resellerHeaders)
	assertStatus(t, resellerTicketResp, http.StatusCreated)
	var ticketOut struct {
		Data struct {
			ID       int64  `json:"id"`
			Status   string `json:"status"`
			Messages []struct {
				Body string `json:"body"`
			} `json:"messages"`
		} `json:"data"`
	}
	decodeBody(t, resellerTicketResp, &ticketOut)
	resellerTicketID := ticketOut.Data.ID
	if resellerTicketID == 0 || len(ticketOut.Data.Messages) != 1 {
		t.Fatalf("unexpected ticket create response: %+v", ticketOut.Data)
	}

	// Admin ticket on admin-owned subscriber.
	adminTicketResp := sendJSON(t, client, http.MethodPost, srv.URL+"/api/v1/tickets", map[string]any{
		"subscriber_id": adminSubID,
		"subject":       "Admin ticket",
		"body":          "Admin body",
	}, nil, authHeaders)
	assertStatus(t, adminTicketResp, http.StatusCreated)
	var adminTicketOut struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, adminTicketResp, &adminTicketOut)
	adminTicketID := adminTicketOut.Data.ID

	// Reseller sees only its own ticket and cannot read the admin ticket.
	resp = get(t, client, srv.URL+"/api/v1/tickets", resellerHeaders)
	assertStatus(t, resp, http.StatusOK)
	var ticketList struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	decodeBody(t, resp, &ticketList)
	if len(ticketList.Data) != 1 || ticketList.Data[0].ID != resellerTicketID {
		t.Fatalf("reseller should only see own tickets, got %+v", ticketList.Data)
	}
	resp = get(t, client, fmt.Sprintf("%s/api/v1/tickets/%d", srv.URL, adminTicketID), resellerHeaders)
	assertStatus(t, resp, http.StatusForbidden)
	resp.Body.Close()

	// Admin replies to the reseller ticket, then reseller reads it back.
	replyResp := sendJSON(t, client, http.MethodPost, fmt.Sprintf("%s/api/v1/tickets/%d/messages", srv.URL, resellerTicketID), map[string]any{"body": "Looking into it"}, nil, authHeaders)
	assertStatus(t, replyResp, http.StatusCreated)
	replyResp.Body.Close()

	resp = get(t, client, fmt.Sprintf("%s/api/v1/tickets/%d", srv.URL, resellerTicketID), resellerHeaders)
	assertStatus(t, resp, http.StatusOK)
	decodeBody(t, resp, &ticketOut)
	if len(ticketOut.Data.Messages) != 2 || ticketOut.Data.Messages[1].Body != "Looking into it" {
		t.Fatalf("unexpected ticket messages after admin reply: %+v", ticketOut.Data)
	}

	// Admin closes the ticket.
	closeResp := sendJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/tickets/%d", srv.URL, resellerTicketID), map[string]any{"status": "closed"}, nil, authHeaders)
	assertStatus(t, closeResp, http.StatusOK)
	closeResp.Body.Close()

	// --- cleanup: delete reseller and admin subscriber --------------------
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/resellers/%d", srv.URL, resellerID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
	resp = doReq(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/subscribers/%d", srv.URL, liveOnlySubID), nil, authHeaders)
	assertStatus(t, resp, http.StatusOK)
	resp.Body.Close()
}

package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xtream-rebuild/internal/domain"
)

func formatDuration(secs int) string {
	if secs < 0 {
		secs = 0
	}
	h := secs / 3600
	m := (secs % 3600) / 60
	sec := secs % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, sec)
}

func (s *Server) buildUserInfo(ctx context.Context, sub *subscriberAuth, password string) (map[string]any, map[string]any) {
	activeCons := s.activeConnections(ctx, sub.ID)
	var expDate any
	if sub.ExpiresAt != nil {
		expDate = strconv.FormatInt(sub.ExpiresAt.Unix(), 10)
	}
	status := "Active"
	if sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now().UTC()) {
		status = "Expired"
	}
	isTrial := "0"
	if sub.PackageID != nil {
		var isTrialBool bool
		_ = s.db.QueryRowContext(ctx, `SELECT is_trial FROM packages WHERE id = ?`, *sub.PackageID).Scan(&isTrialBool)
		if isTrialBool {
			isTrial = "1"
		}
	}
	mainHost := s.cfg.PublicHost
	if err := s.db.QueryRowContext(ctx, `SELECT host FROM servers WHERE is_main = 1 ORDER BY id LIMIT 1`).Scan(&mainHost); err != nil || mainHost == "" {
		if mainHost == "" {
			mainHost = "localhost"
		}
	}
	userInfo := map[string]any{
		"username":               sub.Username,
		"password":               password,
		"message":                "Welcome",
		"auth":                   1,
		"status":                 status,
		"exp_date":               expDate,
		"is_trial":               isTrial,
		"active_cons":            strconv.Itoa(activeCons),
		"created_at":             strconv.FormatInt(sub.CreatedAt.Unix(), 10),
		"max_connections":        strconv.Itoa(sub.MaxConnections),
		"allowed_output_formats": []string{"m3u8", "ts"},
	}
	serverInfo := map[string]any{
		"url":             mainHost,
		"port":            s.cfg.PublicHTTPPort,
		"https_port":      "8443",
		"server_protocol": "http",
		"rtmp_port":       "8880",
		"timezone":        "UTC",
		"timestamp_now":   time.Now().Unix(),
		"time_now":        time.Now().UTC().Format("2006-01-02 15:04:05"),
	}
	return userInfo, serverInfo
}

func (s *Server) playerVODCategories(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	cats, err := s.vodCategories(r.Context(), sub)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) playerVODStreams(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	streams, err := s.vodStreams(r.Context(), sub, r.URL.Query().Get("category_id"))
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, streams)
}

func (s *Server) playerVODInfo(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	empty := map[string]any{"info": map[string]any{}, "movie_data": map[string]any{}}
	vodID, err := strconv.ParseInt(r.URL.Query().Get("vod_id"), 10, 64)
	if err != nil || vodID <= 0 {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	allowed, err := s.subscriberCanAccessVOD(r.Context(), sub, vodID)
	if err != nil || !allowed {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	var (
		name, logo, container, plot, cast, director, genre, releaseDate string
		tmdb, trailer, backdrop                                         string
		rating, rating5                                                 float64
		categoryID                                                      int64
		durationSecs                                                    int
		isAdult                                                         bool
		added                                                           time.Time
	)
	err = s.db.QueryRowContext(r.Context(), `
SELECT st.name, COALESCE(st.logo_url, ''), COALESCE(vd.container_extension, 'mp4'),
       COALESCE(vd.rating, 0), COALESCE(vd.rating_5based, 0), COALESCE(vd.plot, ''),
       COALESCE(vd.cast_list, ''), COALESCE(vd.director, ''), COALESCE(vd.genre, ''),
       COALESCE(vd.release_date, ''), COALESCE(vd.duration_secs, 0), COALESCE(vd.tmdb_id, ''),
       COALESCE(vd.youtube_trailer, ''), COALESCE(vd.backdrop_url, ''), COALESCE(vd.is_adult, 0),
       COALESCE(st.category_id, 0), COALESCE(vd.added_at, st.created_at)
FROM streams st LEFT JOIN vod_details vd ON vd.stream_id = st.id
WHERE st.id = ? AND st.type = 'vod'`, vodID).Scan(
		&name, &logo, &container, &rating, &rating5, &plot, &cast, &director, &genre,
		&releaseDate, &durationSecs, &tmdb, &trailer, &backdrop, &isAdult, &categoryID, &added)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	if err != nil {
		log.Printf("vod info query error: %v", err)
		writeJSON(w, http.StatusOK, empty)
		return
	}
	backdropList := []string{}
	if backdrop != "" {
		backdropList = append(backdropList, backdrop)
	}
	info := map[string]any{
		"kinopoisk_url":          "",
		"tmdb_id":                tmdb,
		"name":                   name,
		"o_name":                 name,
		"cover_big":              logo,
		"movie_image":            logo,
		"releasedate":            releaseDate,
		"episode_run_time":       "",
		"youtube_trailer":        trailer,
		"director":               director,
		"actors":                 cast,
		"cast":                   cast,
		"description":            plot,
		"plot":                   plot,
		"age":                    "",
		"mpaa_rating":            "",
		"rating_count_kinopoisk": 0,
		"country":                "",
		"genre":                  genre,
		"backdrop_path":          backdropList,
		"duration_secs":          durationSecs,
		"duration":               formatDuration(durationSecs),
		"bitrate":                0,
		"rating":                 ratingString(rating),
		"rating_5based":          round2(rating5),
		"subtitles":              []any{},
		"video":                  map[string]any{},
		"audio":                  map[string]any{},
		"is_adult":               isAdult,
	}
	movieData := map[string]any{
		"stream_id":           vodID,
		"name":                name,
		"added":               strconv.FormatInt(added.Unix(), 10),
		"category_id":         strconv.FormatInt(categoryID, 10),
		"container_extension": container,
		"custom_sid":          "",
		"direct_source":       "",
	}
	writeJSON(w, http.StatusOK, map[string]any{"info": info, "movie_data": movieData})
}

func (s *Server) playerSeriesCategories(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	cats, err := s.seriesCategories(r.Context(), sub)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) playerSeriesList(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	list, err := s.seriesList(r.Context(), sub, r.URL.Query().Get("category_id"))
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) playerSeriesInfo(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	empty := map[string]any{"seasons": []any{}, "info": map[string]any{}, "episodes": map[string]any{}}
	seriesID, err := strconv.ParseInt(r.URL.Query().Get("series_id"), 10, 64)
	if err != nil || seriesID <= 0 {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	allowed, err := s.subscriberCanAccessSeries(r.Context(), sub, seriesID)
	if err != nil || !allowed {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	var (
		name, cover, backdrop, plot, cast, director, genre, releaseDate string
		trailer, episodeRunTime                                         string
		rating, rating5                                                 float64
		categoryID                                                      int64
	)
	err = s.db.QueryRowContext(r.Context(), `
SELECT name, cover_url, backdrop_url, COALESCE(plot, ''), COALESCE(cast_list, ''),
       director, genre, release_date, rating, rating_5based, youtube_trailer,
       episode_run_time, COALESCE(category_id, 0)
FROM series WHERE id = ? AND enabled = 1`, seriesID).Scan(
		&name, &cover, &backdrop, &plot, &cast, &director, &genre, &releaseDate,
		&rating, &rating5, &trailer, &episodeRunTime, &categoryID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("series info query error: %v", err)
		}
		writeJSON(w, http.StatusOK, empty)
		return
	}

	episodesBySeason := make(map[int][]map[string]any)
	epCountBySeason := make(map[int]int)
	type seasonInfo struct {
		ID                                       int64
		SeasonNumber                             int
		Name, Overview, AirDate, Cover, CoverBig string
	}
	seasonRows, err := s.db.QueryContext(r.Context(), `
SELECT id, season_number, name, COALESCE(overview, ''), air_date, cover_url, cover_big_url
FROM seasons WHERE series_id = ? ORDER BY season_number, id`, seriesID)
	if err != nil {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	seasons := make([]seasonInfo, 0)
	for seasonRows.Next() {
		var si seasonInfo
		if err := seasonRows.Scan(&si.ID, &si.SeasonNumber, &si.Name, &si.Overview, &si.AirDate, &si.Cover, &si.CoverBig); err != nil {
			continue
		}
		seasons = append(seasons, si)
	}
	seasonRows.Close()

	epRows, err := s.db.QueryContext(r.Context(), `
SELECT id, season_number, episode_num, title, container_extension, COALESCE(plot, ''),
       duration_secs, rating, logo_url, added_at
FROM episodes WHERE series_id = ? AND enabled = 1
ORDER BY season_number, episode_num, id`, seriesID)
	if err != nil {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	defer epRows.Close()
	for epRows.Next() {
		var (
			id, season int64
			epNum, dur int
			ratingVal  float64
			title, ext string
			plotText   string
			logo       string
			added      time.Time
		)
		if err := epRows.Scan(&id, &season, &epNum, &title, &ext, &plotText, &dur, &ratingVal, &logo, &added); err != nil {
			continue
		}
		epCountBySeason[int(season)]++
		episodesBySeason[int(season)] = append(episodesBySeason[int(season)], map[string]any{
			"id":                  strconv.FormatInt(id, 10),
			"episode_num":         epNum,
			"title":               title,
			"container_extension": ext,
			"info": map[string]any{
				"tmdb_id":       "",
				"releasedate":   releaseDate,
				"plot":          plotText,
				"duration_secs": dur,
				"duration":      formatDuration(dur),
				"movie_image":   logo,
				"video":         map[string]any{},
				"audio":         map[string]any{},
				"bitrate":       0,
				"rating":        ratingVal,
				"season":        season,
			},
			"custom_sid":    "",
			"added":         strconv.FormatInt(added.Unix(), 10),
			"season":        season,
			"direct_source": "",
		})
	}

	seasonsOut := make([]map[string]any, 0, len(seasons))
	for _, si := range seasons {
		seasonsOut = append(seasonsOut, map[string]any{
			"air_date":      si.AirDate,
			"episode_count": epCountBySeason[si.SeasonNumber],
			"id":            si.ID,
			"name":          si.Name,
			"overview":      si.Overview,
			"season_number": si.SeasonNumber,
			"cover":         si.Cover,
			"cover_big":     si.CoverBig,
		})
		if _, ok := episodesBySeason[si.SeasonNumber]; !ok {
			episodesBySeason[si.SeasonNumber] = []map[string]any{}
		}
	}
	episodesOut := make(map[string]any, len(episodesBySeason))
	for season, eps := range episodesBySeason {
		episodesOut[strconv.Itoa(season)] = eps
	}
	backdropList := []string{}
	if backdrop != "" {
		backdropList = append(backdropList, backdrop)
	}
	info := map[string]any{
		"name":             name,
		"cover":            cover,
		"plot":             plot,
		"cast":             cast,
		"director":         director,
		"genre":            genre,
		"releaseDate":      releaseDate,
		"release_date":     releaseDate,
		"rating":           ratingString(rating),
		"rating_5based":    round2(rating5),
		"backdrop_path":    backdropList,
		"youtube_trailer":  trailer,
		"episode_run_time": episodeRunTime,
		"category_id":      strconv.FormatInt(categoryID, 10),
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"seasons":  seasonsOut,
		"info":     info,
		"episodes": episodesOut,
	})
}

func (s *Server) writeEPGListings(w http.ResponseWriter, r *http.Request, sub *subscriberAuth, all bool) {
	empty := map[string]any{"epg_listings": []any{}}
	streamID, err := strconv.ParseInt(r.URL.Query().Get("stream_id"), 10, 64)
	if err != nil || streamID <= 0 {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	allowed, _, err := s.subscriberCanAccessStream(r.Context(), sub, streamID)
	if err != nil || !allowed {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	var epgChannelID sql.NullString
	if err := s.db.QueryRowContext(r.Context(), `SELECT epg_channel_id FROM streams WHERE id = ?`, streamID).Scan(&epgChannelID); err != nil || !epgChannelID.Valid || epgChannelID.String == "" {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	limit := 4
	if all {
		limit = 1000
	} else if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	listings, err := s.epgListings(r.Context(), epgChannelID.String, limit, !all)
	if err != nil {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"epg_listings": listings})
}

func (s *Server) handlePanelAPI(w http.ResponseWriter, r *http.Request) {
	if !s.screenLegacyRequest(w, r) {
		return
	}
	creds := legacyCredentials(r)
	sub, err := s.subscriberFromRequest(r, creds)
	if err != nil {
		s.authFailures.Add(1)
		status := "Invalid"
		if errors.Is(err, errSubscriberExpired) {
			status = "Expired"
		} else if errors.Is(err, errSubscriberDisabled) {
			status = "Disabled"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user_info": map[string]any{"auth": 0, "status": status},
		})
		return
	}
	action := r.URL.Query().Get("action")
	if action == "" && r.Method == http.MethodPost {
		_ = r.ParseForm()
		action = r.FormValue("action")
	}
	if action == "get_epg" || action == "get_short_epg" {
		s.writeEPGListings(w, r, sub, false)
		return
	}
	ctx := r.Context()
	userInfo, serverInfo := s.buildUserInfo(ctx, sub, creds.Password)
	liveCats, err := s.liveCategories(ctx, sub)
	if err != nil {
		liveCats = []map[string]any{}
	}
	vodCats, err := s.vodCategories(ctx, sub)
	if err != nil {
		vodCats = []map[string]any{}
	}
	seriesCats, err := s.seriesCategories(ctx, sub)
	if err != nil {
		seriesCats = []map[string]any{}
	}
	liveList, err := s.liveStreams(ctx, sub, "")
	if err != nil {
		liveList = []map[string]any{}
	}
	vodList, err := s.vodStreams(ctx, sub, "")
	if err != nil {
		vodList = []map[string]any{}
	}
	seriesList, err := s.seriesList(ctx, sub, "")
	if err != nil {
		seriesList = []map[string]any{}
	}

	// Legacy panel_api.php returns categories grouped by type and a flat
	// available_channels map keyed by stream id.
	categories := map[string]any{
		"live":   liveCats,
		"vod":    vodCats,
		"series": seriesCats,
	}
	channels := make(map[string]any)
	num := 0
	catNames := make(map[string]string)
	for _, c := range append(append(append([]map[string]any{}, liveCats...), vodCats...), seriesCats...) {
		id, _ := c["category_id"].(string)
		name, _ := c["category_name"].(string)
		if id != "" {
			catNames[id] = name
		}
	}
	for _, st := range liveList {
		num++
		id := st["stream_id"]
		catID, _ := st["category_id"].(string)
		channels[fmt.Sprint(id)] = map[string]any{
			"num":                 num,
			"name":                st["name"],
			"stream_type":         "live",
			"type_name":           "Live Stream",
			"stream_id":           id,
			"stream_icon":         st["stream_icon"],
			"epg_channel_id":      st["epg_channel_id"],
			"added":               st["added"],
			"category_name":       catNames[catID],
			"category_id":         catID,
			"series_no":           nil,
			"live":                1,
			"container_extension": "ts",
			"custom_sid":          st["custom_sid"],
			"tv_archive":          st["tv_archive"],
			"direct_source":       st["direct_source"],
			"tv_archive_duration": st["tv_archive_duration"],
		}
	}
	for _, st := range vodList {
		num++
		id := st["stream_id"]
		catID, _ := st["category_id"].(string)
		channels[fmt.Sprint(id)] = map[string]any{
			"num":                 num,
			"name":                st["name"],
			"stream_type":         "movie",
			"type_name":           "Movie",
			"stream_id":           id,
			"stream_icon":         st["stream_icon"],
			"epg_channel_id":      "",
			"added":               st["added"],
			"category_name":       catNames[catID],
			"category_id":         catID,
			"series_no":           nil,
			"live":                0,
			"container_extension": st["container_extension"],
			"custom_sid":          st["custom_sid"],
			"tv_archive":          0,
			"direct_source":       st["direct_source"],
			"tv_archive_duration": 0,
		}
	}
	for _, se := range seriesList {
		seriesID := se["series_id"]
		eps := make([]domain.Episode, 0)
		if sid, ok := seriesID.(int64); ok {
			eps, _ = s.listEpisodes(ctx, `series_id = ? AND enabled = 1`, sid)
		}
		for _, ep := range eps {
			num++
			key := strconv.FormatInt(ep.ID, 10)
			if _, exists := channels[key]; exists {
				// Episodes have their own id sequence; keep both entries in the
				// map when an episode id collides with a stream id.
				key = "series_" + key
			}
			channels[key] = map[string]any{
				"num":                 num,
				"name":                fmt.Sprint(se["name"]) + " - " + ep.Title,
				"stream_type":         "series",
				"type_name":           "Series",
				"stream_id":           ep.ID,
				"stream_icon":         ep.LogoURL,
				"epg_channel_id":      "",
				"added":               strconv.FormatInt(ep.AddedAt.Unix(), 10),
				"category_name":       fmt.Sprint(se["name"]),
				"category_id":         se["category_id"],
				"series_no":           ep.SeasonNumber,
				"live":                0,
				"container_extension": ep.ContainerExtension,
				"custom_sid":          "",
				"tv_archive":          0,
				"direct_source":       "",
				"tv_archive_duration": 0,
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_info":          userInfo,
		"server_info":        serverInfo,
		"categories":         categories,
		"available_channels": channels,
	})
}

// ---------------------------------------------------------------------------
// VOD / Series playback routes
// ---------------------------------------------------------------------------

func (s *Server) handleMoviePlay(w http.ResponseWriter, r *http.Request) {
	if !s.screenLegacyRequest(w, r) {
		return
	}
	sub, err := s.subscriberFromStreamCreds(r.Context(), r.PathValue("username"), r.PathValue("password"))
	if err != nil {
		s.authFailures.Add(1)
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	vodID, _, ok := parseStreamFile(r.PathValue("file"))
	if !ok {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	allowed, err := s.subscriberCanAccessVOD(r.Context(), sub, vodID)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if !allowed {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	var sourceURL string
	if err := s.db.QueryRowContext(r.Context(), `SELECT source_url FROM streams WHERE id = ? AND type = 'vod' AND enabled = 1`, vodID).Scan(&sourceURL); err != nil || strings.TrimSpace(sourceURL) == "" {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if s.serveLocalSource(w, r, sourceURL) {
		return
	}
	http.Redirect(w, r, sourceURL, http.StatusFound)
}

func (s *Server) handleSeriesPlay(w http.ResponseWriter, r *http.Request) {
	if !s.screenLegacyRequest(w, r) {
		return
	}
	sub, err := s.subscriberFromStreamCreds(r.Context(), r.PathValue("username"), r.PathValue("password"))
	if err != nil {
		s.authFailures.Add(1)
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	episodeID, _, ok := parseStreamFile(r.PathValue("file"))
	if !ok {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	var seriesID int64
	var sourceURL string
	err = s.db.QueryRowContext(r.Context(), `
SELECT e.series_id, e.source_url
FROM episodes e JOIN series se ON se.id = e.series_id
WHERE e.id = ? AND e.enabled = 1 AND se.enabled = 1`, episodeID).Scan(&seriesID, &sourceURL)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	allowed, err := s.subscriberCanAccessSeries(r.Context(), sub, seriesID)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if !allowed {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if strings.TrimSpace(sourceURL) == "" {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if s.serveLocalSource(w, r, sourceURL) {
		return
	}
	http.Redirect(w, r, sourceURL, http.StatusFound)
}

// ---------------------------------------------------------------------------
// xmltv.php
// ---------------------------------------------------------------------------

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func xmltvTime(t time.Time) string {
	return t.UTC().Format("20060102150405") + " +0000"
}

func (s *Server) handleXMLTV(w http.ResponseWriter, r *http.Request) {
	if !s.screenLegacyRequest(w, r) {
		return
	}
	creds := legacyCredentials(r)
	sub, err := s.subscriberFromRequest(r, creds)
	if err != nil {
		s.authFailures.Add(1)
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}
	restricted, packageID, err := s.subscriberStreamScope(r.Context(), sub)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	query := `
SELECT DISTINCT st.epg_channel_id, st.name, COALESCE(st.logo_url, '')
FROM streams st
WHERE st.type = 'live' AND st.enabled = 1
  AND st.epg_channel_id IS NOT NULL AND st.epg_channel_id <> ''`
	args := []any{}
	if restricted {
		query += `
  AND st.id IN (
    SELECT bi.stream_id FROM bouquet_items bi
    JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id
    WHERE pb.package_id = ?
  )`
		args = append(args, packageID)
	}
	query += ` ORDER BY st.epg_channel_id, st.id`
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	type xmlChannel struct {
		ID, Name, Icon string
	}
	channels := make([]xmlChannel, 0)
	seen := make(map[string]bool)
	for rows.Next() {
		var ch xmlChannel
		if err := rows.Scan(&ch.ID, &ch.Name, &ch.Icon); err != nil {
			continue
		}
		if seen[ch.ID] {
			continue
		}
		seen[ch.ID] = true
		channels = append(channels, ch)
	}
	rows.Close()

	type xmlProgramme struct {
		Channel     string
		Title       string
		Description string
		Lang        string
		StartAt     time.Time
		StopAt      time.Time
	}
	programmes := make([]xmlProgramme, 0)
	if len(channels) > 0 {
		placeholders := make([]string, len(channels))
		pargs := make([]any, len(channels))
		for i, ch := range channels {
			placeholders[i] = "?"
			pargs[i] = ch.ID
		}
		prows, err := s.db.QueryContext(r.Context(), `
SELECT epg_channel_id, title, COALESCE(description, ''), lang, start_at, stop_at
FROM epg_programmes
WHERE epg_channel_id IN (`+strings.Join(placeholders, ",")+`)
ORDER BY epg_channel_id, start_at`, pargs...)
		if err != nil {
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}
		for prows.Next() {
			var p xmlProgramme
			if err := prows.Scan(&p.Channel, &p.Title, &p.Description, &p.Lang, &p.StartAt, &p.StopAt); err != nil {
				continue
			}
			programmes = append(programmes, p)
		}
		prows.Close()
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<tv generator-info-name="Xtream Rebuild">` + "\n")
	for _, ch := range channels {
		b.WriteString(`  <channel id="` + xmlEscape(ch.ID) + `">` + "\n")
		b.WriteString(`    <display-name>` + xmlEscape(ch.Name) + `</display-name>` + "\n")
		if ch.Icon != "" {
			b.WriteString(`    <icon src="` + xmlEscape(ch.Icon) + `"/>` + "\n")
		}
		b.WriteString(`  </channel>` + "\n")
	}
	for _, p := range programmes {
		b.WriteString(`  <programme start="` + xmltvTime(p.StartAt) + `" stop="` + xmltvTime(p.StopAt) + `" channel="` + xmlEscape(p.Channel) + `">` + "\n")
		lang := p.Lang
		if lang == "" {
			lang = "ar"
		}
		b.WriteString(`    <title lang="` + xmlEscape(lang) + `">` + xmlEscape(p.Title) + `</title>` + "\n")
		if p.Description != "" {
			b.WriteString(`    <desc lang="` + xmlEscape(lang) + `">` + xmlEscape(p.Description) + `</desc>` + "\n")
		}
		b.WriteString(`  </programme>` + "\n")
	}
	b.WriteString("</tv>\n")

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Enigma2 legacy client surface: enigma2.php
// ---------------------------------------------------------------------------

type enigmaField struct {
	name  string
	value string
}

type enigmaItem []enigmaField

func categoryNames(cats []map[string]any) map[string]string {
	names := make(map[string]string, len(cats))
	for _, c := range cats {
		names[fmt.Sprint(c["category_id"])] = fmt.Sprint(c["category_name"])
	}
	return names
}

func enigmaURL(base, username, password, typ string, extra ...[2]string) string {
	v := url.Values{}
	v.Set("username", username)
	v.Set("password", password)
	v.Set("type", typ)
	for _, kv := range extra {
		if kv[1] != "" {
			v.Set(kv[0], kv[1])
		}
	}
	return base + "/enigma2.php?" + v.Encode()
}

func (s *Server) enigmaDeviceTrack(w http.ResponseWriter, r *http.Request, params map[string]string) bool {
	key := firstNonEmpty(params["device_key"], params["serial"], params["mac"], params["device"],
		params["deviceid"], params["device_id"], r.Header.Get("X-Device-Key"))
	if key == "" {
		return true
	}
	if len(key) > 128 {
		key = key[:128]
	}
	var status string
	err := s.db.QueryRowContext(r.Context(), `SELECT status FROM enigma_devices WHERE device_key = ?`, key).Scan(&status)
	if err == sql.ErrNoRows {
		return true
	}
	if err != nil {
		return true
	}
	if status != "active" {
		http.Error(w, "Device disabled", http.StatusForbidden)
		return false
	}
	_, _ = s.db.ExecContext(r.Context(), `
UPDATE enigma_devices SET last_seen_at = UTC_TIMESTAMP(6), last_ip = ?, last_ua = ? WHERE device_key = ?`,
		s.clientIP(r), truncate(r.UserAgent(), 500), key)
	return true
}

func (s *Server) handleEnigma2(w http.ResponseWriter, r *http.Request) {
	if !s.screenLegacyRequest(w, r) {
		return
	}
	params := portalParams(r)
	username := strings.TrimSpace(params["username"])
	password := params["password"]
	if username == "" || password == "" {
		if u, p, ok := r.BasicAuth(); ok {
			username, password = u, p
		}
	}
	sub, err := s.authenticateSubscriber(r.Context(), username, password)
	if err != nil {
		s.authFailures.Add(1)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if !s.enigmaDeviceTrack(w, r, params) {
		return
	}

	action := strings.ToLower(strings.TrimSpace(firstNonEmpty(params["type"], params["action"], params["func"])))
	items, status, msg := s.enigmaItems(r.Context(), r, sub, username, password, action, params)
	if status != 0 {
		http.Error(w, msg, status)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var b strings.Builder
	if len(items) == 0 {
		b.WriteString("<items/>")
	} else {
		b.WriteString("<items>")
		for _, item := range items {
			b.WriteString("<channel>")
			for _, f := range item {
				b.WriteString("<" + f.name + ">" + xmlEscape(f.value) + "</" + f.name + ">")
			}
			b.WriteString("</channel>")
		}
		b.WriteString("</items>")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) enigmaItems(ctx context.Context, r *http.Request, sub *subscriberAuth, username, password, action string, params map[string]string) ([]enigmaItem, int, string) {
	base := s.publicBaseURL(r)
	userEsc := url.PathEscape(username)
	passEsc := url.PathEscape(password)
	catID := firstNonEmpty(params["category_id"], params["cat_id"], params["category"], params["scat_id"])

	switch action {
	case "get_live_categories":
		cats, err := s.liveCategories(ctx, sub)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load categories"
		}
		items := make([]enigmaItem, 0, len(cats))
		for _, c := range cats {
			id := fmt.Sprint(c["category_id"])
			name := fmt.Sprint(c["category_name"])
			items = append(items, enigmaItem{
				{"title", name},
				{"category_title", name},
				{"category_id", id},
				{"id", id},
				{"description", "Live Streams Category"},
				{"playlist_name", "Live [ " + name + " ]"},
				{"playlist_url", enigmaURL(base, username, password, "get_live_streams", [2]string{"category_id", id})},
			})
		}
		return items, 0, ""

	case "get_live_streams":
		streams, err := s.liveStreams(ctx, sub, catID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load live streams"
		}
		cats, _ := s.liveCategories(ctx, sub)
		names := categoryNames(cats)
		items := make([]enigmaItem, 0, len(streams))
		for _, st := range streams {
			id := fmt.Sprint(st["stream_id"])
			cid := fmt.Sprint(st["category_id"])
			name := fmt.Sprint(st["name"])
			logo := fmt.Sprint(st["stream_icon"])
			archive := fmt.Sprint(st["tv_archive"])
			archiveDays := fmt.Sprint(st["tv_archive_duration"])
			epg := fmt.Sprint(st["epg_channel_id"])
			src := fmt.Sprintf("%s/live/%s/%s/%s.ts", base, userEsc, passEsc, id)
			items = append(items, enigmaItem{
				{"title", name},
				{"stream_display_name", name},
				{"channel_id", id},
				{"stream_id", id},
				{"category_id", cid},
				{"category_title", names[cid]},
				{"stream_icon", logo},
				{"desc_image", logo},
				{"epg_channel_id", epg},
				{"stream_source", src},
				{"stream_url", src},
				{"tv_archive", archive},
				{"tv_archive_duration", archiveDays},
				{"description", ""},
				{"playlist_url", enigmaURL(base, username, password, "get_live_streams", [2]string{"category_id", cid})},
			})
		}
		return items, 0, ""

	case "get_vod_categories":
		cats, err := s.vodCategories(ctx, sub)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load VOD categories"
		}
		items := make([]enigmaItem, 0, len(cats))
		for _, c := range cats {
			id := fmt.Sprint(c["category_id"])
			name := fmt.Sprint(c["category_name"])
			items = append(items, enigmaItem{
				{"title", name},
				{"category_title", name},
				{"category_id", id},
				{"id", id},
				{"description", "Movie Streams Category"},
				{"playlist_name", "Movie [ " + name + " ]"},
				{"playlist_url", enigmaURL(base, username, password, "get_vod_streams", [2]string{"category_id", id})},
			})
		}
		return items, 0, ""

	case "get_vod_streams":
		rows, err := s.vodStreamRows(ctx, sub, catID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load VOD streams"
		}
		cats, _ := s.vodCategories(ctx, sub)
		names := categoryNames(cats)
		items := make([]enigmaItem, 0, len(rows))
		for _, row := range rows {
			id := strconv.FormatInt(row.ID, 10)
			cid := strconv.FormatInt(row.CategoryID, 10)
			ext := row.ContainerExtension
			if ext == "" {
				ext = "mp4"
			}
			src := fmt.Sprintf("%s/movie/%s/%s/%s.%s", base, userEsc, passEsc, id, ext)
			items = append(items, enigmaItem{
				{"title", row.Name},
				{"stream_display_name", row.Name},
				{"id", id},
				{"stream_id", id},
				{"movie_image", row.Logo},
				{"stream_icon", row.Logo},
				{"desc_image", row.Logo},
				{"category_id", cid},
				{"category_title", names[cid]},
				{"stream_source", src},
				{"stream_url", src},
				{"target_container", ext},
				{"description", ""},
			})
		}
		return items, 0, ""

	case "get_series_categories":
		cats, err := s.seriesCategories(ctx, sub)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load series categories"
		}
		items := make([]enigmaItem, 0, len(cats))
		for _, c := range cats {
			id := fmt.Sprint(c["category_id"])
			name := fmt.Sprint(c["category_name"])
			items = append(items, enigmaItem{
				{"title", name},
				{"category_title", name},
				{"category_id", id},
				{"id", id},
				{"description", "TV Series Category"},
				{"playlist_name", "TV Series [ " + name + " ]"},
				{"playlist_url", enigmaURL(base, username, password, "get_series", [2]string{"category_id", id})},
			})
		}
		return items, 0, ""

	case "get_series":
		rows, err := s.seriesRows(ctx, sub, catID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load series"
		}
		cats, _ := s.seriesCategories(ctx, sub)
		names := categoryNames(cats)
		items := make([]enigmaItem, 0, len(rows))
		for _, row := range rows {
			id := strconv.FormatInt(row.ID, 10)
			cid := strconv.FormatInt(row.CategoryID, 10)
			items = append(items, enigmaItem{
				{"title", row.Name},
				{"series_id", id},
				{"id", id},
				{"cover", row.CoverURL},
				{"stream_icon", row.CoverURL},
				{"desc_image", row.CoverURL},
				{"category_id", cid},
				{"category_title", names[cid]},
				{"description", row.Plot},
				{"stream_source", ""},
				{"playlist_url", enigmaURL(base, username, password, "get_seasons", [2]string{"series_id", id})},
			})
		}
		return items, 0, ""

	case "get_seasons":
		seriesID, err := strconv.ParseInt(firstNonEmpty(params["series_id"], params["id"]), 10, 64)
		if err != nil || seriesID <= 0 {
			return nil, http.StatusBadRequest, "series_id is required"
		}
		allowed, err := s.subscriberCanAccessSeries(ctx, sub, seriesID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not verify series access"
		}
		if !allowed {
			return nil, http.StatusForbidden, "Series not allowed"
		}
		rows, err := s.db.QueryContext(ctx, `
SELECT id, season_number, name, COALESCE(overview, ''), cover_url
FROM seasons WHERE series_id = ? ORDER BY season_number`, seriesID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load seasons"
		}
		defer rows.Close()
		items := make([]enigmaItem, 0)
		for rows.Next() {
			var id int64
			var num int
			var name, overview, cover string
			if err := rows.Scan(&id, &num, &name, &overview, &cover); err != nil {
				continue
			}
			title := name
			if title == "" {
				title = fmt.Sprintf("Season %02d", num)
			}
			sid := strconv.FormatInt(seriesID, 10)
			items = append(items, enigmaItem{
				{"season_num", strconv.Itoa(num)},
				{"season_number", strconv.Itoa(num)},
				{"title", title},
				{"id", strconv.FormatInt(id, 10)},
				{"series_id", sid},
				{"description", overview},
				{"cover", cover},
				{"stream_icon", cover},
				{"playlist_url", enigmaURL(base, username, password, "get_series_streams",
					[2]string{"series_id", sid}, [2]string{"season", strconv.Itoa(num)})},
			})
		}
		return items, 0, ""

	case "get_series_streams":
		seriesID, err := strconv.ParseInt(firstNonEmpty(params["series_id"], params["id"]), 10, 64)
		if err != nil || seriesID <= 0 {
			return nil, http.StatusBadRequest, "series_id is required"
		}
		allowed, err := s.subscriberCanAccessSeries(ctx, sub, seriesID)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not verify series access"
		}
		if !allowed {
			return nil, http.StatusForbidden, "Series not allowed"
		}
		var seriesName, categoryID string
		_ = s.db.QueryRowContext(ctx, `SELECT name, COALESCE(category_id, 0) FROM series WHERE id = ?`, seriesID).Scan(&seriesName, &categoryID)
		catName := ""
		if cid, err := strconv.ParseInt(categoryID, 10, 64); err == nil && cid > 0 {
			_ = s.db.QueryRowContext(ctx, `SELECT name FROM categories WHERE id = ?`, cid).Scan(&catName)
		}
		query := `
SELECT id, season_number, episode_num, title, COALESCE(plot, ''), COALESCE(logo_url, ''),
       container_extension, duration_secs
FROM episodes WHERE series_id = ? AND enabled = 1`
		args := []any{seriesID}
		seasonRaw := firstNonEmpty(params["season"], params["season_number"], params["season_num"])
		if seasonRaw != "" {
			if n, err := strconv.ParseInt(seasonRaw, 10, 64); err == nil {
				query += ` AND season_number = ?`
				args = append(args, n)
			}
		}
		query += ` ORDER BY season_number, episode_num`
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, http.StatusInternalServerError, "Could not load episodes"
		}
		defer rows.Close()
		sid := strconv.FormatInt(seriesID, 10)
		items := make([]enigmaItem, 0)
		for rows.Next() {
			var (
				id                         int64
				seasonNum, epNum, duration int
				title, plot, logo, ext     string
			)
			if err := rows.Scan(&id, &seasonNum, &epNum, &title, &plot, &logo, &ext, &duration); err != nil {
				continue
			}
			if ext == "" {
				ext = "mp4"
			}
			eid := strconv.FormatInt(id, 10)
			src := fmt.Sprintf("%s/series/%s/%s/%s.%s", base, userEsc, passEsc, eid, ext)
			items = append(items, enigmaItem{
				{"id", eid},
				{"episode_num", strconv.Itoa(epNum)},
				{"season_num", strconv.Itoa(seasonNum)},
				{"season_number", strconv.Itoa(seasonNum)},
				{"title", fmt.Sprintf("Episode %02d - %s", epNum, title)},
				{"episode_title", title},
				{"series_id", sid},
				{"series_name", seriesName},
				{"category_id", categoryID},
				{"category_title", catName},
				{"description", plot},
				{"cover", logo},
				{"stream_icon", logo},
				{"stream_source", src},
				{"stream_url", src},
				{"target_container", ext},
				{"duration", strconv.Itoa(duration)},
			})
		}
		return items, 0, ""
	}
	return nil, http.StatusBadRequest, "Unsupported type"
}

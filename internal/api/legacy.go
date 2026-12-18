package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Legacy client surface: player_api.php, get.php, live HLS delivery
// ---------------------------------------------------------------------------

var segmentNameRE = regexp.MustCompile(`^[A-Za-z0-9_\-]+\.(ts|m4s|mp4|m3u8|key)$`)

type legacyCreds struct {
	Username string
	Password string
}

func legacyCredentials(r *http.Request) legacyCreds {
	q := r.URL.Query()
	username := q.Get("username")
	password := q.Get("password")
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if username == "" {
			username = r.FormValue("username")
		}
		if password == "" {
			password = r.FormValue("password")
		}
	}
	return legacyCreds{Username: strings.TrimSpace(username), Password: password}
}

func (s *Server) subscriberFromRequest(r *http.Request, creds legacyCreds) (*subscriberAuth, error) {
	if creds.Username == "" || creds.Password == "" {
		return nil, errSubscriberInvalid
	}
	return s.authenticateSubscriber(r.Context(), creds.Username, creds.Password)
}

func (s *Server) publicBaseURL(r *http.Request) string {
	host := s.cfg.PublicHost
	if host == "" {
		host = r.Host
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h
		}
	}
	if host == "" {
		host = "localhost"
	}
	port := s.cfg.PublicHTTPPort
	if port == "" {
		return "http://" + host
	}
	return "http://" + host + ":" + port
}

func (s *Server) rtmpBaseURL(r *http.Request) string {
	host := s.cfg.PublicHost
	if host == "" {
		host = r.Host
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h
		}
	}
	return "rtmp://" + host + ":1935"
}

// subscriberStreamScope reports whether the subscriber is restricted to the
// bouquets of their package, and returns the package id to bind in queries.
func (s *Server) subscriberStreamScope(ctx context.Context, sub *subscriberAuth) (restricted bool, packageID int64, err error) {
	if sub.PackageID == nil {
		return false, 0, nil
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM package_bouquets WHERE package_id = ?`, *sub.PackageID).Scan(&count); err != nil {
		return false, 0, err
	}
	if count == 0 {
		return false, 0, nil
	}
	return true, *sub.PackageID, nil
}

func (s *Server) activeConnections(ctx context.Context, subscriberID int64) int {
	var n int
	_ = s.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT session_key) FROM sessions_active
WHERE subscriber_id = ? AND last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`, subscriberID).Scan(&n)
	return n
}

func (s *Server) subscriberCanAccessStream(ctx context.Context, sub *subscriberAuth, streamID int64) (allowed bool, streamName string, err error) {
	var (
		name    string
		enabled bool
		stype   string
	)
	err = s.db.QueryRowContext(ctx, `SELECT name, enabled, type FROM streams WHERE id = ?`, streamID).Scan(&name, &enabled, &stype)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	if !enabled || stype != "live" {
		return false, name, nil
	}
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return false, "", err
	}
	if !restricted {
		return true, name, nil
	}
	var count int
	err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM bouquet_items bi
JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id
WHERE pb.package_id = ? AND bi.stream_id = ?`, packageID, streamID).Scan(&count)
	if err != nil {
		return false, "", err
	}
	return count > 0, name, nil
}

// ---------------------------------------------------------------------------
// player_api.php
// ---------------------------------------------------------------------------

func (s *Server) handlePlayerAPI(w http.ResponseWriter, r *http.Request) {
	creds := legacyCredentials(r)
	sub, err := s.subscriberFromRequest(r, creds)
	if err != nil {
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
	ctx := r.Context()

	switch action {
	case "":
		s.playerUserInfo(w, r, sub, creds.Password)
	case "get_live_categories":
		s.playerLiveCategories(w, r, sub)
	case "get_live_streams":
		s.playerLiveStreams(w, r, sub)
	case "get_vod_categories":
		s.playerVODCategories(w, r, sub)
	case "get_vod_streams":
		s.playerVODStreams(w, r, sub)
	case "get_vod_info":
		s.playerVODInfo(w, r, sub)
	case "get_series_categories":
		s.playerSeriesCategories(w, r, sub)
	case "get_series":
		s.playerSeriesList(w, r, sub)
	case "get_series_info":
		s.playerSeriesInfo(w, r, sub)
	case "get_short_epg":
		s.writeEPGListings(w, r, sub, false)
	case "get_simple_data_table":
		s.writeEPGListings(w, r, sub, true)
	default:
		_ = ctx
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

func (s *Server) playerUserInfo(w http.ResponseWriter, r *http.Request, sub *subscriberAuth, password string) {
	activeCons := s.activeConnections(r.Context(), sub.ID)
	var expDate any
	if sub.ExpiresAt != nil {
		expDate = strconv.FormatInt(sub.ExpiresAt.Unix(), 10)
	}
	status := "Active"
	if sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now().UTC()) {
		status = "Expired"
	}
	isTrial := "0"
	isTrialBool := false
	if sub.PackageID != nil {
		_ = s.db.QueryRowContext(r.Context(), `SELECT is_trial FROM packages WHERE id = ?`, *sub.PackageID).Scan(&isTrialBool)
		if isTrialBool {
			isTrial = "1"
		}
	}
	var mainHost string
	if err := s.db.QueryRowContext(r.Context(), `SELECT host, https_port, rtmp_port FROM servers WHERE is_main = 1 ORDER BY id LIMIT 1`).Scan(&mainHost, new(int), new(int)); err != nil {
		mainHost = s.cfg.PublicHost
		if mainHost == "" {
			mainHost = "localhost"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_info": map[string]any{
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
		},
		"server_info": map[string]any{
			"url":             mainHost,
			"port":            s.cfg.PublicHTTPPort,
			"https_port":      "8443",
			"server_protocol": "http",
			"rtmp_port":       "8880",
			"timezone":        "UTC",
			"timestamp_now":   time.Now().Unix(),
			"time_now":        time.Now().UTC().Format("2006-01-02 15:04:05"),
		},
	})
}

func (s *Server) playerLiveCategories(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	restricted, packageID, err := s.subscriberStreamScope(r.Context(), sub)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	query := `
SELECT DISTINCT c.id, c.name, COALESCE(c.parent_id, 0)
FROM categories c
JOIN streams st ON st.category_id = c.id AND st.type = 'live' AND st.enabled = 1`
	args := []any{}
	if restricted {
		query += `
JOIN bouquet_items bi ON bi.stream_id = st.id
JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id AND pb.package_id = ?`
		args = append(args, packageID)
	}
	query += ` WHERE c.type = 'live' ORDER BY c.sort_order, c.name`

	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, parent int64
		var name string
		if err := rows.Scan(&id, &name, &parent); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"category_id":   strconv.FormatInt(id, 10),
			"category_name": name,
			"parent_id":     parent,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) playerLiveStreams(w http.ResponseWriter, r *http.Request, sub *subscriberAuth) {
	restricted, packageID, err := s.subscriberStreamScope(r.Context(), sub)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	query := `
SELECT st.id, st.name, COALESCE(st.logo_url, ''), COALESCE(st.epg_channel_id, ''),
       COALESCE(st.category_id, 0), st.created_at, COALESCE(c.sort_order, 0)
FROM streams st
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'live' AND st.enabled = 1`
	args := []any{}
	if categoryID := r.URL.Query().Get("category_id"); categoryID != "" {
		if cid, err := strconv.ParseInt(categoryID, 10, 64); err == nil {
			query += ` AND st.category_id = ?`
			args = append(args, cid)
		}
	}
	if restricted {
		query += `
 AND st.id IN (
   SELECT bi.stream_id FROM bouquet_items bi
   JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id
   WHERE pb.package_id = ?
 )`
		args = append(args, packageID)
	}
	query += ` ORDER BY c.sort_order, st.id`

	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		log.Printf("player live streams query error: %v", err)
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	num := 0
	for rows.Next() {
		var (
			id, categoryID  int64
			name, logo, epg string
			added           time.Time
			sortOrder       int
		)
		if err := rows.Scan(&id, &name, &logo, &epg, &categoryID, &added, &sortOrder); err != nil {
			continue
		}
		num++
		out = append(out, map[string]any{
			"num":                 num,
			"name":                name,
			"stream_type":         "live",
			"stream_id":           id,
			"stream_icon":         logo,
			"epg_channel_id":      epg,
			"added":               strconv.FormatInt(added.Unix(), 10),
			"category_id":         strconv.FormatInt(categoryID, 10),
			"custom_sid":          "",
			"tv_archive":          0,
			"direct_source":       "",
			"tv_archive_duration": 0,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------------------
// get.php (M3U playlist)
// ---------------------------------------------------------------------------

func (s *Server) handleGetPlaylist(w http.ResponseWriter, r *http.Request) {
	creds := legacyCredentials(r)
	sub, err := s.subscriberFromRequest(r, creds)
	if err != nil {
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}

	playlistType := r.URL.Query().Get("type")
	if playlistType == "" {
		playlistType = "m3u_plus"
	}
	output := r.URL.Query().Get("output")
	if output == "" {
		output = "ts"
	}

	restricted, packageID, err := s.subscriberStreamScope(r.Context(), sub)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	query := `
SELECT st.id, st.name, COALESCE(st.logo_url, ''), COALESCE(st.epg_channel_id, ''),
       COALESCE(c.name, 'Uncategorized')
FROM streams st
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'live' AND st.enabled = 1`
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
	query += ` ORDER BY c.sort_order, st.id`

	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	base := s.publicBaseURL(r)
	ext := "ts"
	if output == "m3u8" {
		ext = "m3u8"
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for rows.Next() {
		var (
			id         int64
			name, logo string
			epg, group string
		)
		if err := rows.Scan(&id, &name, &logo, &epg, &group); err != nil {
			continue
		}
		if playlistType == "m3u_plus" {
			fmt.Fprintf(&b, `#EXTINF:-1 tvg-id="%s" tvg-name="%s" tvg-logo="%s" group-title="%s",%s`+"\n",
				attrEscape(epg), attrEscape(name), attrEscape(logo), attrEscape(group), name)
		} else {
			fmt.Fprintf(&b, "#EXTINF:-1,%s\n", name)
		}
		var url string
		if ext == "m3u8" {
			url = fmt.Sprintf("%s/live/%s/%s/%d.m3u8", base, creds.Username, creds.Password, id)
		} else if output == "rtmp" {
			url = fmt.Sprintf("%s/live/%s/%s/%d", s.rtmpBaseURL(r), creds.Username, creds.Password, id)
		} else {
			url = fmt.Sprintf("%s/live/%s/%s/%d.ts", base, creds.Username, creds.Password, id)
		}
		b.WriteString(url)
		b.WriteString("\n")
	}

	// VOD entries.
	vodQuery := `
SELECT st.id, st.name, COALESCE(st.logo_url, ''), COALESCE(c.name, 'Movies'), COALESCE(vd.container_extension, 'mp4')
FROM streams st
LEFT JOIN vod_details vd ON vd.stream_id = st.id
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'vod' AND st.enabled = 1`
	vodArgs := []any{}
	if restricted {
		vodQuery += ` AND st.id IN (
  SELECT bi.stream_id FROM bouquet_items bi
  JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id
  WHERE pb.package_id = ?
)`
		vodArgs = append(vodArgs, packageID)
	}
	vodQuery += ` ORDER BY c.sort_order, st.id`
	if vodRows, err := s.db.QueryContext(r.Context(), vodQuery, vodArgs...); err == nil {
		for vodRows.Next() {
			var (
				id                     int64
				name, logo, group, ext string
			)
			if err := vodRows.Scan(&id, &name, &logo, &group, &ext); err != nil {
				continue
			}
			if ext == "" {
				ext = "mp4"
			}
			group = "VOD | " + group
			if playlistType == "m3u_plus" {
				fmt.Fprintf(&b, `#EXTINF:-1 tvg-id="" tvg-name="%s" tvg-logo="%s" group-title="%s",%s`+"\n",
					attrEscape(name), attrEscape(logo), attrEscape(group), name)
			} else {
				fmt.Fprintf(&b, "#EXTINF:-1,%s\n", name)
			}
			fmt.Fprintf(&b, "%s/movie/%s/%s/%d.%s\n", base, creds.Username, creds.Password, id, ext)
		}
		vodRows.Close()
	}

	// Series episodes.
	seriesQuery := `
SELECT e.id, e.title, COALESCE(e.logo_url, ''), se.name, COALESCE(e.container_extension, 'mp4')
FROM episodes e
JOIN series se ON se.id = e.series_id
WHERE e.enabled = 1 AND se.enabled = 1`
	seriesArgs := []any{}
	if restricted {
		seriesQuery += ` AND se.id IN (
  SELECT bs.series_id FROM bouquet_series bs
  JOIN package_bouquets pb ON pb.bouquet_id = bs.bouquet_id
  WHERE pb.package_id = ?
)`
		seriesArgs = append(seriesArgs, packageID)
	}
	seriesQuery += ` ORDER BY se.name, e.season_number, e.episode_num, e.id`
	if seriesRows, err := s.db.QueryContext(r.Context(), seriesQuery, seriesArgs...); err == nil {
		for seriesRows.Next() {
			var (
				id                      int64
				title, logo, group, ext string
			)
			if err := seriesRows.Scan(&id, &title, &logo, &group, &ext); err != nil {
				continue
			}
			if ext == "" {
				ext = "mp4"
			}
			group = "SERIES | " + group
			if playlistType == "m3u_plus" {
				fmt.Fprintf(&b, `#EXTINF:-1 tvg-id="" tvg-name="%s" tvg-logo="%s" group-title="%s",%s`+"\n",
					attrEscape(title), attrEscape(logo), attrEscape(group), title)
			} else {
				fmt.Fprintf(&b, "#EXTINF:-1,%s\n", title)
			}
			fmt.Fprintf(&b, "%s/series/%s/%s/%d.%s\n", base, creds.Username, creds.Password, id, ext)
		}
		seriesRows.Close()
	}

	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="playlist.m3u"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func attrEscape(v string) string {
	v = strings.ReplaceAll(v, `"`, `'`)
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return v
}

// ---------------------------------------------------------------------------
// Live HLS delivery with subscriber/session enforcement
// ---------------------------------------------------------------------------

func (s *Server) handleLivePlaylist(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	password := r.PathValue("password")
	file := r.PathValue("file")

	sub, err := s.authenticateSubscriber(r.Context(), username, password)
	if err != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	streamID, ext, ok := parseStreamFile(file)
	if !ok {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	allowed, _, err := s.subscriberCanAccessStream(r.Context(), sub, streamID)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if !allowed {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// Legacy players often request the .ts URL directly; send them to HLS.
	if ext == "ts" {
		target := fmt.Sprintf("/live/%s/%s/%d.m3u8", username, password, streamID)
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	if ext != "m3u8" {
		http.Error(w, "Unsupported format", http.StatusUnsupportedMediaType)
		return
	}

	// Register/touch the viewing session and enforce max_connections.
	ctx := r.Context()
	sessionKey := sessionKeyFor(sub.ID, streamID, clientIP(r), r.UserAgent(), "hls")
	now := time.Now().UTC()
	var existingLastSeen time.Time
	err = s.db.QueryRowContext(ctx, `SELECT last_seen_at FROM sessions_active WHERE session_key = ?`, sessionKey).Scan(&existingLastSeen)
	isNewSession := errors.Is(err, sql.ErrNoRows) || (err == nil && now.Sub(existingLastSeen) > 30*time.Second)
	if isNewSession && s.activeConnections(ctx, sub.ID) >= sub.MaxConnections {
		http.Error(w, "Connection limit reached", http.StatusForbidden)
		return
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO sessions_active (subscriber_id, stream_id, client_ip, user_agent, container, session_key, started_at, last_seen_at)
VALUES (?, ?, ?, ?, 'hls', ?, UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE last_seen_at = VALUES(last_seen_at), stream_id = VALUES(stream_id)`,
		sub.ID, streamID, clientIP(r), truncate(r.UserAgent(), 500), sessionKey); err != nil {
		log.Printf("session upsert error: %v", err)
	}

	// Wait briefly for streamd to produce the first playlist.
	playlistPath := filepath.Join(s.cfg.HLSDir, "live", strconv.FormatInt(streamID, 10), "index.m3u8")
	deadline := time.Now().Add(4 * time.Second)
	for {
		if info, err := osStat(playlistPath); err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			http.Error(w, "Stream is not running", http.StatusServiceUnavailable)
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	serveHLSFile(w, r, playlistPath, "application/vnd.apple.mpegurl")
}

func (s *Server) handleLiveSegment(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	password := r.PathValue("password")
	streamIDText := r.PathValue("streamID")
	segment := r.PathValue("segment")

	sub, err := s.authenticateSubscriber(r.Context(), username, password)
	if err != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	streamID, err := strconv.ParseInt(streamIDText, 10, 64)
	if err != nil || streamID <= 0 {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if !segmentNameRE.MatchString(segment) || strings.HasSuffix(segment, ".m3u8") {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	allowed, _, err := s.subscriberCanAccessStream(r.Context(), sub, streamID)
	if err != nil {
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if !allowed {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// Touch session if it exists (playlist poll normally creates it).
	sessionKey := sessionKeyFor(sub.ID, streamID, clientIP(r), r.UserAgent(), "hls")
	_, _ = s.db.ExecContext(r.Context(), `
UPDATE sessions_active SET last_seen_at = UTC_TIMESTAMP(6) WHERE session_key = ?`, sessionKey)

	segmentPath := filepath.Join(s.cfg.HLSDir, "live", strconv.FormatInt(streamID, 10), segment)
	contentType := "video/mp2t"
	if strings.HasSuffix(segment, ".m4s") || strings.HasSuffix(segment, ".mp4") {
		contentType = "video/mp4"
	}
	serveHLSFile(w, r, segmentPath, contentType)
}

func parseStreamFile(file string) (streamID int64, ext string, ok bool) {
	base, ext, found := strings.Cut(file, ".")
	if !found {
		return 0, "", false
	}
	id, err := strconv.ParseInt(base, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, strings.ToLower(ext), true
}

func sessionKeyFor(subscriberID, streamID int64, ip, ua, container string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%s|%s", subscriberID, streamID, ip, ua, container)))
	return hex.EncodeToString(sum[:])
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		return strings.TrimSpace(first)
	}
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return strings.TrimSpace(ip)
	}
	host, _, err := cutHostPort(r.RemoteAddr)
	if err {
		return host
	}
	return r.RemoteAddr
}

func cutHostPort(addr string) (string, string, bool) {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return addr, "", false
	}
	return addr[:i], addr[i+1:], true
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// archiveStaleSessions moves inactive sessions to history and deletes them.
func (s *Server) archiveStaleSessions(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `
INSERT INTO sessions_history (subscriber_id, stream_id, client_ip, user_agent, container, started_at, ended_at)
SELECT subscriber_id, stream_id, client_ip, user_agent, container, started_at, last_seen_at
FROM sessions_active
WHERE last_seen_at < UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`)
	_, _ = s.db.ExecContext(ctx, `
DELETE FROM sessions_active WHERE last_seen_at < UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`)
}

// ---------------------------------------------------------------------------
// Internal streamd control plane
// ---------------------------------------------------------------------------

type desiredStream struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SourceURL string `json:"source_url"`
}

type desiredResponse struct {
	ServerID int64           `json:"server_id"`
	Streams  []desiredStream `json:"streams"`
}

func (s *Server) handleDesiredStreams(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var serverID int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM servers ORDER BY is_main DESC, id ASC LIMIT 1`).Scan(&serverID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "no server configured")
		return
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, source_url FROM streams WHERE type = 'live' AND enabled = 1 ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load desired streams")
		return
	}
	defer rows.Close()
	streams := make([]desiredStream, 0)
	for rows.Next() {
		var item desiredStream
		if err := rows.Scan(&item.ID, &item.Name, &item.SourceURL); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read desired streams")
			return
		}
		streams = append(streams, item)
	}
	writeJSON(w, http.StatusOK, desiredResponse{ServerID: serverID, Streams: streams})
}

type heartbeatProcess struct {
	StreamID  int64      `json:"stream_id"`
	PID       int        `json:"pid"`
	Status    string     `json:"status"`
	LastError *string    `json:"last_error"`
	StartedAt *time.Time `json:"started_at"`
}

type heartbeatRequest struct {
	ServerID  int64              `json:"server_id"`
	Version   string             `json:"version"`
	Processes []heartbeatProcess `json:"processes"`
}

var validInstanceStatuses = map[string]bool{
	"starting": true, "running": true, "stopped": true, "error": true,
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req heartbeatRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.ServerID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "server_id is required")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
UPDATE servers SET last_heartbeat_at = UTC_TIMESTAMP(6), status = 'online' WHERE id = ?`, req.ServerID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update server heartbeat")
		return
	}

	reported := make(map[int64]bool, len(req.Processes))
	for _, p := range req.Processes {
		status := p.Status
		if !validInstanceStatuses[status] {
			status = "error"
		}
		var pid any
		if p.PID > 0 {
			pid = p.PID
		}
		reported[p.StreamID] = true
		if _, err := tx.ExecContext(ctx, `
INSERT INTO stream_instances (stream_id, server_id, pid, status, last_error, started_at, last_heartbeat_at)
VALUES (?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE pid = VALUES(pid), status = VALUES(status), last_error = VALUES(last_error),
  started_at = COALESCE(VALUES(started_at), started_at), last_heartbeat_at = UTC_TIMESTAMP(6)`,
			p.StreamID, req.ServerID, pid, status, p.LastError, p.StartedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not record process")
			return
		}
	}

	// Instances that disappeared from the heartbeat are no longer running.
	rows, err := tx.QueryContext(ctx, `SELECT id, stream_id FROM stream_instances WHERE server_id = ? AND status IN ('starting','running')`, req.ServerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load instances")
		return
	}
	var stale []int64
	for rows.Next() {
		var instanceID, streamID int64
		if err := rows.Scan(&instanceID, &streamID); err == nil && !reported[streamID] {
			stale = append(stale, instanceID)
		}
	}
	rows.Close()
	for _, instanceID := range stale {
		if _, err := tx.ExecContext(ctx, `UPDATE stream_instances SET status = 'stopped', pid = NULL WHERE id = ?`, instanceID); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update instance")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit heartbeat")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_id": req.ServerID})
}

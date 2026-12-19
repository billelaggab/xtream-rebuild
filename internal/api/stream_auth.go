package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version of the Phase 3 API surface (used in metrics and agent handshake).
const Version = "0.3.0"

// ---------------------------------------------------------------------------
// Settings helpers (JSON values in the settings table)
// ---------------------------------------------------------------------------

func (s *Server) settingInt(ctx context.Context, key string, def int) int {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE setting_key = ?`, key).Scan(&raw); err != nil {
		return def
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil {
			return def
		}
		return int(f)
	}
	return v
}

func (s *Server) settingBool(ctx context.Context, key string, def bool) bool {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE setting_key = ?`, key).Scan(&raw); err != nil {
		return def
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return def
	}
	return v
}

func (s *Server) settingString(ctx context.Context, key, def string) string {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE setting_key = ?`, key).Scan(&raw); err != nil {
		return def
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return def
	}
	return v
}

// ---------------------------------------------------------------------------
// Flood limiter (in-memory fixed window per key)
// ---------------------------------------------------------------------------

type floodEntry struct {
	start time.Time
	count int
}

type floodLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	entries map[string]*floodEntry
}

func newFloodLimiter(window time.Duration) *floodLimiter {
	return &floodLimiter{window: window, entries: make(map[string]*floodEntry)}
}

func (l *floodLimiter) allow(key string, limit int, now time.Time) bool {
	if limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 10000 {
		for k, e := range l.entries {
			if now.Sub(e.start) > l.window {
				delete(l.entries, k)
			}
		}
	}
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) >= l.window {
		l.entries[key] = &floodEntry{start: now, count: 1}
		return true
	}
	e.count++
	return e.count <= limit
}

// ---------------------------------------------------------------------------
// Geo/ISP extraction (headers supplied by the edge or a GeoIP sidecar)
// ---------------------------------------------------------------------------

func geoFromRequest(r *http.Request) (country, isp string) {
	country = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	if country == "" {
		country = strings.TrimSpace(r.Header.Get("X-Geo-Country"))
	}
	isp = strings.TrimSpace(r.Header.Get("X-ISP"))
	if isp == "" {
		isp = strings.TrimSpace(r.Header.Get("X-AS-Org"))
	}
	if len(country) > 64 {
		country = country[:64]
	}
	if len(isp) > 128 {
		isp = isp[:128]
	}
	return country, isp
}

// ---------------------------------------------------------------------------
// Blocked IP / UA checks and security events
// ---------------------------------------------------------------------------

func isBlockedIPOrUA(ctx context.Context, db *sql.DB, ip, ua string) (blocked bool, reason string) {
	if ip == "" && ua == "" {
		return false, ""
	}
	var matched string
	err := db.QueryRowContext(ctx, `
SELECT pattern FROM blocked_entities
WHERE (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))
  AND ((kind = 'ip' AND pattern = ?)
    OR (kind = 'ua' AND ? <> '' AND (pattern = ? OR ? LIKE pattern)))
LIMIT 1`, ip, ua, ua, ua).Scan(&matched)
	if err == nil {
		return true, matched
	}
	return false, ""
}

func (s *Server) blockMessage(ctx context.Context) string {
	msg := s.settingString(ctx, "security.block_message", "Access denied")
	if msg == "" {
		msg = "Access denied"
	}
	return msg
}

func (s *Server) recordSecurityEvent(ctx context.Context, subscriberID *int64, kind string, r *http.Request, streamID *int64, detail string) {
	country, isp := geoFromRequest(r)
	if len(detail) > 512 {
		detail = detail[:512]
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO security_events (subscriber_id, kind, client_ip, user_agent, country, isp, stream_id, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		subscriberID, kind, s.clientIP(r), truncate(r.UserAgent(), 500), country, isp, streamID, detail); err != nil {
		log.Printf("security event insert error: %v", err)
	}
}

// screenLegacyRequest enforces IP/UA blocks and the per-IP flood limit on
// legacy client endpoints. It writes the rejection response itself.
func (s *Server) screenLegacyRequest(w http.ResponseWriter, r *http.Request) bool {
	ctx := r.Context()
	ip := s.clientIP(r)
	ua := truncate(r.UserAgent(), 500)
	if blocked, pattern := isBlockedIPOrUA(ctx, s.db, ip, ua); blocked {
		if r.URL.Path == "/portal.php" {
			writeJSON(w, http.StatusForbidden, map[string]any{"js": map[string]any{"error": s.blockMessage(ctx)}})
		} else {
			http.Error(w, s.blockMessage(ctx), http.StatusForbidden)
		}
		_ = pattern
		return false
	}
	limit := s.settingInt(ctx, "security.flood_limit_per_minute", 0)
	if limit > 0 && !s.flood.allow(ip, limit, time.Now()) {
		s.floodBlocks.Add(1)
		s.recordSecurityEvent(ctx, nil, "flood", r, nil, "flood limit exceeded")
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
		return false
	}
	return true
}

// checkAntiShare enforces the anti-sharing IP threshold for active sessions.
// It returns true when the request must be rejected.
func (s *Server) checkAntiShare(w http.ResponseWriter, r *http.Request, sub *subscriberAuth, streamID int64) bool {
	ctx := r.Context()
	if !s.settingBool(ctx, "security.anti_share_enabled", true) {
		return false
	}
	maxIPs := s.settingInt(ctx, "security.anti_share_max_ips", 2)
	if maxIPs <= 0 {
		return false
	}
	curIP := s.clientIP(r)
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT client_ip FROM sessions_active
WHERE subscriber_id = ? AND last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND AND client_ip <> ''`, sub.ID)
	if err != nil {
		return false
	}
	defer rows.Close()
	others := 0
	curKnown := false
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			continue
		}
		if ip == curIP {
			curKnown = true
			continue
		}
		others++
	}
	if curKnown || others < maxIPs {
		return false
	}
	s.antiShareHits.Add(1)
	sid := streamID
	uid := sub.ID
	s.recordSecurityEvent(ctx, &uid, "anti_share", r, &sid,
		fmt.Sprintf("subscriber used from more than %d IPs", maxIPs))
	http.Error(w, "Anti-sharing: too many IP addresses", http.StatusForbidden)
	return true
}

// ---------------------------------------------------------------------------
// Streaming auth hooks
// ---------------------------------------------------------------------------

type streamAuthPlayRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Token     string `json:"token"`
	StreamID  int64  `json:"stream_id"`
	IP        string `json:"ip"`
	UserAgent string `json:"user_agent"`
	Container string `json:"container"`
}

func parseFlexibleJSON(r *http.Request, dst any) error {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		if err := r.ParseForm(); err != nil {
			return err
		}
		raw, err := json.Marshal(formToMap(r))
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, dst)
	}
	return decodeJSON(r, dst)
}

func formToMap(r *http.Request) map[string]any {
	out := make(map[string]any, len(r.Form))
	for k, vals := range r.Form {
		if len(vals) == 0 {
			continue
		}
		if k == "stream_id" {
			if n, err := strconv.ParseInt(vals[0], 10, 64); err == nil {
				out[k] = n
				continue
			}
		}
		out[k] = vals[0]
	}
	return out
}

func (s *Server) authenticatePlayToken(ctx context.Context, token string) (*subscriberAuth, error) {
	if token == "" {
		return nil, errSubscriberInvalid
	}
	var sub subscriberAuth
	err := s.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, package_id, expires_at, max_connections, active, play_token, created_at
FROM subscribers WHERE play_token = ?`, token).Scan(
		&sub.ID, &sub.Username, &sub.PasswordHash, &sub.PackageID, &sub.ExpiresAt,
		&sub.MaxConnections, &sub.Active, &sub.PlayToken, &sub.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errSubscriberInvalid
	}
	if err != nil {
		return nil, err
	}
	if !sub.Active {
		return nil, errSubscriberDisabled
	}
	if sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now().UTC()) {
		return nil, errSubscriberExpired
	}
	return &sub, nil
}

func (s *Server) handleStreamAuthPlay(w http.ResponseWriter, r *http.Request) {
	var req streamAuthPlayRequest
	if err := parseFlexibleJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	ip := strings.TrimSpace(req.IP)
	if ip == "" {
		ip = s.clientIP(r)
	}
	ua := req.UserAgent
	if ua == "" {
		ua = r.UserAgent()
	}
	if blocked, _ := isBlockedIPOrUA(r.Context(), s.db, ip, truncate(ua, 500)); blocked {
		s.recordSecurityEvent(r.Context(), nil, "blocked_play", r, &req.StreamID, "blocked ip or user agent")
		writeError(w, http.StatusForbidden, "blocked", s.blockMessage(r.Context()))
		return
	}
	var sub *subscriberAuth
	var err error
	if req.Username != "" && req.Password != "" {
		sub, err = s.authenticateSubscriber(r.Context(), strings.TrimSpace(req.Username), req.Password)
	} else {
		sub, err = s.authenticatePlayToken(r.Context(), req.Token)
	}
	if err != nil {
		s.authFailures.Add(1)
		writeError(w, http.StatusForbidden, "invalid_credentials", "invalid subscriber credentials")
		return
	}
	if req.StreamID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "stream_id is required")
		return
	}
	allowed, name, err := s.subscriberCanAccessStream(r.Context(), sub, req.StreamID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not verify stream access")
		return
	}
	if !allowed {
		s.authFailures.Add(1)
		sid := req.StreamID
		uid := sub.ID
		s.recordSecurityEvent(r.Context(), &uid, "unauthorized_stream", r, &sid, "subscriber cannot access stream")
		writeError(w, http.StatusForbidden, "forbidden", "stream not allowed for subscriber")
		return
	}
	if s.activeConnections(r.Context(), sub.ID) >= sub.MaxConnections {
		writeError(w, http.StatusTooManyRequests, "connection_limit", "connection limit reached")
		return
	}
	container := req.Container
	if container == "" {
		container = "hls"
	}
	secret := req.Password
	if secret == "" {
		secret = sub.PlayToken
	}
	playURL := fmt.Sprintf("/live/%s/%s/%d.m3u8", sub.Username, secret, req.StreamID)
	if container == "ts" {
		playURL = fmt.Sprintf("/live/%s/%s/%d.ts", sub.Username, secret, req.StreamID)
	}
	writeData(w, http.StatusOK, map[string]any{
		"allowed":       true,
		"subscriber_id": sub.ID,
		"username":      sub.Username,
		"stream_id":     req.StreamID,
		"stream_name":   name,
		"container":     container,
		"play_url":      playURL,
	})
}

type streamAuthPublishRequest struct {
	App   string `json:"app"`
	Name  string `json:"name"`
	Token string `json:"token"`
	Addr  string `json:"addr"`
}

func (s *Server) handleStreamAuthPublish(w http.ResponseWriter, r *http.Request) {
	var req streamAuthPublishRequest
	if err := parseFlexibleJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Token == "" {
		req.Token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	expected := s.settingString(r.Context(), "rtmp.publish_token", "")
	if expected == "" || subtle.ConstantTimeCompare([]byte(req.Token), []byte(expected)) != 1 {
		s.recordSecurityEvent(r.Context(), nil, "publish_denied", r, nil, "invalid publish token")
		writeError(w, http.StatusForbidden, "forbidden", "publish not allowed")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"allowed": true,
		"app":     req.App,
		"name":    name,
	})
}

// ---------------------------------------------------------------------------
// Internal streamd events
// ---------------------------------------------------------------------------

type streamdEventRequest struct {
	ServerID int64  `json:"server_id"`
	StreamID int64  `json:"stream_id"`
	Kind     string `json:"kind"`
	Message  string `json:"message"`
}

func (s *Server) handleStreamdEvents(w http.ResponseWriter, r *http.Request) {
	var req streamdEventRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.ServerID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "server_id is required")
		return
	}
	if req.Kind == "" {
		req.Kind = "info"
	}
	log.Printf("streamd event: server=%d stream=%d kind=%s msg=%s", req.ServerID, req.StreamID, req.Kind, req.Message)
	if req.Kind == "error" && req.StreamID > 0 {
		_, _ = s.db.ExecContext(r.Context(), `
UPDATE stream_instances SET last_error = ? WHERE stream_id = ? AND server_id = ?`,
			truncate(req.Message, 1000), req.StreamID, req.ServerID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------
// Prometheus metrics
// ---------------------------------------------------------------------------

func promEscape(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return v
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&b, format+"\n", args...)
	}
	line("# HELP xtream_build_info Build information for the Xtream Rebuild API.")
	line("# TYPE xtream_build_info gauge")
	line(`xtream_build_info{version="%s"} 1`, Version)

	var serversTotal, serversOnline int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers`).Scan(&serversTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE last_heartbeat_at IS NOT NULL AND last_heartbeat_at > UTC_TIMESTAMP(6) - INTERVAL 15 SECOND`).Scan(&serversOnline)
	line("# HELP xtream_servers_total Total number of configured servers.")
	line("# TYPE xtream_servers_total gauge")
	line("xtream_servers_total %d", serversTotal)
	line("# HELP xtream_servers_online Number of servers with a recent heartbeat.")
	line("# TYPE xtream_servers_online gauge")
	line("xtream_servers_online %d", serversOnline)

	type streamCountRow struct {
		typ     string
		total   int
		enabled int
	}
	streamCounts := map[string]*streamCountRow{}
	if rows, err := s.db.QueryContext(ctx, `SELECT type, COUNT(*), COALESCE(SUM(enabled), 0) FROM streams GROUP BY type`); err == nil {
		for rows.Next() {
			var c streamCountRow
			if err := rows.Scan(&c.typ, &c.total, &c.enabled); err == nil {
				streamCounts[c.typ] = &c
			}
		}
		rows.Close()
	}
	line("# HELP xtream_streams_total Number of streams by type.")
	line("# TYPE xtream_streams_total gauge")
	line("# HELP xtream_streams_enabled Number of enabled streams by type.")
	line("# TYPE xtream_streams_enabled gauge")
	for _, typ := range []string{"live", "vod", "series"} {
		c := streamCounts[typ]
		if c == nil {
			c = &streamCountRow{typ: typ}
		}
		line(`xtream_streams_total{type="%s"} %d`, typ, c.total)
		line(`xtream_streams_enabled{type="%s"} %d`, typ, c.enabled)
	}

	line("# HELP xtream_stream_instances Number of stream instances by status.")
	line("# TYPE xtream_stream_instances gauge")
	if rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM stream_instances GROUP BY status`); err == nil {
		for rows.Next() {
			var status string
			var n int
			if err := rows.Scan(&status, &n); err == nil {
				line(`xtream_stream_instances{status="%s"} %d`, promEscape(status), n)
			}
		}
		rows.Close()
	}

	var restarts int64
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(restart_count), 0) FROM stream_instances`).Scan(&restarts)
	line("# HELP xtream_stream_restarts_total Total FFmpeg restarts reported by agents.")
	line("# TYPE xtream_stream_restarts_total counter")
	line("xtream_stream_restarts_total %d", restarts)

	var activeSessions, subscribersTotal, subscribersActive int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT session_key) FROM sessions_active WHERE last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`).Scan(&activeSessions)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscribers`).Scan(&subscribersTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscribers WHERE active = 1 AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))`).Scan(&subscribersActive)
	line("# HELP xtream_active_sessions Number of active viewing sessions.")
	line("# TYPE xtream_active_sessions gauge")
	line("xtream_active_sessions %d", activeSessions)
	line("# HELP xtream_subscribers_total Total number of subscribers.")
	line("# TYPE xtream_subscribers_total gauge")
	line("xtream_subscribers_total %d", subscribersTotal)
	line("# HELP xtream_subscribers_active Number of active, non-expired subscribers.")
	line("# TYPE xtream_subscribers_active gauge")
	line("xtream_subscribers_active %d", subscribersActive)

	line("# HELP xtream_auth_failures_total Total legacy authentication failures since start.")
	line("# TYPE xtream_auth_failures_total counter")
	line("xtream_auth_failures_total %d", s.authFailures.Load())
	line("# HELP xtream_anti_share_hits_total Total anti-sharing rejections since start.")
	line("# TYPE xtream_anti_share_hits_total counter")
	line("xtream_anti_share_hits_total %d", s.antiShareHits.Load())
	line("# HELP xtream_flood_blocks_total Total flood-limit rejections since start.")
	line("# TYPE xtream_flood_blocks_total counter")
	line("xtream_flood_blocks_total %d", s.floodBlocks.Load())

	line("# HELP xtream_security_events_total Security events recorded by kind.")
	line("# TYPE xtream_security_events_total counter")
	if rows, err := s.db.QueryContext(ctx, `SELECT kind, COUNT(*) FROM security_events GROUP BY kind ORDER BY kind`); err == nil {
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err == nil {
				line(`xtream_security_events_total{kind="%s"} %d`, promEscape(kind), n)
			}
		}
		rows.Close()
	}

	// Per-server telemetry.
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, host,
       COALESCE(TIMESTAMPDIFF(MICROSECOND, last_heartbeat_at, UTC_TIMESTAMP(6)) / 1000000, -1),
       CASE WHEN last_heartbeat_at IS NOT NULL AND last_heartbeat_at > UTC_TIMESTAMP(6) - INTERVAL 15 SECOND THEN 1 ELSE 0 END,
       cpu_percent, load_avg, mem_percent, net_mbps, active_streams, active_clients
FROM servers ORDER BY id`)
	type serverMetric struct {
		id                           int64
		name, host                   string
		heartbeatAge                 float64
		up                           int
		cpu, load, mem, net          float64
		activeStreams, activeClients int
	}
	var metrics []serverMetric
	if err == nil {
		for rows.Next() {
			var m serverMetric
			if err := rows.Scan(&m.id, &m.name, &m.host, &m.heartbeatAge, &m.up, &m.cpu, &m.load, &m.mem, &m.net, &m.activeStreams, &m.activeClients); err == nil {
				metrics = append(metrics, m)
			}
		}
		rows.Close()
	}
	line("# HELP xtream_server_heartbeat_age_seconds Seconds since the last server heartbeat (-1 if never).")
	line("# TYPE xtream_server_heartbeat_age_seconds gauge")
	for _, m := range metrics {
		line(`xtream_server_heartbeat_age_seconds{server="%s",host="%s"} %.3f`, promEscape(m.name), promEscape(m.host), m.heartbeatAge)
	}
	line("# HELP xtream_server_up Whether the server has a recent heartbeat.")
	line("# TYPE xtream_server_up gauge")
	for _, m := range metrics {
		line(`xtream_server_up{server="%s",host="%s"} %d`, promEscape(m.name), promEscape(m.host), m.up)
	}
	line("# HELP xtream_server_cpu_percent Server CPU usage percent.")
	line("# TYPE xtream_server_cpu_percent gauge")
	for _, m := range metrics {
		line(`xtream_server_cpu_percent{server="%s"} %.2f`, promEscape(m.name), m.cpu)
	}
	line("# HELP xtream_server_load_avg Server load average.")
	line("# TYPE xtream_server_load_avg gauge")
	for _, m := range metrics {
		line(`xtream_server_load_avg{server="%s"} %.2f`, promEscape(m.name), m.load)
	}
	line("# HELP xtream_server_mem_percent Server memory usage percent.")
	line("# TYPE xtream_server_mem_percent gauge")
	for _, m := range metrics {
		line(`xtream_server_mem_percent{server="%s"} %.2f`, promEscape(m.name), m.mem)
	}
	line("# HELP xtream_server_net_mbps Server network throughput in Mbps.")
	line("# TYPE xtream_server_net_mbps gauge")
	for _, m := range metrics {
		line(`xtream_server_net_mbps{server="%s"} %.2f`, promEscape(m.name), m.net)
	}
	line("# HELP xtream_server_active_streams Streams running on the server.")
	line("# TYPE xtream_server_active_streams gauge")
	for _, m := range metrics {
		line(`xtream_server_active_streams{server="%s"} %d`, promEscape(m.name), m.activeStreams)
	}
	line("# HELP xtream_server_active_clients Viewing clients assigned to the server.")
	line("# TYPE xtream_server_active_clients gauge")
	for _, m := range metrics {
		line(`xtream_server_active_clients{server="%s"} %d`, promEscape(m.name), m.activeClients)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

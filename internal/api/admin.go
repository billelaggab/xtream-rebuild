package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xtream-rebuild/internal/auth"
	"xtream-rebuild/internal/domain"
)

func (s *Server) audit(r *http.Request, action, entity string, entityID int64, details any) {
	var staffID any
	if info := currentAuth(r); info != nil {
		staffID = info.StaffID
	}
	var detailsJSON any
	if details != nil {
		if b, err := json.Marshal(details); err == nil {
			detailsJSON = string(b)
		}
	}
	if _, err := s.db.ExecContext(r.Context(), `
INSERT INTO audit_logs (staff_id, action, entity, entity_id, details) VALUES (?, ?, ?, ?, ?)`,
		staffID, action, entity, entityID, detailsJSON); err != nil {
		log.Printf("audit log error: %v", err)
	}
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// ---------------------------------------------------------------------------
// Dashboard & sessions
// ---------------------------------------------------------------------------

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var streams, subscribers, serversOnline, activeSessions int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM streams`).Scan(&streams)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscribers`).Scan(&subscribers)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE last_heartbeat_at IS NOT NULL AND last_heartbeat_at > UTC_TIMESTAMP(6) - INTERVAL 15 SECOND`).Scan(&serversOnline)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT session_key) FROM sessions_active WHERE last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`).Scan(&activeSessions)

	writeData(w, http.StatusOK, map[string]int{
		"streams":         streams,
		"subscribers":     subscribers,
		"servers_online":  serversOnline,
		"active_sessions": activeSessions,
	})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
SELECT sa.id, sa.subscriber_id, sub.username, sa.stream_id, st.name,
       sa.client_ip, sa.user_agent, sa.container, sa.started_at, sa.last_seen_at
FROM sessions_active sa
JOIN subscribers sub ON sub.id = sa.subscriber_id
LEFT JOIN streams st ON st.id = sa.stream_id
WHERE sa.last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND
ORDER BY sa.last_seen_at DESC LIMIT 200`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load sessions")
		return
	}
	defer rows.Close()

	sessions := make([]domain.Session, 0)
	for rows.Next() {
		var item domain.Session
		if err := rows.Scan(&item.ID, &item.SubscriberID, &item.Username, &item.StreamID, &item.StreamName,
			&item.ClientIP, &item.UserAgent, &item.Container, &item.StartedAt, &item.LastSeenAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read sessions")
			return
		}
		sessions = append(sessions, item)
	}
	writeData(w, http.StatusOK, sessions)
}

// ---------------------------------------------------------------------------
// Servers
// ---------------------------------------------------------------------------

const serverSelect = `
SELECT id, name, host, http_port, https_port, rtmp_port, is_main,
       CASE WHEN last_heartbeat_at IS NOT NULL AND last_heartbeat_at > UTC_TIMESTAMP(6) - INTERVAL 15 SECOND
            THEN 'online' WHEN last_heartbeat_at IS NULL THEN status ELSE 'offline' END AS effective_status,
       cpu_percent, load_avg, mem_percent, net_mbps, active_streams, active_clients,
       agent_version, max_streams, weight, last_heartbeat_at, created_at, updated_at
FROM servers`

func scanServer(sc interface{ Scan(...any) error }) (domain.Server, error) {
	var srv domain.Server
	err := sc.Scan(&srv.ID, &srv.Name, &srv.Host, &srv.HTTPPort, &srv.HTTPSPort, &srv.RTMPPort,
		&srv.IsMain, &srv.Status, &srv.CPUPercent, &srv.LoadAvg, &srv.MemPercent, &srv.NetMbps,
		&srv.ActiveStreams, &srv.ActiveClients, &srv.AgentVersion, &srv.MaxStreams, &srv.Weight,
		&srv.LastHeartbeatAt, &srv.CreatedAt, &srv.UpdatedAt)
	return srv, err
}

func (s *Server) getServer(ctx context.Context, id int64) (domain.Server, error) {
	return scanServer(s.db.QueryRowContext(ctx, serverSelect+` WHERE id = ?`, id))
}

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), serverSelect+` ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load servers")
		return
	}
	defer rows.Close()
	servers := make([]domain.Server, 0)
	for rows.Next() {
		srv, err := scanServer(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read servers")
			return
		}
		servers = append(servers, srv)
	}
	writeData(w, http.StatusOK, servers)
}

type serverReq struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	HTTPPort  int    `json:"http_port"`
	HTTPSPort int    `json:"https_port"`
	RTMPPort  int    `json:"rtmp_port"`
	IsMain    bool   `json:"is_main"`
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	var req serverReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Host = strings.TrimSpace(req.Host)
	if req.Name == "" || req.Host == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and host are required")
		return
	}
	if req.HTTPPort == 0 {
		req.HTTPPort = 8080
	}
	if req.HTTPSPort == 0 {
		req.HTTPSPort = 8443
	}
	if req.RTMPPort == 0 {
		req.RTMPPort = 8880
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if req.IsMain {
		if _, err := tx.ExecContext(r.Context(), `UPDATE servers SET is_main = 0`); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update servers")
			return
		}
	}
	res, err := tx.ExecContext(r.Context(), `
INSERT INTO servers (name, host, http_port, https_port, rtmp_port, is_main, status)
VALUES (?, ?, ?, ?, ?, ?, 'pending')`,
		req.Name, req.Host, req.HTTPPort, req.HTTPSPort, req.RTMPPort, req.IsMain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create server")
		return
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit server")
		return
	}
	s.audit(r, "server.create", "server", id, req)
	srv, err := s.getServer(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "server created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, srv)
}

type serverUpdateReq struct {
	Name       *string `json:"name"`
	Host       *string `json:"host"`
	HTTPPort   *int    `json:"http_port"`
	HTTPSPort  *int    `json:"https_port"`
	RTMPPort   *int    `json:"rtmp_port"`
	IsMain     *bool   `json:"is_main"`
	MaxStreams *int    `json:"max_streams"`
	Weight     *int    `json:"weight"`
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid server id")
		return
	}
	existing, err := s.getServer(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load server")
		return
	}
	var req serverUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Host != nil {
		existing.Host = strings.TrimSpace(*req.Host)
	}
	if req.HTTPPort != nil {
		existing.HTTPPort = *req.HTTPPort
	}
	if req.HTTPSPort != nil {
		existing.HTTPSPort = *req.HTTPSPort
	}
	if req.RTMPPort != nil {
		existing.RTMPPort = *req.RTMPPort
	}
	if req.IsMain != nil {
		existing.IsMain = *req.IsMain
	}
	if req.MaxStreams != nil {
		if *req.MaxStreams < 0 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "max_streams cannot be negative")
			return
		}
		existing.MaxStreams = *req.MaxStreams
	}
	if req.Weight != nil {
		if *req.Weight < 1 || *req.Weight > 100 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "weight must be between 1 and 100")
			return
		}
		existing.Weight = *req.Weight
	}
	if existing.Name == "" || existing.Host == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and host are required")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if existing.IsMain {
		if _, err := tx.ExecContext(r.Context(), `UPDATE servers SET is_main = 0 WHERE id <> ?`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update servers")
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(), `
UPDATE servers SET name = ?, host = ?, http_port = ?, https_port = ?, rtmp_port = ?, is_main = ?, max_streams = ?, weight = ? WHERE id = ?`,
		existing.Name, existing.Host, existing.HTTPPort, existing.HTTPSPort, existing.RTMPPort, existing.IsMain,
		existing.MaxStreams, existing.Weight, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update server")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit server")
		return
	}
	s.audit(r, "server.update", "server", id, req)
	updated, _ := s.getServer(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid server id")
		return
	}
	var isMain bool
	err = s.db.QueryRowContext(r.Context(), `SELECT is_main FROM servers WHERE id = ?`, id).Scan(&isMain)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load server")
		return
	}
	if isMain {
		writeError(w, http.StatusConflict, "main_server", "cannot delete the main server")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM servers WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete server")
		return
	}
	s.audit(r, "server.delete", "server", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Categories
// ---------------------------------------------------------------------------

var validContentTypes = map[string]bool{"live": true, "vod": true, "series": true, "radio": true}

func scanCategory(sc interface{ Scan(...any) error }) (domain.Category, error) {
	var c domain.Category
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &c.ParentID, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func (s *Server) getCategory(ctx context.Context, id int64) (domain.Category, error) {
	return scanCategory(s.db.QueryRowContext(ctx, `
SELECT id, name, type, parent_id, sort_order, created_at, updated_at FROM categories WHERE id = ?`, id))
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	contentType := r.URL.Query().Get("type")
	var (
		rows *sql.Rows
		err  error
	)
	if contentType != "" {
		rows, err = s.db.QueryContext(r.Context(), `
SELECT id, name, type, parent_id, sort_order, created_at, updated_at
FROM categories WHERE type = ? ORDER BY sort_order, name`, contentType)
	} else {
		rows, err = s.db.QueryContext(r.Context(), `
SELECT id, name, type, parent_id, sort_order, created_at, updated_at
FROM categories ORDER BY type, sort_order, name`)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load categories")
		return
	}
	defer rows.Close()
	categories := make([]domain.Category, 0)
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read categories")
			return
		}
		categories = append(categories, c)
	}
	writeData(w, http.StatusOK, categories)
}

type categoryReq struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	ParentID  *int64 `json:"parent_id"`
	SortOrder int    `json:"sort_order"`
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var req categoryReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Type == "" {
		req.Type = "live"
	}
	if req.Name == "" || !validContentTypes[req.Type] {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "valid name and type (live|vod|series) are required")
		return
	}
	if req.ParentID != nil {
		var exists int
		if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM categories WHERE id = ?`, *req.ParentID).Scan(&exists); err != nil || exists == 0 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "parent category not found")
			return
		}
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO categories (name, type, parent_id, sort_order) VALUES (?, ?, ?, ?)`,
		req.Name, req.Type, req.ParentID, req.SortOrder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create category")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "category.create", "category", id, req)
	c, err := s.getCategory(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "category created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, c)
}

type categoryUpdateReq struct {
	Name      *string `json:"name"`
	Type      *string `json:"type"`
	ParentID  *int64  `json:"parent_id"`
	SortOrder *int    `json:"sort_order"`
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid category id")
		return
	}
	existing, err := s.getCategory(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "category not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load category")
		return
	}
	var req categoryUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Type != nil {
		existing.Type = *req.Type
	}
	if req.ParentID != nil {
		existing.ParentID = req.ParentID
	}
	if req.SortOrder != nil {
		existing.SortOrder = *req.SortOrder
	}
	if existing.Name == "" || !validContentTypes[existing.Type] {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "valid name and type are required")
		return
	}
	if existing.ParentID != nil {
		if *existing.ParentID == id {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "category cannot be its own parent")
			return
		}
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE categories SET name = ?, type = ?, parent_id = ?, sort_order = ? WHERE id = ?`,
		existing.Name, existing.Type, existing.ParentID, existing.SortOrder, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update category")
		return
	}
	s.audit(r, "category.update", "category", id, req)
	updated, _ := s.getCategory(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid category id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM categories WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete category")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "category not found")
		return
	}
	s.audit(r, "category.delete", "category", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Streams
// ---------------------------------------------------------------------------

const streamSelect = `
SELECT st.id, st.name, st.type, st.category_id, c.name, st.source_url, st.logo_url,
       st.epg_channel_id, st.enabled, COALESCE(si.status, 'stopped'), si.pid, si.last_error,
       st.created_at, st.updated_at,
       st.server_id, srv.name, st.transcode_profile_id, tp.name,
       st.on_demand, st.tv_archive, st.tv_archive_duration
FROM streams st
LEFT JOIN categories c ON c.id = st.category_id
LEFT JOIN servers srv ON srv.id = st.server_id
LEFT JOIN transcoding_profiles tp ON tp.id = st.transcode_profile_id
LEFT JOIN stream_instances si ON si.id = (
  SELECT x.id FROM stream_instances x WHERE x.stream_id = st.id ORDER BY x.updated_at DESC, x.id DESC LIMIT 1
)`

func scanStream(sc interface{ Scan(...any) error }) (domain.Stream, error) {
	var st domain.Stream
	err := sc.Scan(&st.ID, &st.Name, &st.Type, &st.CategoryID, &st.CategoryName, &st.SourceURL,
		&st.LogoURL, &st.EpgChannelID, &st.Enabled, &st.Status, &st.PID, &st.LastError,
		&st.CreatedAt, &st.UpdatedAt,
		&st.ServerID, &st.ServerName, &st.TranscodeProfile, &st.TranscodeName,
		&st.OnDemand, &st.TVArchive, &st.TVArchiveDays)
	return st, err
}

func (s *Server) getStream(ctx context.Context, id int64) (domain.Stream, error) {
	return scanStream(s.db.QueryRowContext(ctx, streamSelect+` WHERE st.id = ?`, id))
}

func (s *Server) handleListStreams(w http.ResponseWriter, r *http.Request) {
	contentType := r.URL.Query().Get("type")
	var (
		rows *sql.Rows
		err  error
	)
	if contentType != "" {
		rows, err = s.db.QueryContext(r.Context(), streamSelect+` WHERE st.type = ? ORDER BY st.id DESC`, contentType)
	} else {
		rows, err = s.db.QueryContext(r.Context(), streamSelect+` ORDER BY st.id DESC`)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load streams")
		return
	}
	defer rows.Close()
	streams := make([]domain.Stream, 0)
	for rows.Next() {
		st, err := scanStream(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read streams")
			return
		}
		streams = append(streams, st)
	}
	writeData(w, http.StatusOK, streams)
}

func (s *Server) handleGetStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid stream id")
		return
	}
	st, err := s.getStream(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "stream not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load stream")
		return
	}
	writeData(w, http.StatusOK, st)
}

type streamReq struct {
	Name               string  `json:"name"`
	Type               string  `json:"type"`
	CategoryID         *int64  `json:"category_id"`
	SourceURL          string  `json:"source_url"`
	LogoURL            *string `json:"logo_url"`
	EpgChannelID       *string `json:"epg_channel_id"`
	Enabled            *bool   `json:"enabled"`
	ServerID           *int64  `json:"server_id"`
	TranscodeProfileID *int64  `json:"transcode_profile_id"`
	OnDemand           bool    `json:"on_demand"`
	TVArchive          bool    `json:"tv_archive"`
	TVArchiveDuration  int     `json:"tv_archive_duration"`
}

func (s *Server) validateStreamRefs(ctx context.Context, serverID, profileID *int64) bool {
	if serverID != nil && *serverID > 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE id = ?`, *serverID).Scan(&exists); err != nil || exists == 0 {
			return false
		}
	}
	if profileID != nil && *profileID > 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transcoding_profiles WHERE id = ?`, *profileID).Scan(&exists); err != nil || exists == 0 {
			return false
		}
	}
	return true
}

func (s *Server) handleCreateStream(w http.ResponseWriter, r *http.Request) {
	var req streamReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.Type == "" {
		req.Type = "live"
	}
	if req.Name == "" || req.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and source_url are required")
		return
	}
	if !validStreamTypes[req.Type] {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "type must be live, vod or radio (series are managed under /api/v1/series)")
		return
	}
	if !s.validateContentSourceURL(req.Type, req.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage(req.Type))
		return
	}
	if !s.validateCategoryType(r.Context(), req.CategoryID, req.Type) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must match the stream type")
		return
	}
	if !s.validateStreamRefs(r.Context(), req.ServerID, req.TranscodeProfileID) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "server or transcoding profile not found")
		return
	}
	if req.TVArchive && req.TVArchiveDuration <= 0 {
		req.TVArchiveDuration = 1
	}
	if req.TVArchiveDuration < 0 || req.TVArchiveDuration > 30 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "tv_archive_duration must be between 0 and 30 days")
		return
	}
	enabled := false
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(r.Context(), `
INSERT INTO streams (name, type, category_id, server_id, transcode_profile_id, on_demand, tv_archive, tv_archive_duration, source_url, logo_url, epg_channel_id, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Name, req.Type, req.CategoryID, req.ServerID, req.TranscodeProfileID, req.OnDemand, req.TVArchive, req.TVArchiveDuration,
		req.SourceURL, req.LogoURL, req.EpgChannelID, enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create stream")
		return
	}
	id, _ := res.LastInsertId()
	if req.Type == "vod" {
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO vod_details (stream_id, container_extension, added_at) VALUES (?, 'mp4', UTC_TIMESTAMP(6))`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not create vod details")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit stream")
		return
	}
	s.audit(r, "stream.create", "stream", id, req)
	st, err := s.getStream(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "stream created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, st)
}

type streamUpdateReq struct {
	Name               *string `json:"name"`
	Type               *string `json:"type"`
	CategoryID         *int64  `json:"category_id"`
	SourceURL          *string `json:"source_url"`
	LogoURL            *string `json:"logo_url"`
	EpgChannelID       *string `json:"epg_channel_id"`
	Enabled            *bool   `json:"enabled"`
	ServerID           *int64  `json:"server_id"`
	ClearServer        bool    `json:"clear_server"`
	TranscodeProfileID *int64  `json:"transcode_profile_id"`
	ClearProfile       bool    `json:"clear_profile"`
	OnDemand           *bool   `json:"on_demand"`
	TVArchive          *bool   `json:"tv_archive"`
	TVArchiveDuration  *int    `json:"tv_archive_duration"`
}

func (s *Server) handleUpdateStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid stream id")
		return
	}
	existing, err := s.getStream(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "stream not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load stream")
		return
	}
	var req streamUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Type != nil {
		existing.Type = *req.Type
	}
	if req.SourceURL != nil {
		existing.SourceURL = strings.TrimSpace(*req.SourceURL)
	}
	if req.LogoURL != nil {
		existing.LogoURL = req.LogoURL
	}
	if req.EpgChannelID != nil {
		existing.EpgChannelID = req.EpgChannelID
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.CategoryID != nil {
		existing.CategoryID = req.CategoryID
	}
	if req.ClearServer {
		existing.ServerID = nil
	} else if req.ServerID != nil {
		existing.ServerID = req.ServerID
	}
	if req.ClearProfile {
		existing.TranscodeProfile = nil
	} else if req.TranscodeProfileID != nil {
		existing.TranscodeProfile = req.TranscodeProfileID
	}
	if req.OnDemand != nil {
		existing.OnDemand = *req.OnDemand
	}
	if req.TVArchive != nil {
		existing.TVArchive = *req.TVArchive
	}
	if req.TVArchiveDuration != nil {
		existing.TVArchiveDays = *req.TVArchiveDuration
	}
	if existing.TVArchive && existing.TVArchiveDays <= 0 {
		existing.TVArchiveDays = 1
	}
	if existing.TVArchiveDays < 0 || existing.TVArchiveDays > 30 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "tv_archive_duration must be between 0 and 30 days")
		return
	}
	if existing.Name == "" || existing.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and source_url are required")
		return
	}
	if !validStreamTypes[existing.Type] {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "type must be live, vod or radio (series are managed under /api/v1/series)")
		return
	}
	if !s.validateContentSourceURL(existing.Type, existing.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage(existing.Type))
		return
	}
	if !s.validateCategoryType(r.Context(), existing.CategoryID, existing.Type) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must match the stream type")
		return
	}
	if !s.validateStreamRefs(r.Context(), existing.ServerID, existing.TranscodeProfile) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "server or transcoding profile not found")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `
UPDATE streams SET name = ?, type = ?, category_id = ?, server_id = ?, transcode_profile_id = ?,
  on_demand = ?, tv_archive = ?, tv_archive_duration = ?, source_url = ?, logo_url = ?, epg_channel_id = ?, enabled = ?
WHERE id = ?`,
		existing.Name, existing.Type, existing.CategoryID, existing.ServerID, existing.TranscodeProfile,
		existing.OnDemand, existing.TVArchive, existing.TVArchiveDays, existing.SourceURL, existing.LogoURL,
		existing.EpgChannelID, existing.Enabled, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update stream")
		return
	}
	if existing.Type == "vod" {
		if _, err := tx.ExecContext(r.Context(), `
INSERT IGNORE INTO vod_details (stream_id, container_extension, added_at) VALUES (?, 'mp4', UTC_TIMESTAMP(6))`, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not ensure vod details")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit stream")
		return
	}
	s.audit(r, "stream.update", "stream", id, req)
	updated, _ := s.getStream(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid stream id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM streams WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete stream")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "stream not found")
		return
	}
	s.audit(r, "stream.delete", "stream", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) setStreamEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid stream id")
		return
	}
	st, err := s.getStream(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "stream not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load stream")
		return
	}
	if st.Type != "live" {
		writeError(w, http.StatusUnprocessableEntity, "not_live", "only live streams can be started or stopped in this phase")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE streams SET enabled = ? WHERE id = ?`, enabled, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update stream state")
		return
	}
	action := "stream.stop"
	if enabled {
		action = "stream.start"
	}
	s.audit(r, action, "stream", id, nil)
	updated, _ := s.getStream(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleStartStream(w http.ResponseWriter, r *http.Request) {
	s.setStreamEnabled(w, r, true)
}

func (s *Server) handleStopStream(w http.ResponseWriter, r *http.Request) {
	s.setStreamEnabled(w, r, false)
}

// ---------------------------------------------------------------------------
// Bouquets
// ---------------------------------------------------------------------------

func (s *Server) listBouquetItems(ctx context.Context, bouquetID int64) ([]domain.StreamLite, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT st.id, st.name, st.type, st.enabled
FROM bouquet_items bi JOIN streams st ON st.id = bi.stream_id
WHERE bi.bouquet_id = ? ORDER BY st.name`, bouquetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.StreamLite, 0)
	for rows.Next() {
		var item domain.StreamLite
		if err := rows.Scan(&item.ID, &item.Name, &item.Type, &item.Enabled); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Server) listBouquetSeries(ctx context.Context, bouquetID int64) ([]domain.SeriesLite, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT se.id, se.name, se.enabled
FROM bouquet_series bs JOIN series se ON se.id = bs.series_id
WHERE bs.bouquet_id = ? ORDER BY se.name`, bouquetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.SeriesLite, 0)
	for rows.Next() {
		var item domain.SeriesLite
		if err := rows.Scan(&item.ID, &item.Name, &item.Enabled); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Server) getBouquet(ctx context.Context, id int64) (domain.Bouquet, error) {
	var b domain.Bouquet
	err := s.db.QueryRowContext(ctx, `SELECT id, name, created_at, updated_at FROM bouquets WHERE id = ?`, id).
		Scan(&b.ID, &b.Name, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return b, err
	}
	items, err := s.listBouquetItems(ctx, id)
	if err != nil {
		return b, err
	}
	b.Items = items
	series, err := s.listBouquetSeries(ctx, id)
	if err != nil {
		return b, err
	}
	b.Series = series
	return b, nil
}

func (s *Server) handleListBouquets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id, name, created_at, updated_at FROM bouquets ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load bouquets")
		return
	}
	bouquets := make([]domain.Bouquet, 0)
	for rows.Next() {
		var b domain.Bouquet
		if err := rows.Scan(&b.ID, &b.Name, &b.CreatedAt, &b.UpdatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not read bouquets")
			return
		}
		bouquets = append(bouquets, b)
	}
	rows.Close()
	for i := range bouquets {
		items, err := s.listBouquetItems(r.Context(), bouquets[i].ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load bouquet items")
			return
		}
		bouquets[i].Items = items
		series, err := s.listBouquetSeries(r.Context(), bouquets[i].ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load bouquet series")
			return
		}
		bouquets[i].Series = series
	}
	writeData(w, http.StatusOK, bouquets)
}

type bouquetReq struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateBouquet(w http.ResponseWriter, r *http.Request) {
	var req bouquetReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO bouquets (name) VALUES (?)`, req.Name)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not create bouquet (name must be unique)")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "bouquet.create", "bouquet", id, req)
	b, _ := s.getBouquet(r.Context(), id)
	writeData(w, http.StatusCreated, b)
}

func (s *Server) handleUpdateBouquet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	var req bouquetReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `UPDATE bouquets SET name = ? WHERE id = ?`, req.Name, id)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not update bouquet (name must be unique)")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Could be unchanged name; verify existence.
		if _, err := s.getBouquet(r.Context(), id); errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "bouquet not found")
			return
		}
	}
	s.audit(r, "bouquet.update", "bouquet", id, req)
	b, _ := s.getBouquet(r.Context(), id)
	writeData(w, http.StatusOK, b)
}

func (s *Server) handleDeleteBouquet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM bouquets WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete bouquet")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "bouquet not found")
		return
	}
	s.audit(r, "bouquet.delete", "bouquet", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type bouquetItemReq struct {
	StreamID int64 `json:"stream_id"`
}

func (s *Server) handleAddBouquetItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	var req bouquetItemReq
	if err := decodeJSON(r, &req); err != nil || req.StreamID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "stream_id is required")
		return
	}
	if _, err := s.getBouquet(r.Context(), id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "bouquet not found")
		return
	}
	if _, err := s.getStream(r.Context(), req.StreamID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "stream not found")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT IGNORE INTO bouquet_items (bouquet_id, stream_id) VALUES (?, ?)`, id, req.StreamID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not add stream to bouquet")
		return
	}
	s.audit(r, "bouquet.item.add", "bouquet", id, req)
	b, _ := s.getBouquet(r.Context(), id)
	writeData(w, http.StatusOK, b)
}

func (s *Server) handleRemoveBouquetItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	streamID, err := strconv.ParseInt(r.PathValue("streamID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid stream id")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM bouquet_items WHERE bouquet_id = ? AND stream_id = ?`, id, streamID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not remove stream from bouquet")
		return
	}
	s.audit(r, "bouquet.item.remove", "bouquet", id, map[string]int64{"stream_id": streamID})
	b, err := s.getBouquet(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "bouquet not found")
		return
	}
	writeData(w, http.StatusOK, b)
}

// ---------------------------------------------------------------------------
// Packages
// ---------------------------------------------------------------------------

func (s *Server) listPackageBouquets(ctx context.Context, packageID int64) ([]domain.BouquetLite, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT b.id, b.name FROM package_bouquets pb JOIN bouquets b ON b.id = pb.bouquet_id
WHERE pb.package_id = ? ORDER BY b.name`, packageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.BouquetLite, 0)
	for rows.Next() {
		var b domain.BouquetLite
		if err := rows.Scan(&b.ID, &b.Name); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Server) getPackage(ctx context.Context, id int64) (domain.Package, error) {
	var p domain.Package
	err := s.db.QueryRowContext(ctx, `
SELECT id, name, max_connections, duration_days, is_trial, created_at, updated_at FROM packages WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.MaxConnections, &p.DurationDays, &p.IsTrial, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return p, err
	}
	bouquets, err := s.listPackageBouquets(ctx, id)
	if err != nil {
		return p, err
	}
	p.Bouquets = bouquets
	return p, nil
}

func (s *Server) handleListPackages(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
SELECT id, name, max_connections, duration_days, is_trial, created_at, updated_at FROM packages ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load packages")
		return
	}
	packages := make([]domain.Package, 0)
	for rows.Next() {
		var p domain.Package
		if err := rows.Scan(&p.ID, &p.Name, &p.MaxConnections, &p.DurationDays, &p.IsTrial, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not read packages")
			return
		}
		packages = append(packages, p)
	}
	rows.Close()
	for i := range packages {
		bouquets, err := s.listPackageBouquets(r.Context(), packages[i].ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load package bouquets")
			return
		}
		packages[i].Bouquets = bouquets
	}
	writeData(w, http.StatusOK, packages)
}

type packageReq struct {
	Name           string `json:"name"`
	MaxConnections int    `json:"max_connections"`
	DurationDays   int    `json:"duration_days"`
	IsTrial        bool   `json:"is_trial"`
}

func (s *Server) handleCreatePackage(w http.ResponseWriter, r *http.Request) {
	var req packageReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if req.MaxConnections <= 0 {
		req.MaxConnections = 1
	}
	if req.DurationDays <= 0 {
		req.DurationDays = 30
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO packages (name, max_connections, duration_days, is_trial) VALUES (?, ?, ?, ?)`,
		req.Name, req.MaxConnections, req.DurationDays, req.IsTrial)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not create package (name must be unique)")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "package.create", "package", id, req)
	p, _ := s.getPackage(r.Context(), id)
	writeData(w, http.StatusCreated, p)
}

type packageUpdateReq struct {
	Name           *string `json:"name"`
	MaxConnections *int    `json:"max_connections"`
	DurationDays   *int    `json:"duration_days"`
	IsTrial        *bool   `json:"is_trial"`
}

func (s *Server) handleUpdatePackage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}
	existing, err := s.getPackage(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "package not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load package")
		return
	}
	var req packageUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.MaxConnections != nil {
		existing.MaxConnections = *req.MaxConnections
	}
	if req.DurationDays != nil {
		existing.DurationDays = *req.DurationDays
	}
	if req.IsTrial != nil {
		existing.IsTrial = *req.IsTrial
	}
	if existing.Name == "" || existing.MaxConnections <= 0 || existing.DurationDays <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "valid name, max_connections and duration_days are required")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE packages SET name = ?, max_connections = ?, duration_days = ?, is_trial = ? WHERE id = ?`,
		existing.Name, existing.MaxConnections, existing.DurationDays, existing.IsTrial, id); err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not update package")
		return
	}
	s.audit(r, "package.update", "package", id, req)
	updated, _ := s.getPackage(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePackage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM packages WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete package")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "package not found")
		return
	}
	s.audit(r, "package.delete", "package", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type linkReq struct {
	BouquetID int64 `json:"bouquet_id"`
}

func (s *Server) handleAddPackageBouquet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}
	var req linkReq
	if err := decodeJSON(r, &req); err != nil || req.BouquetID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "bouquet_id is required")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT IGNORE INTO package_bouquets (package_id, bouquet_id) VALUES (?, ?)`, id, req.BouquetID); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "package or bouquet not found")
		return
	}
	s.audit(r, "package.bouquet.add", "package", id, req)
	p, err := s.getPackage(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "package not found")
		return
	}
	writeData(w, http.StatusOK, p)
}

func (s *Server) handleRemovePackageBouquet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid package id")
		return
	}
	bouquetID, err := strconv.ParseInt(r.PathValue("bouquetID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM package_bouquets WHERE package_id = ? AND bouquet_id = ?`, id, bouquetID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not remove bouquet from package")
		return
	}
	s.audit(r, "package.bouquet.remove", "package", id, map[string]int64{"bouquet_id": bouquetID})
	p, err := s.getPackage(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "package not found")
		return
	}
	writeData(w, http.StatusOK, p)
}

// ---------------------------------------------------------------------------
// Subscribers
// ---------------------------------------------------------------------------

const subscriberSelect = `
SELECT s.id, s.username, s.package_id, p.name, s.reseller_id, r.username, s.expires_at, s.max_connections, s.active,
       s.play_token, s.notes, s.created_at, s.updated_at
FROM subscribers s
LEFT JOIN packages p ON p.id = s.package_id
LEFT JOIN staff_accounts r ON r.id = s.reseller_id`

func scanSubscriber(sc interface{ Scan(...any) error }) (domain.Subscriber, error) {
	var sub domain.Subscriber
	err := sc.Scan(&sub.ID, &sub.Username, &sub.PackageID, &sub.PackageName, &sub.ResellerID, &sub.ResellerName,
		&sub.ExpiresAt, &sub.MaxConnections, &sub.Active, &sub.PlayToken, &sub.Notes, &sub.CreatedAt, &sub.UpdatedAt)
	return sub, err
}

func (s *Server) getSubscriber(ctx context.Context, id int64) (domain.Subscriber, error) {
	return scanSubscriber(s.db.QueryRowContext(ctx, subscriberSelect+` WHERE s.id = ?`, id))
}

func (s *Server) handleListSubscribers(w http.ResponseWriter, r *http.Request) {
	query := subscriberSelect + ` WHERE 1 = 1`
	args := []any{}
	if info := currentAuth(r); isReseller(info) {
		query += ` AND s.reseller_id = ?`
		args = append(args, info.StaffID)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		query += ` AND s.username LIKE ?`
		args = append(args, "%"+q+"%")
	}
	query += ` ORDER BY s.id DESC`
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load subscribers")
		return
	}
	defer rows.Close()
	subs := make([]domain.Subscriber, 0)
	for rows.Next() {
		sub, err := scanSubscriber(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read subscribers")
			return
		}
		subs = append(subs, sub)
	}
	writeData(w, http.StatusOK, subs)
}

type subscriberCreateReq struct {
	Username       string  `json:"username"`
	Password       string  `json:"password"`
	PackageID      *int64  `json:"package_id"`
	ResellerID     *int64  `json:"reseller_id"`
	ExpiresAt      *string `json:"expires_at"`
	MaxConnections *int    `json:"max_connections"`
	Active         *bool   `json:"active"`
	Notes          string  `json:"notes"`
}

func parseDateTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	layouts := []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid datetime %q (use RFC3339 or YYYY-MM-DD)", value)
}

func (s *Server) handleCreateSubscriber(w http.ResponseWriter, r *http.Request) {
	var req subscriberCreateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "username is required")
		return
	}
	if info := currentAuth(r); isReseller(info) {
		req.ResellerID = &info.StaffID
		if req.PackageID != nil {
			var allowed int
			if err := s.db.QueryRowContext(r.Context(), `
SELECT COUNT(*) FROM reseller_packages WHERE reseller_id = ? AND package_id = ?`, info.StaffID, *req.PackageID).Scan(&allowed); err != nil || allowed == 0 {
				writeError(w, http.StatusForbidden, "forbidden", "package is not assigned to this reseller")
				return
			}
		}
	}

	generated := ""
	password := req.Password
	if password == "" {
		var err error
		generated, err = auth.RandomPassword(14)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not generate password")
			return
		}
		password = generated
	} else if len(password) < 4 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "password must be at least 4 characters")
		return
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != "" {
		t, err := parseDateTime(*req.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
			return
		}
		expiresAt = &t
	} else if req.PackageID != nil {
		var days int
		err := s.db.QueryRowContext(r.Context(), `SELECT duration_days FROM packages WHERE id = ?`, *req.PackageID).Scan(&days)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "package not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load package")
			return
		}
		if days > 0 {
			t := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
			expiresAt = &t
		}
	} else if req.ExpiresAt != nil {
		// explicit empty expiry with no package => no expiry
	}

	maxConnections := 1
	if req.MaxConnections != nil && *req.MaxConnections > 0 {
		maxConnections = *req.MaxConnections
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not hash password")
		return
	}
	playToken, err := auth.NewToken(16)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not generate play token")
		return
	}
	var notes *string
	if strings.TrimSpace(req.Notes) != "" {
		notes = &req.Notes
	}

	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO subscribers (username, password_hash, package_id, reseller_id, expires_at, max_connections, active, play_token, notes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Username, passwordHash, req.PackageID, req.ResellerID, expiresAt, maxConnections, active, playToken, notes)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not create subscriber (username must be unique)")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "subscriber.create", "subscriber", id, map[string]any{"username": req.Username, "package_id": req.PackageID})
	sub, _ := s.getSubscriber(r.Context(), id)
	data := map[string]any{"subscriber": sub}
	if generated != "" {
		data["generated_password"] = generated
	}
	writeData(w, http.StatusCreated, data)
}

type subscriberUpdateReq struct {
	Username       *string `json:"username"`
	Password       *string `json:"password"`
	PackageID      *int64  `json:"package_id"`
	ResellerID     *int64  `json:"reseller_id"`
	ExpiresAt      *string `json:"expires_at"`
	MaxConnections *int    `json:"max_connections"`
	Active         *bool   `json:"active"`
	Notes          *string `json:"notes"`
}

func subscriberOwnedBy(r *http.Request, sub domain.Subscriber) bool {
	info := currentAuth(r)
	if !isReseller(info) {
		return true
	}
	return sub.ResellerID != nil && *sub.ResellerID == info.StaffID
}

func (s *Server) handleUpdateSubscriber(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid subscriber id")
		return
	}
	existing, err := s.getSubscriber(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "subscriber not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load subscriber")
		return
	}
	if !subscriberOwnedBy(r, existing) {
		writeError(w, http.StatusForbidden, "forbidden", "subscriber is not yours")
		return
	}
	var existingHash string
	if err := s.db.QueryRowContext(r.Context(), `SELECT password_hash FROM subscribers WHERE id = ?`, id).Scan(&existingHash); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load subscriber")
		return
	}

	var req subscriberUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Username != nil {
		existing.Username = strings.TrimSpace(*req.Username)
	}
	if req.PackageID != nil {
		if info := currentAuth(r); isReseller(info) {
			var allowed int
			if err := s.db.QueryRowContext(r.Context(), `
SELECT COUNT(*) FROM reseller_packages WHERE reseller_id = ? AND package_id = ?`, info.StaffID, *req.PackageID).Scan(&allowed); err != nil || allowed == 0 {
				writeError(w, http.StatusForbidden, "forbidden", "package is not assigned to this reseller")
				return
			}
		}
		existing.PackageID = req.PackageID
	}
	if req.ResellerID != nil && !isReseller(currentAuth(r)) {
		existing.ResellerID = req.ResellerID
	}
	if req.ExpiresAt != nil {
		if strings.TrimSpace(*req.ExpiresAt) == "" {
			existing.ExpiresAt = nil
		} else {
			t, err := parseDateTime(*req.ExpiresAt)
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
				return
			}
			existing.ExpiresAt = &t
		}
	}
	if req.MaxConnections != nil {
		existing.MaxConnections = *req.MaxConnections
	}
	if req.Active != nil {
		existing.Active = *req.Active
	}
	if req.Notes != nil {
		existing.Notes = req.Notes
	}
	if existing.Username == "" || existing.MaxConnections <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "valid username and max_connections are required")
		return
	}

	passwordHash := existingHash
	if req.Password != nil && *req.Password != "" {
		if len(*req.Password) < 4 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "password must be at least 4 characters")
			return
		}
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not hash password")
			return
		}
		passwordHash = hash
	}

	if _, err := s.db.ExecContext(r.Context(), `
UPDATE subscribers SET username = ?, password_hash = ?, package_id = ?, reseller_id = ?, expires_at = ?,
       max_connections = ?, active = ?, notes = ? WHERE id = ?`,
		existing.Username, passwordHash, existing.PackageID, existing.ResellerID, existing.ExpiresAt,
		existing.MaxConnections, existing.Active, existing.Notes, id); err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not update subscriber (username must be unique)")
		return
	}
	s.audit(r, "subscriber.update", "subscriber", id, map[string]any{"username": existing.Username})
	updated, _ := s.getSubscriber(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteSubscriber(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid subscriber id")
		return
	}
	if existing, err := s.getSubscriber(r.Context(), id); err == nil && !subscriberOwnedBy(r, existing) {
		writeError(w, http.StatusForbidden, "forbidden", "subscriber is not yours")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM subscribers WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete subscriber")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "subscriber not found")
		return
	}
	s.audit(r, "subscriber.delete", "subscriber", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT setting_key, value FROM settings ORDER BY setting_key`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load settings")
		return
	}
	defer rows.Close()
	out := make(map[string]any)
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read settings")
			return
		}
		var value any
		if err := json.Unmarshal(raw, &value); err == nil {
			out[key] = value
		}
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handlePutSetting(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_key", "invalid setting key")
		return
	}
	var raw json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "setting value must be valid JSON")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
INSERT INTO settings (setting_key, value) VALUES (?, ?)
ON DUPLICATE KEY UPDATE value = VALUES(value)`, key, string(raw)); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not save setting")
		return
	}
	s.audit(r, "setting.update", "setting", 0, map[string]string{"key": key})
	writeData(w, http.StatusOK, map[string]any{"key": key, "value": raw})
}

package api

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"xtream-rebuild/internal/domain"
)

// ---------------------------------------------------------------------------
// Servers: single fetch and connection test
// ---------------------------------------------------------------------------

func (s *Server) handleGetServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid server id")
		return
	}
	srv, err := s.getServer(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load server")
		return
	}
	writeData(w, http.StatusOK, srv)
}

func (s *Server) handleTestServer(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid server id")
		return
	}
	srv, err := s.getServer(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load server")
		return
	}
	var age any
	reachable := false
	if srv.LastHeartbeatAt != nil {
		secs := time.Since(srv.LastHeartbeatAt.UTC()).Seconds()
		age = secs
		reachable = secs <= 15
	}
	tcpReachable := false
	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.HTTPPort))
	if conn, derr := net.DialTimeout("tcp", addr, 2*time.Second); derr == nil {
		tcpReachable = true
		_ = conn.Close()
	}
	writeData(w, http.StatusOK, map[string]any{
		"server_id":             srv.ID,
		"status":                srv.Status,
		"reachable":             reachable,
		"tcp_reachable":         tcpReachable,
		"heartbeat_age_seconds": age,
		"last_heartbeat_at":     srv.LastHeartbeatAt,
	})
}

// ---------------------------------------------------------------------------
// Transcoding profiles
// ---------------------------------------------------------------------------

const transcodingSelect = `
SELECT id, name, video_codec, audio_codec, video_bitrate_kbps, audio_bitrate_kbps,
       width, height, preset, created_at, updated_at
FROM transcoding_profiles`

func scanTranscoding(sc interface{ Scan(...any) error }) (domain.TranscodingProfile, error) {
	var p domain.TranscodingProfile
	err := sc.Scan(&p.ID, &p.Name, &p.VideoCodec, &p.AudioCodec, &p.VideoBitrateKbps,
		&p.AudioBitrateKbps, &p.Width, &p.Height, &p.Preset, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

var (
	profileNameRE = regexp.MustCompile(`^[A-Za-z0-9_.\- ]{1,128}$`)
	codecRE       = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)
	validPresets  = map[string]bool{
		"ultrafast": true, "superfast": true, "veryfast": true, "faster": true,
		"fast": true, "medium": true, "slow": true, "slower": true, "veryslow": true,
	}
)

func (s *Server) getTranscodingProfile(ctx context.Context, id int64) (domain.TranscodingProfile, error) {
	return scanTranscoding(s.db.QueryRowContext(ctx, transcodingSelect+` WHERE id = ?`, id))
}

func (s *Server) handleListTranscoding(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), transcodingSelect+` ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load transcoding profiles")
		return
	}
	defer rows.Close()
	out := make([]domain.TranscodingProfile, 0)
	for rows.Next() {
		p, err := scanTranscoding(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read transcoding profiles")
			return
		}
		out = append(out, p)
	}
	writeData(w, http.StatusOK, out)
}

type transcodingReq struct {
	Name             string `json:"name"`
	VideoCodec       string `json:"video_codec"`
	AudioCodec       string `json:"audio_codec"`
	VideoBitrateKbps int    `json:"video_bitrate_kbps"`
	AudioBitrateKbps int    `json:"audio_bitrate_kbps"`
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	Preset           string `json:"preset"`
}

func validateTranscoding(p *domain.TranscodingProfile) string {
	p.Name = strings.TrimSpace(p.Name)
	p.VideoCodec = strings.TrimSpace(p.VideoCodec)
	p.AudioCodec = strings.TrimSpace(p.AudioCodec)
	p.Preset = strings.TrimSpace(p.Preset)
	if !profileNameRE.MatchString(p.Name) {
		return "name is required (max 128 chars)"
	}
	if p.VideoCodec == "" {
		p.VideoCodec = "libx264"
	}
	if p.AudioCodec == "" {
		p.AudioCodec = "aac"
	}
	if !codecRE.MatchString(p.VideoCodec) || !codecRE.MatchString(p.AudioCodec) {
		return "invalid codec name"
	}
	if p.VideoBitrateKbps < 100 || p.VideoBitrateKbps > 50000 {
		return "video_bitrate_kbps must be between 100 and 50000"
	}
	if p.AudioBitrateKbps < 16 || p.AudioBitrateKbps > 1024 {
		return "audio_bitrate_kbps must be between 16 and 1024"
	}
	if p.Width < 0 || p.Width > 8192 || p.Height < 0 || p.Height > 8192 {
		return "width and height must be between 0 and 8192"
	}
	if (p.Width == 0) != (p.Height == 0) {
		return "width and height must both be set or both be 0"
	}
	if p.Preset == "" {
		p.Preset = "veryfast"
	}
	if !validPresets[p.Preset] {
		return "invalid preset"
	}
	return ""
}

func (s *Server) handleCreateTranscoding(w http.ResponseWriter, r *http.Request) {
	var req transcodingReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	p := domain.TranscodingProfile{
		Name: req.Name, VideoCodec: req.VideoCodec, AudioCodec: req.AudioCodec,
		VideoBitrateKbps: req.VideoBitrateKbps, AudioBitrateKbps: req.AudioBitrateKbps,
		Width: req.Width, Height: req.Height, Preset: req.Preset,
	}
	if msg := validateTranscoding(&p); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", msg)
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM transcoding_profiles WHERE name = ?`, p.Name).Scan(&exists); err == nil && exists > 0 {
		writeError(w, http.StatusConflict, "name_exists", "transcoding profile name already exists")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO transcoding_profiles (name, video_codec, audio_codec, video_bitrate_kbps, audio_bitrate_kbps, width, height, preset)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.VideoCodec, p.AudioCodec, p.VideoBitrateKbps, p.AudioBitrateKbps, p.Width, p.Height, p.Preset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create transcoding profile")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "transcoding.create", "transcoding_profile", id, req)
	created, err := s.getTranscodingProfile(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "profile created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateTranscoding(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid profile id")
		return
	}
	existing, err := s.getTranscodingProfile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "transcoding profile not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load transcoding profile")
		return
	}
	var req transcodingReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.VideoCodec != "" {
		existing.VideoCodec = req.VideoCodec
	}
	if req.AudioCodec != "" {
		existing.AudioCodec = req.AudioCodec
	}
	if req.VideoBitrateKbps > 0 {
		existing.VideoBitrateKbps = req.VideoBitrateKbps
	}
	if req.AudioBitrateKbps > 0 {
		existing.AudioBitrateKbps = req.AudioBitrateKbps
	}
	if req.Width != 0 || req.Height != 0 {
		existing.Width = req.Width
		existing.Height = req.Height
	}
	if req.Preset != "" {
		existing.Preset = req.Preset
	}
	if msg := validateTranscoding(&existing); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", msg)
		return
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM transcoding_profiles WHERE name = ? AND id <> ?`, existing.Name, id).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "name_exists", "transcoding profile name already exists")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE transcoding_profiles SET name = ?, video_codec = ?, audio_codec = ?, video_bitrate_kbps = ?,
  audio_bitrate_kbps = ?, width = ?, height = ?, preset = ? WHERE id = ?`,
		existing.Name, existing.VideoCodec, existing.AudioCodec, existing.VideoBitrateKbps,
		existing.AudioBitrateKbps, existing.Width, existing.Height, existing.Preset, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update transcoding profile")
		return
	}
	s.audit(r, "transcoding.update", "transcoding_profile", id, req)
	updated, _ := s.getTranscodingProfile(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTranscoding(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid profile id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM transcoding_profiles WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete transcoding profile")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "transcoding profile not found")
		return
	}
	s.audit(r, "transcoding.delete", "transcoding_profile", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// MAG devices
// ---------------------------------------------------------------------------

var macRE = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

func normalizeMAC(mac string) string {
	mac = strings.ToUpper(strings.TrimSpace(mac))
	mac = strings.ReplaceAll(mac, "-", ":")
	return mac
}

const magSelect = `
SELECT m.id, m.subscriber_id, sub.username, m.mac, m.model, m.firmware, m.status,
       m.last_seen_at, m.last_ip, m.last_ua, m.token_expires_at, m.created_at, m.updated_at
FROM mag_devices m JOIN subscribers sub ON sub.id = m.subscriber_id`

func scanMAG(sc interface{ Scan(...any) error }) (domain.MAGDevice, error) {
	var d domain.MAGDevice
	err := sc.Scan(&d.ID, &d.SubscriberID, &d.SubscriberUsername, &d.MAC, &d.Model, &d.Firmware,
		&d.Status, &d.LastSeenAt, &d.LastIP, &d.LastUA, &d.TokenExpiresAt, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func (s *Server) getMAG(ctx context.Context, id int64) (domain.MAGDevice, error) {
	return scanMAG(s.db.QueryRowContext(ctx, magSelect+` WHERE m.id = ?`, id))
}

func (s *Server) handleListMAG(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), magSelect+` ORDER BY m.id DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load MAG devices")
		return
	}
	defer rows.Close()
	out := make([]domain.MAGDevice, 0)
	for rows.Next() {
		d, err := scanMAG(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read MAG devices")
			return
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out)
}

type magReq struct {
	SubscriberID int64  `json:"subscriber_id"`
	MAC          string `json:"mac"`
	Model        string `json:"model"`
	Firmware     string `json:"firmware"`
	Status       string `json:"status"`
}

func (s *Server) validateDeviceSubscriber(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	var exists int
	return s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM subscribers WHERE id = ?`, id).Scan(&exists) == nil && exists > 0
}

func (s *Server) handleCreateMAG(w http.ResponseWriter, r *http.Request) {
	var req magReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.MAC = normalizeMAC(req.MAC)
	if req.SubscriberID <= 0 || !s.validateDeviceSubscriber(r.Context(), req.SubscriberID) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "subscriber_id not found")
		return
	}
	if !macRE.MatchString(req.MAC) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "mac must use the AA:BB:CC:DD:EE:FF format")
		return
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "disabled" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
		return
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM mag_devices WHERE mac = ?`, req.MAC).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "mac_exists", "a MAG device with this MAC already exists")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO mag_devices (subscriber_id, mac, model, firmware, status) VALUES (?, ?, ?, ?, ?)`,
		req.SubscriberID, req.MAC, strings.TrimSpace(req.Model), strings.TrimSpace(req.Firmware), req.Status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create MAG device")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "mag.create", "mag_device", id, req)
	created, err := s.getMAG(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "device created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, created)
}

type magUpdateReq struct {
	SubscriberID *int64  `json:"subscriber_id"`
	MAC          *string `json:"mac"`
	Model        *string `json:"model"`
	Firmware     *string `json:"firmware"`
	Status       *string `json:"status"`
	ResetToken   bool    `json:"reset_token"`
}

func (s *Server) handleUpdateMAG(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid device id")
		return
	}
	existing, err := s.getMAG(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "MAG device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load MAG device")
		return
	}
	var req magUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SubscriberID != nil {
		if !s.validateDeviceSubscriber(r.Context(), *req.SubscriberID) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "subscriber_id not found")
			return
		}
		existing.SubscriberID = *req.SubscriberID
	}
	if req.MAC != nil {
		existing.MAC = normalizeMAC(*req.MAC)
	}
	if req.Model != nil {
		existing.Model = strings.TrimSpace(*req.Model)
	}
	if req.Firmware != nil {
		existing.Firmware = strings.TrimSpace(*req.Firmware)
	}
	if req.Status != nil {
		if *req.Status != "active" && *req.Status != "disabled" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
			return
		}
		existing.Status = *req.Status
	}
	if !macRE.MatchString(existing.MAC) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "mac must use the AA:BB:CC:DD:EE:FF format")
		return
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM mag_devices WHERE mac = ? AND id <> ?`, existing.MAC, id).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "mac_exists", "a MAG device with this MAC already exists")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE mag_devices SET subscriber_id = ?, mac = ?, model = ?, firmware = ?, status = ? WHERE id = ?`,
		existing.SubscriberID, existing.MAC, existing.Model, existing.Firmware, existing.Status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update MAG device")
		return
	}
	if req.ResetToken || existing.Status == "disabled" {
		_, _ = s.db.ExecContext(r.Context(), `UPDATE mag_devices SET token_hash = NULL, token_expires_at = NULL WHERE id = ?`, id)
	}
	s.audit(r, "mag.update", "mag_device", id, req)
	updated, _ := s.getMAG(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteMAG(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid device id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM mag_devices WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete MAG device")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "MAG device not found")
		return
	}
	s.audit(r, "mag.delete", "mag_device", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Enigma2 devices
// ---------------------------------------------------------------------------

const enigmaSelect = `
SELECT e.id, e.subscriber_id, sub.username, e.device_key, e.name, e.status,
       e.last_seen_at, e.last_ip, e.last_ua, e.created_at, e.updated_at
FROM enigma_devices e JOIN subscribers sub ON sub.id = e.subscriber_id`

func scanEnigma(sc interface{ Scan(...any) error }) (domain.EnigmaDevice, error) {
	var d domain.EnigmaDevice
	err := sc.Scan(&d.ID, &d.SubscriberID, &d.SubscriberUsername, &d.DeviceKey, &d.Name,
		&d.Status, &d.LastSeenAt, &d.LastIP, &d.LastUA, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func (s *Server) getEnigma(ctx context.Context, id int64) (domain.EnigmaDevice, error) {
	return scanEnigma(s.db.QueryRowContext(ctx, enigmaSelect+` WHERE e.id = ?`, id))
}

func (s *Server) handleListEnigma(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), enigmaSelect+` ORDER BY e.id DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load Enigma2 devices")
		return
	}
	defer rows.Close()
	out := make([]domain.EnigmaDevice, 0)
	for rows.Next() {
		d, err := scanEnigma(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read Enigma2 devices")
			return
		}
		out = append(out, d)
	}
	writeData(w, http.StatusOK, out)
}

type enigmaReq struct {
	SubscriberID int64  `json:"subscriber_id"`
	DeviceKey    string `json:"device_key"`
	Name         string `json:"name"`
	Status       string `json:"status"`
}

func (s *Server) handleCreateEnigma(w http.ResponseWriter, r *http.Request) {
	var req enigmaReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.DeviceKey = strings.TrimSpace(req.DeviceKey)
	if req.SubscriberID <= 0 || !s.validateDeviceSubscriber(r.Context(), req.SubscriberID) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "subscriber_id not found")
		return
	}
	if req.DeviceKey == "" || len(req.DeviceKey) > 128 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "device_key is required (max 128 chars)")
		return
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.Status != "active" && req.Status != "disabled" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
		return
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM enigma_devices WHERE device_key = ?`, req.DeviceKey).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "device_exists", "an Enigma2 device with this key already exists")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO enigma_devices (subscriber_id, device_key, name, status) VALUES (?, ?, ?, ?)`,
		req.SubscriberID, req.DeviceKey, strings.TrimSpace(req.Name), req.Status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create Enigma2 device")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "enigma.create", "enigma_device", id, req)
	created, err := s.getEnigma(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "device created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, created)
}

type enigmaUpdateReq struct {
	SubscriberID *int64  `json:"subscriber_id"`
	DeviceKey    *string `json:"device_key"`
	Name         *string `json:"name"`
	Status       *string `json:"status"`
}

func (s *Server) handleUpdateEnigma(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid device id")
		return
	}
	existing, err := s.getEnigma(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "Enigma2 device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load Enigma2 device")
		return
	}
	var req enigmaUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SubscriberID != nil {
		if !s.validateDeviceSubscriber(r.Context(), *req.SubscriberID) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "subscriber_id not found")
			return
		}
		existing.SubscriberID = *req.SubscriberID
	}
	if req.DeviceKey != nil {
		existing.DeviceKey = strings.TrimSpace(*req.DeviceKey)
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Status != nil {
		if *req.Status != "active" && *req.Status != "disabled" {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "status must be active or disabled")
			return
		}
		existing.Status = *req.Status
	}
	if existing.DeviceKey == "" || len(existing.DeviceKey) > 128 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "device_key is required (max 128 chars)")
		return
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM enigma_devices WHERE device_key = ? AND id <> ?`, existing.DeviceKey, id).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "device_exists", "an Enigma2 device with this key already exists")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE enigma_devices SET subscriber_id = ?, device_key = ?, name = ?, status = ? WHERE id = ?`,
		existing.SubscriberID, existing.DeviceKey, existing.Name, existing.Status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update Enigma2 device")
		return
	}
	s.audit(r, "enigma.update", "enigma_device", id, req)
	updated, _ := s.getEnigma(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteEnigma(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid device id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM enigma_devices WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete Enigma2 device")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "Enigma2 device not found")
		return
	}
	s.audit(r, "enigma.delete", "enigma_device", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Security: blocked entities and events
// ---------------------------------------------------------------------------

func (s *Server) handleListBlocked(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `
SELECT id, kind, pattern, reason, expires_at, created_at
FROM blocked_entities ORDER BY id DESC LIMIT 500`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load blocked entities")
		return
	}
	defer rows.Close()
	out := make([]domain.BlockedEntity, 0)
	for rows.Next() {
		var b domain.BlockedEntity
		if err := rows.Scan(&b.ID, &b.Kind, &b.Pattern, &b.Reason, &b.ExpiresAt, &b.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read blocked entities")
			return
		}
		out = append(out, b)
	}
	writeData(w, http.StatusOK, out)
}

type blockedReq struct {
	Kind             string     `json:"kind"`
	Pattern          string     `json:"pattern"`
	Reason           string     `json:"reason"`
	ExpiresInMinutes int        `json:"expires_in_minutes"`
	ExpiresAt        *time.Time `json:"expires_at"`
}

func (s *Server) handleCreateBlocked(w http.ResponseWriter, r *http.Request) {
	var req blockedReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	req.Pattern = strings.TrimSpace(req.Pattern)
	if req.Kind != "ip" && req.Kind != "ua" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "kind must be ip or ua")
		return
	}
	if req.Pattern == "" || len(req.Pattern) > 512 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "pattern is required (max 512 chars)")
		return
	}
	if req.Kind == "ip" && !strings.Contains(req.Pattern, "%") && net.ParseIP(req.Pattern) == nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "pattern must be a valid IP address or contain % wildcards")
		return
	}
	var expiresAt any
	if req.ExpiresAt != nil {
		expiresAt = req.ExpiresAt.UTC()
	} else if req.ExpiresInMinutes > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(req.ExpiresInMinutes) * time.Minute)
	}
	var dup int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM blocked_entities WHERE kind = ? AND pattern = ?`, req.Kind, req.Pattern).Scan(&dup); err == nil && dup > 0 {
		writeError(w, http.StatusConflict, "block_exists", "this block already exists")
		return
	}
	var creator any
	if info := currentAuth(r); info != nil {
		creator = info.StaffID
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO blocked_entities (kind, pattern, reason, expires_at, created_by) VALUES (?, ?, ?, ?, ?)`,
		req.Kind, req.Pattern, strings.TrimSpace(req.Reason), expiresAt, creator)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create block")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "security.block.create", "blocked_entity", id, req)
	writeData(w, http.StatusCreated, map[string]any{"id": id, "kind": req.Kind, "pattern": req.Pattern})
}

func (s *Server) handleDeleteBlocked(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid block id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM blocked_entities WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete block")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "block not found")
		return
	}
	s.audit(r, "security.block.delete", "blocked_entity", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleListSecurityEvents(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	query := `
SELECT e.id, e.subscriber_id, sub.username, e.kind, e.client_ip, e.user_agent,
       e.country, e.isp, e.stream_id, e.detail, e.created_at
FROM security_events e
LEFT JOIN subscribers sub ON sub.id = e.subscriber_id`
	args := []any{}
	if kind != "" {
		query += ` WHERE e.kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY e.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load security events")
		return
	}
	defer rows.Close()
	out := make([]domain.SecurityEvent, 0)
	for rows.Next() {
		var ev domain.SecurityEvent
		if err := rows.Scan(&ev.ID, &ev.SubscriberID, &ev.Username, &ev.Kind, &ev.ClientIP,
			&ev.UserAgent, &ev.Country, &ev.ISP, &ev.StreamID, &ev.Detail, &ev.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read security events")
			return
		}
		out = append(out, ev)
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) securitySummary(ctx context.Context) map[string]any {
	byKind := map[string]int{}
	if rows, err := s.db.QueryContext(ctx, `SELECT kind, COUNT(*) FROM security_events GROUP BY kind`); err == nil {
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err == nil {
				byKind[kind] = n
			}
		}
		rows.Close()
	}
	last24h := map[string]int{}
	if rows, err := s.db.QueryContext(ctx, `
SELECT kind, COUNT(*) FROM security_events
WHERE created_at > UTC_TIMESTAMP(6) - INTERVAL 24 HOUR GROUP BY kind`); err == nil {
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err == nil {
				last24h[kind] = n
			}
		}
		rows.Close()
	}
	var blockedTotal, blockedIP, blockedUA int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocked_entities WHERE expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6)`).Scan(&blockedTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocked_entities WHERE kind = 'ip' AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))`).Scan(&blockedIP)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocked_entities WHERE kind = 'ua' AND (expires_at IS NULL OR expires_at > UTC_TIMESTAMP(6))`).Scan(&blockedUA)
	return map[string]any{
		"events_by_kind": byKind,
		"last_24h":       last24h,
		"blocked_total":  blockedTotal,
		"blocked_ip":     blockedIP,
		"blocked_ua":     blockedUA,
		"anti_share": map[string]any{
			"enabled":    s.settingBool(ctx, "security.anti_share_enabled", true),
			"max_ips":    s.settingInt(ctx, "security.anti_share_max_ips", 2),
			"hits_total": s.antiShareHits.Load(),
		},
		"flood": map[string]any{
			"limit_per_minute": s.settingInt(ctx, "security.flood_limit_per_minute", 0),
			"blocks_total":     s.floodBlocks.Load(),
		},
		"auth_failures_total": s.authFailures.Load(),
	}
}

func (s *Server) handleSecuritySummary(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.securitySummary(r.Context()))
}

// ---------------------------------------------------------------------------
// Health dashboard
// ---------------------------------------------------------------------------

type healthInstance struct {
	ID            int64      `json:"id"`
	StreamID      int64      `json:"stream_id"`
	StreamName    string     `json:"stream_name"`
	ServerID      int64      `json:"server_id"`
	ServerName    string     `json:"server_name"`
	Status        string     `json:"status"`
	PID           *int       `json:"pid"`
	LastError     *string    `json:"last_error"`
	RestartCount  int        `json:"restart_count"`
	BitrateKbps   int        `json:"bitrate_kbps"`
	StartedAt     *time.Time `json:"started_at"`
	LastHeartbeat *time.Time `json:"last_heartbeat_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers := make([]domain.Server, 0)
	rows, err := s.db.QueryContext(ctx, serverSelect+` ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load servers")
		return
	}
	for rows.Next() {
		srv, err := scanServer(rows)
		if err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not read servers")
			return
		}
		servers = append(servers, srv)
	}
	rows.Close()

	var online, liveTotal, liveEnabled, vodTotal, seriesTotal int
	for _, srv := range servers {
		if srv.Status == "online" {
			online++
		}
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(enabled), 0) FROM streams WHERE type = 'live'`).Scan(&liveTotal, &liveEnabled)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM streams WHERE type = 'vod'`).Scan(&vodTotal)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM streams WHERE type = 'series'`).Scan(&seriesTotal)

	instances := make([]healthInstance, 0)
	if irows, err := s.db.QueryContext(ctx, `
SELECT si.id, si.stream_id, COALESCE(st.name, ''), si.server_id, COALESCE(srv.name, ''),
       si.status, si.pid, si.last_error, si.restart_count, si.bitrate_kbps, si.started_at,
       si.last_heartbeat_at, si.updated_at
FROM stream_instances si
LEFT JOIN streams st ON st.id = si.stream_id
LEFT JOIN servers srv ON srv.id = si.server_id
ORDER BY FIELD(si.status, 'error', 'running', 'starting', 'stopped'), si.updated_at DESC
LIMIT 200`); err == nil {
		for irows.Next() {
			var inst healthInstance
			if err := irows.Scan(&inst.ID, &inst.StreamID, &inst.StreamName, &inst.ServerID, &inst.ServerName,
				&inst.Status, &inst.PID, &inst.LastError, &inst.RestartCount, &inst.BitrateKbps,
				&inst.StartedAt, &inst.LastHeartbeat, &inst.UpdatedAt); err == nil {
				instances = append(instances, inst)
			}
		}
		irows.Close()
	}
	instanceCounts := map[string]int{}
	if crows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM stream_instances GROUP BY status`); err == nil {
		for crows.Next() {
			var status string
			var n int
			if err := crows.Scan(&status, &n); err == nil {
				instanceCounts[status] = n
			}
		}
		crows.Close()
	}
	var activeSessions int
	_ = s.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT session_key) FROM sessions_active
WHERE last_seen_at > UTC_TIMESTAMP(6) - INTERVAL 30 SECOND`).Scan(&activeSessions)

	writeData(w, http.StatusOK, map[string]any{
		"version":        Version,
		"generated_at":   time.Now().UTC(),
		"uptime_seconds": int(time.Since(s.startedAt).Seconds()),
		"servers":        servers,
		"servers_total":  len(servers),
		"servers_online": online,
		"streams": map[string]int{
			"live": liveTotal, "live_enabled": liveEnabled, "vod": vodTotal, "series": seriesTotal,
		},
		"instances":       instances,
		"instance_counts": instanceCounts,
		"active_sessions": activeSessions,
		"security":        s.securitySummary(ctx),
	})
}

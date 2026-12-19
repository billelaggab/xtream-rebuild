package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Internal streamd control plane: desired streams and heartbeats.
// Extends the Phase 1 contract with per-server assignment, transcoding
// profiles, on-demand playback and TV archive flags.
// ---------------------------------------------------------------------------

type desiredTranscodeProfile struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	VideoCodec       string `json:"video_codec"`
	AudioCodec       string `json:"audio_codec"`
	VideoBitrateKbps int    `json:"video_bitrate_kbps"`
	AudioBitrateKbps int    `json:"audio_bitrate_kbps"`
	Width            int    `json:"width"`
	Height           int    `json:"height"`
	Preset           string `json:"preset"`
}

type desiredTrack struct {
	Position  int    `json:"position"`
	Title     string `json:"title"`
	SourceURL string `json:"source_url"`
}

type desiredStream struct {
	ID                 int64                    `json:"id"`
	Name               string                   `json:"name"`
	SourceURL          string                   `json:"source_url"`
	ServerID           int64                    `json:"server_id"`
	TranscodeProfileID *int64                   `json:"transcode_profile_id,omitempty"`
	TranscodeProfile   *desiredTranscodeProfile `json:"transcode_profile,omitempty"`
	OnDemand           bool                     `json:"on_demand"`
	TVArchive          bool                     `json:"tv_archive"`
	TVArchiveDuration  int                      `json:"tv_archive_duration"`
	// Kind is "radio" for radio stations; empty/"live" for regular channels.
	Kind   string         `json:"kind,omitempty"`
	Tracks []desiredTrack `json:"tracks,omitempty"`
}

type desiredResponse struct {
	ServerID int64           `json:"server_id"`
	Streams  []desiredStream `json:"streams"`
}

// selectStreamdServer resolves which server a streamd agent represents.
// Agents may pass ?server_id= or X-Server-Id; otherwise the main server wins.
func (s *Server) selectStreamdServer(r *http.Request) (id int64, isMain bool, err error) {
	raw := strings.TrimSpace(r.URL.Query().Get("server_id"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-Server-Id"))
	}
	if raw != "" {
		if parsed, perr := strconv.ParseInt(raw, 10, 64); perr == nil && parsed > 0 {
			err = s.db.QueryRowContext(r.Context(), `SELECT id, is_main FROM servers WHERE id = ?`, parsed).Scan(&id, &isMain)
			if err == nil {
				return id, isMain, nil
			}
		}
	}
	err = s.db.QueryRowContext(r.Context(), `
SELECT id, is_main FROM servers ORDER BY is_main DESC, id ASC LIMIT 1`).Scan(&id, &isMain)
	return id, isMain, err
}

func (s *Server) handleDesiredStreams(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	serverID, isMain, err := s.selectStreamdServer(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "no server configured")
		return
	}
	mainFlag := 0
	if isMain {
		mainFlag = 1
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT st.id, st.name, st.source_url, st.transcode_profile_id, st.on_demand,
       st.tv_archive, st.tv_archive_duration,
       tp.name, tp.video_codec, tp.audio_codec, tp.video_bitrate_kbps,
       tp.audio_bitrate_kbps, tp.width, tp.height, tp.preset
FROM streams st
LEFT JOIN transcoding_profiles tp ON tp.id = st.transcode_profile_id
WHERE st.type = 'live' AND st.enabled = 1
  AND (st.server_id = ? OR (st.server_id IS NULL AND ? = 1))
ORDER BY st.id`, serverID, mainFlag)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load desired streams")
		return
	}
	defer rows.Close()
	streams := make([]desiredStream, 0)
	for rows.Next() {
		var (
			item                       desiredStream
			profileID                  *int64
			profile                    desiredTranscodeProfile
			profileName                *string
			videoCodec, audioCodec     *string
			videoBitrate, audioBitrate *int
			width, height              *int
			preset                     *string
		)
		if err := rows.Scan(&item.ID, &item.Name, &item.SourceURL, &profileID, &item.OnDemand,
			&item.TVArchive, &item.TVArchiveDuration,
			&profileName, &videoCodec, &audioCodec, &videoBitrate,
			&audioBitrate, &width, &height, &preset); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read desired streams")
			return
		}
		item.ServerID = serverID
		item.TranscodeProfileID = profileID
		if profileID != nil {
			profile.ID = *profileID
			if profileName != nil {
				profile.Name = *profileName
			}
			if videoCodec != nil {
				profile.VideoCodec = *videoCodec
			}
			if audioCodec != nil {
				profile.AudioCodec = *audioCodec
			}
			if videoBitrate != nil {
				profile.VideoBitrateKbps = *videoBitrate
			}
			if audioBitrate != nil {
				profile.AudioBitrateKbps = *audioBitrate
			}
			if width != nil {
				profile.Width = *width
			}
			if height != nil {
				profile.Height = *height
			}
			if preset != nil {
				profile.Preset = *preset
			}
			item.TranscodeProfile = &profile
		}
		streams = append(streams, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not read desired streams")
		return
	}
	rows.Close()

	// Radio stations assigned to this server, with their ordered playlists.
	radioRows, err := s.db.QueryContext(ctx, `
SELECT st.id, st.name, st.source_url, st.on_demand
FROM streams st
WHERE st.type = 'radio' AND st.enabled = 1
  AND (st.server_id = ? OR (st.server_id IS NULL AND ? = 1))
ORDER BY st.id`, serverID, mainFlag)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load desired radio stations")
		return
	}
	radioStations := make([]desiredStream, 0)
	for radioRows.Next() {
		var item desiredStream
		if err := radioRows.Scan(&item.ID, &item.Name, &item.SourceURL, &item.OnDemand); err != nil {
			radioRows.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not read desired radio stations")
			return
		}
		item.ServerID = serverID
		item.Kind = "radio"
		radioStations = append(radioStations, item)
	}
	radioRows.Close()
	for i := range radioStations {
		trackRows, err := s.db.QueryContext(ctx, `
SELECT position, title, source_url FROM radio_tracks WHERE stream_id = ? ORDER BY position, id`, radioStations[i].ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not load radio tracks")
			return
		}
		for trackRows.Next() {
			var tr desiredTrack
			if err := trackRows.Scan(&tr.Position, &tr.Title, &tr.SourceURL); err != nil {
				trackRows.Close()
				writeError(w, http.StatusInternalServerError, "server_error", "could not read radio tracks")
				return
			}
			radioStations[i].Tracks = append(radioStations[i].Tracks, tr)
		}
		trackRows.Close()
		streams = append(streams, radioStations[i])
	}

	writeJSON(w, http.StatusOK, desiredResponse{ServerID: serverID, Streams: streams})
}

type heartbeatProcess struct {
	StreamID     int64      `json:"stream_id"`
	PID          int        `json:"pid"`
	Status       string     `json:"status"`
	LastError    *string    `json:"last_error"`
	StartedAt    *time.Time `json:"started_at"`
	RestartCount int        `json:"restart_count"`
	BitrateKbps  int        `json:"bitrate_kbps"`
	Source       string     `json:"source"`
}

type heartbeatRequest struct {
	ServerID      int64              `json:"server_id"`
	Version       string             `json:"version"`
	Processes     []heartbeatProcess `json:"processes"`
	CPUPercent    float64            `json:"cpu_percent"`
	LoadAvg       float64            `json:"load_avg"`
	MemPercent    float64            `json:"mem_percent"`
	NetMbps       float64            `json:"net_mbps"`
	ActiveStreams int                `json:"active_streams"`
	ActiveClients int                `json:"active_clients"`
	AgentVersion  string             `json:"agent_version"`
	MaxStreams    int                `json:"max_streams"`
}

var validInstanceStatuses = map[string]bool{
	"starting": true, "running": true, "stopped": true, "error": true,
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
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

	agentVersion := strings.TrimSpace(req.AgentVersion)
	if agentVersion == "" {
		agentVersion = strings.TrimSpace(req.Version)
	}
	if len(agentVersion) > 64 {
		agentVersion = agentVersion[:64]
	}
	activeStreams := req.ActiveStreams
	if activeStreams <= 0 {
		for _, p := range req.Processes {
			if p.Status == "running" || p.Status == "starting" {
				activeStreams++
			}
		}
	}
	if activeStreams < 0 {
		activeStreams = 0
	}
	if req.ActiveClients < 0 {
		req.ActiveClients = 0
	}
	if req.NetMbps < 0 {
		req.NetMbps = 0
	}
	if req.MaxStreams < 0 {
		req.MaxStreams = 0
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE servers SET last_heartbeat_at = UTC_TIMESTAMP(6), status = 'online',
  cpu_percent = ?, load_avg = ?, mem_percent = ?, net_mbps = ?,
  active_streams = ?, active_clients = ?, agent_version = ?,
  max_streams = IF(? > 0, ?, max_streams)
WHERE id = ?`,
		clampPercent(req.CPUPercent), req.LoadAvg, clampPercent(req.MemPercent), req.NetMbps,
		activeStreams, req.ActiveClients, agentVersion,
		req.MaxStreams, req.MaxStreams, req.ServerID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update server heartbeat")
		return
	}

	reported := make(map[int64]bool, len(req.Processes))
	for _, p := range req.Processes {
		if p.StreamID <= 0 {
			continue
		}
		status := p.Status
		if !validInstanceStatuses[status] {
			status = "error"
		}
		var pid any
		if p.PID > 0 {
			pid = p.PID
		}
		if p.RestartCount < 0 {
			p.RestartCount = 0
		}
		if p.BitrateKbps < 0 {
			p.BitrateKbps = 0
		}
		source := p.Source
		if len(source) > 1024 {
			source = source[:1024]
		}
		reported[p.StreamID] = true
		if _, err := tx.ExecContext(ctx, `
INSERT INTO stream_instances (stream_id, server_id, pid, status, last_error, restart_count, bitrate_kbps, source, started_at, last_heartbeat_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE pid = VALUES(pid), status = VALUES(status), last_error = VALUES(last_error),
  restart_count = GREATEST(restart_count, VALUES(restart_count)),
  bitrate_kbps = VALUES(bitrate_kbps), source = VALUES(source),
  started_at = COALESCE(VALUES(started_at), started_at), last_heartbeat_at = UTC_TIMESTAMP(6)`,
			p.StreamID, req.ServerID, pid, status, p.LastError, p.RestartCount, p.BitrateKbps, source, p.StartedAt); err != nil {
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_id": req.ServerID, "version": Version})
}

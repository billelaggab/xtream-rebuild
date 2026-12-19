package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Radio stations: streams.type = 'radio' with an ordered playlist of audio
// tracks in radio_tracks. streamd loops the tracks as an HLS audio output.
// ---------------------------------------------------------------------------

type radioTrack struct {
	ID        int64     `json:"id"`
	StreamID  int64     `json:"stream_id"`
	Position  int       `json:"position"`
	Title     string    `json:"title"`
	SourceURL string    `json:"source_url"`
	CreatedAt time.Time `json:"created_at"`
}

type radioStation struct {
	ID           int64        `json:"id"`
	Name         string       `json:"name"`
	CategoryID   *int64       `json:"category_id"`
	CategoryName *string      `json:"category_name,omitempty"`
	LogoURL      string       `json:"logo_url"`
	SourceURL    string       `json:"source_url"`
	Enabled      bool         `json:"enabled"`
	Status       string       `json:"status"`
	PID          *int         `json:"pid,omitempty"`
	LastError    *string      `json:"last_error,omitempty"`
	OnDemand     bool         `json:"on_demand"`
	TrackCount   int          `json:"track_count"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Tracks       []radioTrack `json:"tracks,omitempty"`
}

const radioSelect = `
SELECT st.id, st.name, st.category_id, c.name, COALESCE(st.logo_url, ''), st.source_url,
       st.enabled, COALESCE(si.status, 'stopped'), si.pid, si.last_error, st.on_demand,
       (SELECT COUNT(*) FROM radio_tracks rt WHERE rt.stream_id = st.id),
       st.created_at, st.updated_at
FROM streams st
LEFT JOIN categories c ON c.id = st.category_id
LEFT JOIN stream_instances si ON si.id = (
  SELECT x.id FROM stream_instances x WHERE x.stream_id = st.id ORDER BY x.updated_at DESC, x.id DESC LIMIT 1
)
WHERE st.type = 'radio'`

func scanRadioStation(sc interface{ Scan(...any) error }) (radioStation, error) {
	var (
		st        radioStation
		catID     sql.NullInt64
		catName   sql.NullString
		pid       sql.NullInt64
		lastError sql.NullString
	)
	if err := sc.Scan(&st.ID, &st.Name, &catID, &catName, &st.LogoURL, &st.SourceURL,
		&st.Enabled, &st.Status, &pid, &lastError, &st.OnDemand,
		&st.TrackCount, &st.CreatedAt, &st.UpdatedAt); err != nil {
		return st, err
	}
	if catID.Valid {
		v := catID.Int64
		st.CategoryID = &v
	}
	if catName.Valid {
		v := catName.String
		st.CategoryName = &v
	}
	if pid.Valid {
		v := int(pid.Int64)
		st.PID = &v
	}
	if lastError.Valid {
		v := lastError.String
		st.LastError = &v
	}
	return st, nil
}

func (s *Server) getRadioStation(ctx context.Context, id int64, withTracks bool) (radioStation, error) {
	st, err := scanRadioStation(s.db.QueryRowContext(ctx, radioSelect+` AND st.id = ?`, id))
	if err != nil {
		return st, err
	}
	if withTracks {
		tracks, err := s.radioTracks(ctx, id)
		if err != nil {
			return st, err
		}
		st.Tracks = tracks
	}
	return st, nil
}

func (s *Server) radioTracks(ctx context.Context, stationID int64) ([]radioTrack, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, stream_id, position, title, source_url, created_at
FROM radio_tracks WHERE stream_id = ? ORDER BY position, id`, stationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]radioTrack, 0)
	for rows.Next() {
		var t radioTrack
		if err := rows.Scan(&t.ID, &t.StreamID, &t.Position, &t.Title, &t.SourceURL, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Server) validateRadioCategory(ctx context.Context, categoryID *int64) bool {
	if categoryID == nil {
		return true
	}
	var exists int
	return s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories WHERE id = ? AND type = 'radio'`, *categoryID).Scan(&exists) == nil && exists > 0
}

func (s *Server) handleListRadio(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), radioSelect+` ORDER BY st.id DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio stations")
		return
	}
	defer rows.Close()
	out := make([]radioStation, 0)
	for rows.Next() {
		st, err := scanRadioStation(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read radio stations")
			return
		}
		out = append(out, st)
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleGetRadio(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid radio station id")
		return
	}
	st, err := s.getRadioStation(r.Context(), id, true)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "radio station not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio station")
		return
	}
	writeData(w, http.StatusOK, st)
}

type radioReq struct {
	Name       string `json:"name"`
	CategoryID *int64 `json:"category_id"`
	LogoURL    string `json:"logo_url"`
	SourceURL  string `json:"source_url"`
	Enabled    *bool  `json:"enabled"`
	OnDemand   bool   `json:"on_demand"`
}

func (s *Server) handleCreateRadio(w http.ResponseWriter, r *http.Request) {
	var req radioReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if req.SourceURL != "" && !validateAudioSource(req.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "source_url must be an audio URL or an uploaded audio file")
		return
	}
	if !s.validateRadioCategory(r.Context(), req.CategoryID) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a radio category")
		return
	}
	enabled := false
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO streams (name, type, category_id, source_url, logo_url, enabled, on_demand)
VALUES (?, 'radio', ?, ?, ?, ?, ?)`,
		req.Name, req.CategoryID, req.SourceURL, req.LogoURL, enabled, req.OnDemand)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create radio station")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "radio.create", "stream", id, req)
	st, err := s.getRadioStation(r.Context(), id, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "radio station created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, st)
}

type radioUpdateReq struct {
	Name       *string `json:"name"`
	CategoryID *int64  `json:"category_id"`
	LogoURL    *string `json:"logo_url"`
	SourceURL  *string `json:"source_url"`
	Enabled    *bool   `json:"enabled"`
	OnDemand   *bool   `json:"on_demand"`
}

func (s *Server) handleUpdateRadio(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid radio station id")
		return
	}
	existing, err := s.getRadioStation(r.Context(), id, false)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "radio station not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio station")
		return
	}
	var req radioUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.CategoryID != nil {
		if !s.validateRadioCategory(r.Context(), req.CategoryID) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a radio category")
			return
		}
		existing.CategoryID = req.CategoryID
	}
	if req.LogoURL != nil {
		existing.LogoURL = *req.LogoURL
	}
	if req.SourceURL != nil {
		existing.SourceURL = strings.TrimSpace(*req.SourceURL)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.OnDemand != nil {
		existing.OnDemand = *req.OnDemand
	}
	if existing.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if existing.SourceURL != "" && !validateAudioSource(existing.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "source_url must be an audio URL or an uploaded audio file")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE streams SET name = ?, category_id = ?, logo_url = ?, source_url = ?, enabled = ?, on_demand = ?
WHERE id = ? AND type = 'radio'`,
		existing.Name, existing.CategoryID, existing.LogoURL, existing.SourceURL, existing.Enabled, existing.OnDemand, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update radio station")
		return
	}
	s.audit(r, "radio.update", "stream", id, req)
	updated, err := s.getRadioStation(r.Context(), id, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "radio station updated but could not reload")
		return
	}
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteRadio(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid radio station id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM streams WHERE id = ? AND type = 'radio'`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete radio station")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "radio station not found")
		return
	}
	s.audit(r, "radio.delete", "stream", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type radioTrackReq struct {
	Title     string `json:"title"`
	SourceURL string `json:"source_url"`
}

func (s *Server) handleCreateRadioTrack(w http.ResponseWriter, r *http.Request) {
	stationID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid radio station id")
		return
	}
	if _, err := s.getRadioStation(r.Context(), stationID, false); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "radio station not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio station")
		return
	}
	var req radioTrackReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if !validateAudioSource(req.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "source_url must be an audio URL or an uploaded audio file")
		return
	}
	var nextPos int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COALESCE(MAX(position), 0) + 1 FROM radio_tracks WHERE stream_id = ?`, stationID).Scan(&nextPos); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not compute track position")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO radio_tracks (stream_id, position, title, source_url) VALUES (?, ?, ?, ?)`,
		stationID, nextPos, req.Title, req.SourceURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not add radio track")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "radio.track.create", "stream", stationID, map[string]any{"track_id": id, "source_url": req.SourceURL})
	var t radioTrack
	if err := s.db.QueryRowContext(r.Context(), `SELECT id, stream_id, position, title, source_url, created_at FROM radio_tracks WHERE id = ?`, id).
		Scan(&t.ID, &t.StreamID, &t.Position, &t.Title, &t.SourceURL, &t.CreatedAt); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "radio track created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, t)
}

type radioOrderReq struct {
	IDs []int64 `json:"ids"`
}

func (s *Server) handleReorderRadioTracks(w http.ResponseWriter, r *http.Request) {
	stationID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid radio station id")
		return
	}
	if _, err := s.getRadioStation(r.Context(), stationID, false); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "radio station not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio station")
		return
	}
	var req radioOrderReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	existing, err := s.radioTracks(r.Context(), stationID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio tracks")
		return
	}
	if len(req.IDs) != len(existing) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "ids must list every track exactly once")
		return
	}
	valid := make(map[int64]bool, len(existing))
	for _, t := range existing {
		valid[t.ID] = true
	}
	seen := make(map[int64]bool, len(req.IDs))
	for _, id := range req.IDs {
		if !valid[id] || seen[id] {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "ids must list every track exactly once")
			return
		}
		seen[id] = true
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	for i, id := range req.IDs {
		if _, err := tx.ExecContext(r.Context(), `UPDATE radio_tracks SET position = ? WHERE id = ? AND stream_id = ?`, i+1, id, stationID); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not reorder radio tracks")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit track order")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE streams SET updated_at = UTC_TIMESTAMP(6) WHERE id = ?`, stationID); err != nil {
		// Ordering is already saved; a stamp failure is not fatal.
		_ = err
	}
	s.audit(r, "radio.track.reorder", "stream", stationID, req)
	tracks, err := s.radioTracks(r.Context(), stationID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "order saved but could not reload tracks")
		return
	}
	writeData(w, http.StatusOK, tracks)
}

func (s *Server) handleDeleteRadioTrack(w http.ResponseWriter, r *http.Request) {
	trackID, err := pathIDParam(r, "trackID")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid track id")
		return
	}
	var stationID int64
	err = s.db.QueryRowContext(r.Context(), `SELECT stream_id FROM radio_tracks WHERE id = ?`, trackID).Scan(&stationID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "radio track not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load radio track")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM radio_tracks WHERE id = ?`, trackID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete radio track")
		return
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT id FROM radio_tracks WHERE stream_id = ? ORDER BY position, id`, stationID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not repack radio tracks")
		return
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for i, id := range ids {
		if _, err := tx.ExecContext(r.Context(), `UPDATE radio_tracks SET position = ? WHERE id = ?`, i+1, id); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not repack radio tracks")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit track deletion")
		return
	}
	s.audit(r, "radio.track.delete", "stream", stationID, map[string]any{"track_id": trackID})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// pathIDParam parses a named path value as a numeric id.
func pathIDParam(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}

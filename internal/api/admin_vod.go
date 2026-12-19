package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"xtream-rebuild/internal/domain"
)

// ---------------------------------------------------------------------------
// VOD (streams.type = 'vod' + vod_details)
// ---------------------------------------------------------------------------

const vodSelect = `
SELECT st.id, st.name, st.category_id, c.name, st.source_url, COALESCE(st.logo_url, ''), st.enabled,
       COALESCE(vd.container_extension, 'mp4'), COALESCE(vd.rating, 0), COALESCE(vd.rating_5based, 0),
       COALESCE(vd.plot, ''), COALESCE(vd.cast_list, ''), COALESCE(vd.director, ''),
       COALESCE(vd.genre, ''), COALESCE(vd.release_date, ''), COALESCE(vd.duration_secs, 0),
       COALESCE(vd.tmdb_id, ''), COALESCE(vd.youtube_trailer, ''), COALESCE(vd.backdrop_url, ''),
       COALESCE(vd.is_adult, 0), COALESCE(vd.added_at, st.created_at), st.created_at, st.updated_at
FROM streams st
LEFT JOIN vod_details vd ON vd.stream_id = st.id
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'vod'`

func scanVOD(sc interface{ Scan(...any) error }) (domain.VOD, error) {
	var v domain.VOD
	err := sc.Scan(&v.ID, &v.Name, &v.CategoryID, &v.CategoryName, &v.SourceURL, &v.LogoURL, &v.Enabled,
		&v.ContainerExtension, &v.Rating, &v.Rating5Based, &v.Plot, &v.Cast, &v.Director,
		&v.Genre, &v.ReleaseDate, &v.DurationSecs, &v.TmdbID, &v.YoutubeTrailer, &v.BackdropURL,
		&v.IsAdult, &v.AddedAt, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

func (s *Server) getVOD(ctx context.Context, id int64) (domain.VOD, error) {
	return scanVOD(s.db.QueryRowContext(ctx, vodSelect+` AND st.id = ?`, id))
}

func (s *Server) validateCategoryType(ctx context.Context, categoryID *int64, want string) bool {
	if categoryID == nil {
		return true
	}
	var ctype string
	if err := s.db.QueryRowContext(ctx, `SELECT type FROM categories WHERE id = ?`, *categoryID).Scan(&ctype); err != nil {
		return false
	}
	return ctype == want
}

func (s *Server) handleListVOD(w http.ResponseWriter, r *http.Request) {
	query := vodSelect
	args := []any{}
	if cat := r.URL.Query().Get("category_id"); cat != "" {
		if cid, err := strconv.ParseInt(cat, 10, 64); err == nil {
			query += ` AND st.category_id = ?`
			args = append(args, cid)
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		query += ` AND st.name LIKE ?`
		args = append(args, "%"+q+"%")
	}
	query += ` ORDER BY st.id DESC LIMIT 500`
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load vod")
		return
	}
	defer rows.Close()
	out := make([]domain.VOD, 0)
	for rows.Next() {
		v, err := scanVOD(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read vod")
			return
		}
		out = append(out, v)
	}
	writeData(w, http.StatusOK, out)
}

type vodReq struct {
	Name               string  `json:"name"`
	CategoryID         *int64  `json:"category_id"`
	SourceURL          string  `json:"source_url"`
	LogoURL            string  `json:"logo_url"`
	Enabled            *bool   `json:"enabled"`
	ContainerExtension string  `json:"container_extension"`
	Rating             float64 `json:"rating"`
	Rating5Based       float64 `json:"rating_5based"`
	Plot               string  `json:"plot"`
	Cast               string  `json:"cast"`
	Director           string  `json:"director"`
	Genre              string  `json:"genre"`
	ReleaseDate        string  `json:"release_date"`
	DurationSecs       int     `json:"duration_secs"`
	TmdbID             string  `json:"tmdb_id"`
	YoutubeTrailer     string  `json:"youtube_trailer"`
	BackdropURL        string  `json:"backdrop_url"`
	IsAdult            bool    `json:"is_adult"`
}

func (s *Server) handleCreateVOD(w http.ResponseWriter, r *http.Request) {
	var req vodReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.Name == "" || req.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and source_url are required")
		return
	}
	if !s.validateContentSourceURL("vod", req.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage("vod"))
		return
	}
	if !s.validateCategoryType(r.Context(), req.CategoryID, "vod") {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a vod category")
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(req.ContainerExtension)), ".")
	if ext == "" {
		ext = "mp4"
	}
	enabled := true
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
INSERT INTO streams (name, type, category_id, source_url, logo_url, enabled) VALUES (?, 'vod', ?, ?, ?, ?)`,
		req.Name, req.CategoryID, req.SourceURL, req.LogoURL, enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create vod")
		return
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO vod_details (stream_id, container_extension, rating, rating_5based, plot, cast_list, director, genre,
  release_date, duration_secs, tmdb_id, youtube_trailer, backdrop_url, is_adult, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))`,
		id, ext, req.Rating, req.Rating5Based, req.Plot, req.Cast, req.Director, req.Genre,
		req.ReleaseDate, req.DurationSecs, req.TmdbID, req.YoutubeTrailer, req.BackdropURL, req.IsAdult); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create vod details")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit vod")
		return
	}
	s.audit(r, "vod.create", "stream", id, map[string]any{"name": req.Name})
	v, err := s.getVOD(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "vod created but could not reload")
		return
	}
	writeData(w, http.StatusCreated, v)
}

type vodUpdateReq struct {
	Name               *string  `json:"name"`
	CategoryID         *int64   `json:"category_id"`
	SourceURL          *string  `json:"source_url"`
	LogoURL            *string  `json:"logo_url"`
	Enabled            *bool    `json:"enabled"`
	ContainerExtension *string  `json:"container_extension"`
	Rating             *float64 `json:"rating"`
	Rating5Based       *float64 `json:"rating_5based"`
	Plot               *string  `json:"plot"`
	Cast               *string  `json:"cast"`
	Director           *string  `json:"director"`
	Genre              *string  `json:"genre"`
	ReleaseDate        *string  `json:"release_date"`
	DurationSecs       *int     `json:"duration_secs"`
	TmdbID             *string  `json:"tmdb_id"`
	YoutubeTrailer     *string  `json:"youtube_trailer"`
	BackdropURL        *string  `json:"backdrop_url"`
	IsAdult            *bool    `json:"is_adult"`
}

func (s *Server) handleUpdateVOD(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid vod id")
		return
	}
	existing, err := s.getVOD(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "vod not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load vod")
		return
	}
	var req vodUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.CategoryID != nil {
		if !s.validateCategoryType(r.Context(), req.CategoryID, "vod") {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a vod category")
			return
		}
		existing.CategoryID = req.CategoryID
	}
	if req.SourceURL != nil {
		existing.SourceURL = strings.TrimSpace(*req.SourceURL)
	}
	if req.LogoURL != nil {
		existing.LogoURL = *req.LogoURL
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.ContainerExtension != nil {
		existing.ContainerExtension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(*req.ContainerExtension)), ".")
	}
	if req.Rating != nil {
		existing.Rating = *req.Rating
	}
	if req.Rating5Based != nil {
		existing.Rating5Based = *req.Rating5Based
	}
	if req.Plot != nil {
		existing.Plot = *req.Plot
	}
	if req.Cast != nil {
		existing.Cast = *req.Cast
	}
	if req.Director != nil {
		existing.Director = *req.Director
	}
	if req.Genre != nil {
		existing.Genre = *req.Genre
	}
	if req.ReleaseDate != nil {
		existing.ReleaseDate = *req.ReleaseDate
	}
	if req.DurationSecs != nil {
		existing.DurationSecs = *req.DurationSecs
	}
	if req.TmdbID != nil {
		existing.TmdbID = *req.TmdbID
	}
	if req.YoutubeTrailer != nil {
		existing.YoutubeTrailer = *req.YoutubeTrailer
	}
	if req.BackdropURL != nil {
		existing.BackdropURL = *req.BackdropURL
	}
	if req.IsAdult != nil {
		existing.IsAdult = *req.IsAdult
	}
	if existing.Name == "" || existing.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name and source_url are required")
		return
	}
	if !s.validateContentSourceURL("vod", existing.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage("vod"))
		return
	}
	if existing.ContainerExtension == "" {
		existing.ContainerExtension = "mp4"
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `
UPDATE streams SET name = ?, category_id = ?, source_url = ?, logo_url = ?, enabled = ? WHERE id = ?`,
		existing.Name, existing.CategoryID, existing.SourceURL, existing.LogoURL, existing.Enabled, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update vod")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO vod_details (stream_id, container_extension, rating, rating_5based, plot, cast_list, director, genre,
  release_date, duration_secs, tmdb_id, youtube_trailer, backdrop_url, is_adult)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE container_extension = VALUES(container_extension), rating = VALUES(rating),
  rating_5based = VALUES(rating_5based), plot = VALUES(plot), cast_list = VALUES(cast_list),
  director = VALUES(director), genre = VALUES(genre), release_date = VALUES(release_date),
  duration_secs = VALUES(duration_secs), tmdb_id = VALUES(tmdb_id), youtube_trailer = VALUES(youtube_trailer),
  backdrop_url = VALUES(backdrop_url), is_adult = VALUES(is_adult)`,
		id, existing.ContainerExtension, existing.Rating, existing.Rating5Based, existing.Plot, existing.Cast,
		existing.Director, existing.Genre, existing.ReleaseDate, existing.DurationSecs, existing.TmdbID,
		existing.YoutubeTrailer, existing.BackdropURL, existing.IsAdult); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update vod details")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit vod")
		return
	}
	s.audit(r, "vod.update", "stream", id, map[string]any{"name": existing.Name})
	v, _ := s.getVOD(r.Context(), id)
	writeData(w, http.StatusOK, v)
}

func (s *Server) handleDeleteVOD(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid vod id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM streams WHERE id = ? AND type = 'vod'`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete vod")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "vod not found")
		return
	}
	s.audit(r, "vod.delete", "stream", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// Series, seasons, episodes
// ---------------------------------------------------------------------------

const seriesSelect = `
SELECT se.id, se.name, se.category_id, c.name, se.cover_url, se.backdrop_url, COALESCE(se.plot, ''),
       COALESCE(se.cast_list, ''), se.director, se.genre, se.release_date, se.rating, se.rating_5based,
       se.youtube_trailer, se.episode_run_time, se.enabled,
       (SELECT COUNT(*) FROM seasons ss WHERE ss.series_id = se.id) AS season_count,
       (SELECT COUNT(*) FROM episodes e WHERE e.series_id = se.id) AS episode_count,
       se.created_at, se.updated_at
FROM series se LEFT JOIN categories c ON c.id = se.category_id`

func scanSeries(sc interface{ Scan(...any) error }) (domain.Series, error) {
	var se domain.Series
	err := sc.Scan(&se.ID, &se.Name, &se.CategoryID, &se.CategoryName, &se.CoverURL, &se.BackdropURL,
		&se.Plot, &se.Cast, &se.Director, &se.Genre, &se.ReleaseDate, &se.Rating, &se.Rating5Based,
		&se.YoutubeTrailer, &se.EpisodeRunTime, &se.Enabled, &se.SeasonCount, &se.EpisodeCount,
		&se.CreatedAt, &se.UpdatedAt)
	return se, err
}

func (s *Server) listSeriesAdmin(ctx context.Context, where string, args ...any) ([]domain.Series, error) {
	rows, err := s.db.QueryContext(ctx, seriesSelect+` `+where+` ORDER BY se.id DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Series, 0)
	for rows.Next() {
		se, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

func (s *Server) getSeriesAdmin(ctx context.Context, id int64) (domain.Series, error) {
	se, err := scanSeries(s.db.QueryRowContext(ctx, seriesSelect+` WHERE se.id = ?`, id))
	if err != nil {
		return se, err
	}
	seasons, err := s.listSeasons(ctx, id)
	if err != nil {
		return se, err
	}
	se.Seasons = seasons
	return se, nil
}

func (s *Server) listSeasons(ctx context.Context, seriesID int64) ([]domain.Season, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, series_id, season_number, name, COALESCE(overview, ''), air_date, cover_url, cover_big_url, created_at, updated_at
FROM seasons WHERE series_id = ? ORDER BY season_number, id`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Season, 0)
	for rows.Next() {
		var sn domain.Season
		if err := rows.Scan(&sn.ID, &sn.SeriesID, &sn.SeasonNumber, &sn.Name, &sn.Overview, &sn.AirDate,
			&sn.CoverURL, &sn.CoverBigURL, &sn.CreatedAt, &sn.UpdatedAt); err != nil {
			return nil, err
		}
		eps, err := s.listEpisodes(ctx, `series_id = ? AND season_number = ?`, seriesID, sn.SeasonNumber)
		if err != nil {
			return nil, err
		}
		sn.Episodes = eps
		out = append(out, sn)
	}
	return out, rows.Err()
}

func (s *Server) listEpisodes(ctx context.Context, where string, args ...any) ([]domain.Episode, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, series_id, season_id, season_number, episode_num, title, source_url, container_extension,
       COALESCE(plot, ''), duration_secs, rating, logo_url, enabled, added_at, created_at, updated_at
FROM episodes WHERE `+where+` ORDER BY season_number, episode_num, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.Episode, 0)
	for rows.Next() {
		var ep domain.Episode
		if err := rows.Scan(&ep.ID, &ep.SeriesID, &ep.SeasonID, &ep.SeasonNumber, &ep.EpisodeNum, &ep.Title,
			&ep.SourceURL, &ep.ContainerExtension, &ep.Plot, &ep.DurationSecs, &ep.Rating, &ep.LogoURL,
			&ep.Enabled, &ep.AddedAt, &ep.CreatedAt, &ep.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (s *Server) getEpisode(ctx context.Context, id int64) (domain.Episode, error) {
	eps, err := s.listEpisodes(ctx, `id = ?`, id)
	if err != nil {
		return domain.Episode{}, err
	}
	if len(eps) == 0 {
		return domain.Episode{}, sql.ErrNoRows
	}
	return eps[0], nil
}

func (s *Server) handleListSeries(w http.ResponseWriter, r *http.Request) {
	where := `WHERE 1 = 1`
	args := []any{}
	if cat := r.URL.Query().Get("category_id"); cat != "" {
		if cid, err := strconv.ParseInt(cat, 10, 64); err == nil {
			where += ` AND se.category_id = ?`
			args = append(args, cid)
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		where += ` AND se.name LIKE ?`
		args = append(args, "%"+q+"%")
	}
	list, err := s.listSeriesAdmin(r.Context(), where, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load series")
		return
	}
	writeData(w, http.StatusOK, list)
}

func (s *Server) handleGetSeries(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	se, err := s.getSeriesAdmin(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load series")
		return
	}
	writeData(w, http.StatusOK, se)
}

type seriesReq struct {
	Name           string  `json:"name"`
	CategoryID     *int64  `json:"category_id"`
	CoverURL       string  `json:"cover_url"`
	BackdropURL    string  `json:"backdrop_url"`
	Plot           string  `json:"plot"`
	Cast           string  `json:"cast"`
	Director       string  `json:"director"`
	Genre          string  `json:"genre"`
	ReleaseDate    string  `json:"release_date"`
	Rating         float64 `json:"rating"`
	Rating5Based   float64 `json:"rating_5based"`
	YoutubeTrailer string  `json:"youtube_trailer"`
	EpisodeRunTime string  `json:"episode_run_time"`
	Enabled        *bool   `json:"enabled"`
}

func (s *Server) handleCreateSeries(w http.ResponseWriter, r *http.Request) {
	var req seriesReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if !s.validateCategoryType(r.Context(), req.CategoryID, "series") {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a series category")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO series (name, category_id, cover_url, backdrop_url, plot, cast_list, director, genre,
  release_date, rating, rating_5based, youtube_trailer, episode_run_time, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Name, req.CategoryID, req.CoverURL, req.BackdropURL, req.Plot, req.Cast, req.Director,
		req.Genre, req.ReleaseDate, req.Rating, req.Rating5Based, req.YoutubeTrailer, req.EpisodeRunTime, enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create series")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "series.create", "series", id, map[string]any{"name": req.Name})
	se, _ := s.getSeriesAdmin(r.Context(), id)
	writeData(w, http.StatusCreated, se)
}

type seriesUpdateReq struct {
	Name           *string  `json:"name"`
	CategoryID     *int64   `json:"category_id"`
	CoverURL       *string  `json:"cover_url"`
	BackdropURL    *string  `json:"backdrop_url"`
	Plot           *string  `json:"plot"`
	Cast           *string  `json:"cast"`
	Director       *string  `json:"director"`
	Genre          *string  `json:"genre"`
	ReleaseDate    *string  `json:"release_date"`
	Rating         *float64 `json:"rating"`
	Rating5Based   *float64 `json:"rating_5based"`
	YoutubeTrailer *string  `json:"youtube_trailer"`
	EpisodeRunTime *string  `json:"episode_run_time"`
	Enabled        *bool    `json:"enabled"`
}

func (s *Server) handleUpdateSeries(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	existing, err := s.getSeriesAdmin(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load series")
		return
	}
	var req seriesUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.CategoryID != nil {
		if !s.validateCategoryType(r.Context(), req.CategoryID, "series") {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "category must be a series category")
			return
		}
		existing.CategoryID = req.CategoryID
	}
	if req.CoverURL != nil {
		existing.CoverURL = *req.CoverURL
	}
	if req.BackdropURL != nil {
		existing.BackdropURL = *req.BackdropURL
	}
	if req.Plot != nil {
		existing.Plot = *req.Plot
	}
	if req.Cast != nil {
		existing.Cast = *req.Cast
	}
	if req.Director != nil {
		existing.Director = *req.Director
	}
	if req.Genre != nil {
		existing.Genre = *req.Genre
	}
	if req.ReleaseDate != nil {
		existing.ReleaseDate = *req.ReleaseDate
	}
	if req.Rating != nil {
		existing.Rating = *req.Rating
	}
	if req.Rating5Based != nil {
		existing.Rating5Based = *req.Rating5Based
	}
	if req.YoutubeTrailer != nil {
		existing.YoutubeTrailer = *req.YoutubeTrailer
	}
	if req.EpisodeRunTime != nil {
		existing.EpisodeRunTime = *req.EpisodeRunTime
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if existing.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE series SET name = ?, category_id = ?, cover_url = ?, backdrop_url = ?, plot = ?, cast_list = ?,
  director = ?, genre = ?, release_date = ?, rating = ?, rating_5based = ?, youtube_trailer = ?,
  episode_run_time = ?, enabled = ? WHERE id = ?`,
		existing.Name, existing.CategoryID, existing.CoverURL, existing.BackdropURL, existing.Plot,
		existing.Cast, existing.Director, existing.Genre, existing.ReleaseDate, existing.Rating,
		existing.Rating5Based, existing.YoutubeTrailer, existing.EpisodeRunTime, existing.Enabled, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update series")
		return
	}
	s.audit(r, "series.update", "series", id, map[string]any{"name": existing.Name})
	se, _ := s.getSeriesAdmin(r.Context(), id)
	writeData(w, http.StatusOK, se)
}

func (s *Server) handleDeleteSeries(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM series WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete series")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	s.audit(r, "series.delete", "series", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type seasonReq struct {
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	AirDate      string `json:"air_date"`
	CoverURL     string `json:"cover_url"`
	CoverBigURL  string `json:"cover_big_url"`
}

func (s *Server) handleCreateSeason(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series WHERE id = ?`, id).Scan(&exists); err != nil || exists == 0 {
		writeError(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	var req seasonReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SeasonNumber <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "season_number must be positive")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO seasons (series_id, season_number, name, overview, air_date, cover_url, cover_big_url)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, req.SeasonNumber, req.Name, req.Overview, req.AirDate, req.CoverURL, req.CoverBigURL)
	if err != nil {
		writeError(w, http.StatusConflict, "conflict", "season number already exists for this series")
		return
	}
	sid, _ := res.LastInsertId()
	s.audit(r, "season.create", "season", sid, map[string]any{"series_id": id, "season_number": req.SeasonNumber})
	se, _ := s.getSeriesAdmin(r.Context(), id)
	writeData(w, http.StatusCreated, se)
}

type seasonUpdateReq struct {
	SeasonNumber *int    `json:"season_number"`
	Name         *string `json:"name"`
	Overview     *string `json:"overview"`
	AirDate      *string `json:"air_date"`
	CoverURL     *string `json:"cover_url"`
	CoverBigURL  *string `json:"cover_big_url"`
}

func (s *Server) handleUpdateSeason(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid season id")
		return
	}
	var (
		seriesID                                 int64
		seasonNumber                             int
		name, overview, airDate, cover, coverBig string
	)
	err = s.db.QueryRowContext(r.Context(), `
SELECT series_id, season_number, name, COALESCE(overview, ''), air_date, cover_url, cover_big_url
FROM seasons WHERE id = ?`, id).Scan(&seriesID, &seasonNumber, &name, &overview, &airDate, &cover, &coverBig)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "season not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load season")
		return
	}
	var req seasonUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SeasonNumber != nil {
		seasonNumber = *req.SeasonNumber
	}
	if req.Name != nil {
		name = *req.Name
	}
	if req.Overview != nil {
		overview = *req.Overview
	}
	if req.AirDate != nil {
		airDate = *req.AirDate
	}
	if req.CoverURL != nil {
		cover = *req.CoverURL
	}
	if req.CoverBigURL != nil {
		coverBig = *req.CoverBigURL
	}
	if seasonNumber <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "season_number must be positive")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE seasons SET season_number = ?, name = ?, overview = ?, air_date = ?, cover_url = ?, cover_big_url = ?
WHERE id = ?`, seasonNumber, name, overview, airDate, cover, coverBig, id); err != nil {
		writeError(w, http.StatusConflict, "conflict", "could not update season")
		return
	}
	s.audit(r, "season.update", "season", id, map[string]any{"series_id": seriesID})
	se, _ := s.getSeriesAdmin(r.Context(), seriesID)
	writeData(w, http.StatusOK, se)
}

func (s *Server) handleDeleteSeason(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid season id")
		return
	}
	var seriesID int64
	var seasonNumber int
	if err := s.db.QueryRowContext(r.Context(), `SELECT series_id, season_number FROM seasons WHERE id = ?`, id).Scan(&seriesID, &seasonNumber); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "season not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "server_error", "could not load season")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM episodes WHERE series_id = ? AND (season_id = ? OR season_number = ?)`, seriesID, id, seasonNumber); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete season episodes")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM seasons WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete season")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not commit")
		return
	}
	s.audit(r, "season.delete", "season", id, map[string]any{"series_id": seriesID})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type episodeReq struct {
	SeasonID           *int64  `json:"season_id"`
	SeasonNumber       int     `json:"season_number"`
	EpisodeNum         int     `json:"episode_num"`
	Title              string  `json:"title"`
	SourceURL          string  `json:"source_url"`
	ContainerExtension string  `json:"container_extension"`
	Plot               string  `json:"plot"`
	DurationSecs       int     `json:"duration_secs"`
	Rating             float64 `json:"rating"`
	LogoURL            string  `json:"logo_url"`
	Enabled            *bool   `json:"enabled"`
}

func (s *Server) handleCreateEpisode(w http.ResponseWriter, r *http.Request) {
	seriesID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM series WHERE id = ?`, seriesID).Scan(&exists); err != nil || exists == 0 {
		writeError(w, http.StatusNotFound, "not_found", "series not found")
		return
	}
	var req episodeReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.SeasonNumber <= 0 && req.SeasonID != nil {
		var sn int
		if err := s.db.QueryRowContext(r.Context(), `SELECT season_number FROM seasons WHERE id = ? AND series_id = ?`, *req.SeasonID, seriesID).Scan(&sn); err == nil {
			req.SeasonNumber = sn
		}
	}
	if req.SeasonNumber <= 0 || req.EpisodeNum <= 0 || req.Title == "" || req.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "season_number, episode_num, title and source_url are required")
		return
	}
	if !s.validateContentSourceURL("series", req.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage("series"))
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(req.ContainerExtension)), ".")
	if ext == "" {
		ext = "mp4"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	res, err := s.db.ExecContext(r.Context(), `
INSERT INTO episodes (series_id, season_id, season_number, episode_num, title, source_url, container_extension,
  plot, duration_secs, rating, logo_url, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		seriesID, req.SeasonID, req.SeasonNumber, req.EpisodeNum, req.Title, req.SourceURL, ext,
		req.Plot, req.DurationSecs, req.Rating, req.LogoURL, enabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create episode")
		return
	}
	eid, _ := res.LastInsertId()
	s.audit(r, "episode.create", "episode", eid, map[string]any{"series_id": seriesID})
	ep, _ := s.getEpisode(r.Context(), eid)
	writeData(w, http.StatusCreated, ep)
}

type episodeUpdateReq struct {
	SeasonID           *int64   `json:"season_id"`
	SeasonNumber       *int     `json:"season_number"`
	EpisodeNum         *int     `json:"episode_num"`
	Title              *string  `json:"title"`
	SourceURL          *string  `json:"source_url"`
	ContainerExtension *string  `json:"container_extension"`
	Plot               *string  `json:"plot"`
	DurationSecs       *int     `json:"duration_secs"`
	Rating             *float64 `json:"rating"`
	LogoURL            *string  `json:"logo_url"`
	Enabled            *bool    `json:"enabled"`
}

func (s *Server) handleUpdateEpisode(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid episode id")
		return
	}
	existing, err := s.getEpisode(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "episode not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load episode")
		return
	}
	var req episodeUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SeasonID != nil {
		existing.SeasonID = req.SeasonID
	}
	if req.SeasonNumber != nil {
		existing.SeasonNumber = *req.SeasonNumber
	}
	if req.EpisodeNum != nil {
		existing.EpisodeNum = *req.EpisodeNum
	}
	if req.Title != nil {
		existing.Title = strings.TrimSpace(*req.Title)
	}
	if req.SourceURL != nil {
		existing.SourceURL = strings.TrimSpace(*req.SourceURL)
	}
	if req.ContainerExtension != nil {
		existing.ContainerExtension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(*req.ContainerExtension)), ".")
	}
	if req.Plot != nil {
		existing.Plot = *req.Plot
	}
	if req.DurationSecs != nil {
		existing.DurationSecs = *req.DurationSecs
	}
	if req.Rating != nil {
		existing.Rating = *req.Rating
	}
	if req.LogoURL != nil {
		existing.LogoURL = *req.LogoURL
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if existing.SeasonNumber <= 0 || existing.EpisodeNum <= 0 || existing.Title == "" || existing.SourceURL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "season_number, episode_num, title and source_url are required")
		return
	}
	if !s.validateContentSourceURL("series", existing.SourceURL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", sourceValidationMessage("series"))
		return
	}
	if existing.ContainerExtension == "" {
		existing.ContainerExtension = "mp4"
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE episodes SET season_id = ?, season_number = ?, episode_num = ?, title = ?, source_url = ?,
  container_extension = ?, plot = ?, duration_secs = ?, rating = ?, logo_url = ?, enabled = ? WHERE id = ?`,
		existing.SeasonID, existing.SeasonNumber, existing.EpisodeNum, existing.Title, existing.SourceURL,
		existing.ContainerExtension, existing.Plot, existing.DurationSecs, existing.Rating, existing.LogoURL,
		existing.Enabled, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update episode")
		return
	}
	s.audit(r, "episode.update", "episode", id, map[string]any{"series_id": existing.SeriesID})
	ep, _ := s.getEpisode(r.Context(), id)
	writeData(w, http.StatusOK, ep)
}

func (s *Server) handleDeleteEpisode(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid episode id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM episodes WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete episode")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "episode not found")
		return
	}
	s.audit(r, "episode.delete", "episode", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

type bouquetSeriesReq struct {
	SeriesID int64 `json:"series_id"`
}

func (s *Server) handleAddBouquetSeries(w http.ResponseWriter, r *http.Request) {
	bouquetID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	var req bouquetSeriesReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.SeriesID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "series_id is required")
		return
	}
	if _, err := s.getBouquet(r.Context(), bouquetID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "bouquet not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load bouquet")
		return
	}
	if _, err := s.getSeriesAdmin(r.Context(), req.SeriesID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "series not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load series")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `INSERT IGNORE INTO bouquet_series (bouquet_id, series_id) VALUES (?, ?)`, bouquetID, req.SeriesID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not add series to bouquet")
		return
	}
	s.audit(r, "bouquet.add_series", "bouquet", bouquetID, map[string]any{"series_id": req.SeriesID})
	b, _ := s.getBouquet(r.Context(), bouquetID)
	writeData(w, http.StatusCreated, b)
}

func (s *Server) handleRemoveBouquetSeries(w http.ResponseWriter, r *http.Request) {
	bouquetID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid bouquet id")
		return
	}
	seriesID, err := strconv.ParseInt(r.PathValue("seriesID"), 10, 64)
	if err != nil || seriesID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid series id")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM bouquet_series WHERE bouquet_id = ? AND series_id = ?`, bouquetID, seriesID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not remove series from bouquet")
		return
	}
	s.audit(r, "bouquet.remove_series", "bouquet", bouquetID, map[string]any{"series_id": seriesID})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"math"
	"strconv"
	"time"
)

// ---------------------------------------------------------------------------
// Shared catalog queries used by player_api.php and panel_api.php
// ---------------------------------------------------------------------------

func b64(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func ratingString(v float64) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func (s *Server) liveCategories(ctx context.Context, sub *subscriberAuth) ([]map[string]any, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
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

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, parent int64
		var name string
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"category_id":   strconv.FormatInt(id, 10),
			"category_name": name,
			"parent_id":     parent,
		})
	}
	return out, rows.Err()
}

func (s *Server) liveStreams(ctx context.Context, sub *subscriberAuth, categoryID string) ([]map[string]any, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
	}
	query := `
SELECT st.id, st.name, COALESCE(st.logo_url, ''), COALESCE(st.epg_channel_id, ''),
       COALESCE(st.category_id, 0), st.created_at, COALESCE(c.sort_order, 0),
       COALESCE(st.tv_archive, 0), COALESCE(st.tv_archive_duration, 0)
FROM streams st
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'live' AND st.enabled = 1`
	args := []any{}
	if categoryID != "" {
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

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	num := 0
	for rows.Next() {
		var (
			id, categoryIDVal int64
			name, logo, epg   string
			added             time.Time
			sortOrder         int
			tvArchive         bool
			tvArchiveDays     int
		)
		if err := rows.Scan(&id, &name, &logo, &epg, &categoryIDVal, &added, &sortOrder, &tvArchive, &tvArchiveDays); err != nil {
			return nil, err
		}
		tvArchiveInt := 0
		if tvArchive {
			tvArchiveInt = 1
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
			"category_id":         strconv.FormatInt(categoryIDVal, 10),
			"custom_sid":          "",
			"tv_archive":          tvArchiveInt,
			"direct_source":       "",
			"tv_archive_duration": tvArchiveDays,
		})
	}
	return out, rows.Err()
}

func (s *Server) vodCategories(ctx context.Context, sub *subscriberAuth) ([]map[string]any, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
	}
	query := `
SELECT DISTINCT c.id, c.name, COALESCE(c.parent_id, 0)
FROM categories c
JOIN streams st ON st.category_id = c.id AND st.type = 'vod' AND st.enabled = 1`
	args := []any{}
	if restricted {
		query += `
JOIN bouquet_items bi ON bi.stream_id = st.id
JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id AND pb.package_id = ?`
		args = append(args, packageID)
	}
	query += ` WHERE c.type = 'vod' ORDER BY c.sort_order, c.name`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, parent int64
		var name string
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"category_id":   strconv.FormatInt(id, 10),
			"category_name": name,
			"parent_id":     parent,
		})
	}
	return out, rows.Err()
}

type vodStreamRow struct {
	ID                 int64
	Name               string
	Logo               string
	Rating             float64
	Rating5Based       float64
	Added              time.Time
	CategoryID         int64
	ContainerExtension string
}

func (s *Server) vodStreamRows(ctx context.Context, sub *subscriberAuth, categoryID string) ([]vodStreamRow, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
	}
	query := `
SELECT st.id, st.name, COALESCE(st.logo_url, ''), COALESCE(vd.rating, 0),
       COALESCE(vd.rating_5based, 0), COALESCE(vd.added_at, st.created_at),
       COALESCE(st.category_id, 0), COALESCE(vd.container_extension, 'mp4')
FROM streams st
LEFT JOIN vod_details vd ON vd.stream_id = st.id
LEFT JOIN categories c ON c.id = st.category_id
WHERE st.type = 'vod' AND st.enabled = 1`
	args := []any{}
	if categoryID != "" {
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

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]vodStreamRow, 0)
	for rows.Next() {
		var r vodStreamRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Logo, &r.Rating, &r.Rating5Based, &r.Added, &r.CategoryID, &r.ContainerExtension); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Server) vodStreams(ctx context.Context, sub *subscriberAuth, categoryID string) ([]map[string]any, error) {
	rows, err := s.vodStreamRows(ctx, sub, categoryID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for i, r := range rows {
		out = append(out, map[string]any{
			"num":                 i + 1,
			"name":                r.Name,
			"stream_type":         "movie",
			"stream_id":           r.ID,
			"stream_icon":         r.Logo,
			"rating":              ratingString(r.Rating),
			"rating_5based":       round2(r.Rating5Based),
			"added":               strconv.FormatInt(r.Added.Unix(), 10),
			"category_id":         strconv.FormatInt(r.CategoryID, 10),
			"container_extension": r.ContainerExtension,
			"custom_sid":          "",
			"direct_source":       "",
		})
	}
	return out, nil
}

func (s *Server) subscriberCanAccessVOD(ctx context.Context, sub *subscriberAuth, streamID int64) (bool, error) {
	var enabled bool
	var stype string
	err := s.db.QueryRowContext(ctx, `SELECT type, enabled FROM streams WHERE id = ?`, streamID).Scan(&stype, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stype != "vod" || !enabled {
		return false, nil
	}
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return false, err
	}
	if !restricted {
		return true, nil
	}
	var count int
	err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM bouquet_items bi
JOIN package_bouquets pb ON pb.bouquet_id = bi.bouquet_id
WHERE pb.package_id = ? AND bi.stream_id = ?`, packageID, streamID).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Server) seriesCategories(ctx context.Context, sub *subscriberAuth) ([]map[string]any, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
	}
	query := `
SELECT DISTINCT c.id, c.name, COALESCE(c.parent_id, 0)
FROM categories c
JOIN series se ON se.category_id = c.id AND se.enabled = 1`
	args := []any{}
	if restricted {
		query += `
JOIN bouquet_series bs ON bs.series_id = se.id
JOIN package_bouquets pb ON pb.bouquet_id = bs.bouquet_id AND pb.package_id = ?`
		args = append(args, packageID)
	}
	query += ` WHERE c.type = 'series' ORDER BY c.sort_order, c.name`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, parent int64
		var name string
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"category_id":   strconv.FormatInt(id, 10),
			"category_name": name,
			"parent_id":     parent,
		})
	}
	return out, rows.Err()
}

type seriesRowLite struct {
	ID             int64
	Name           string
	CategoryID     int64
	CoverURL       string
	BackdropURL    string
	Plot           string
	Cast           string
	Director       string
	Genre          string
	ReleaseDate    string
	Rating         float64
	Rating5Based   float64
	YoutubeTrailer string
	EpisodeRunTime string
	UpdatedAt      time.Time
}

func (s *Server) seriesRows(ctx context.Context, sub *subscriberAuth, categoryID string) ([]seriesRowLite, error) {
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return nil, err
	}
	query := `
SELECT se.id, se.name, COALESCE(se.category_id, 0), se.cover_url, se.backdrop_url,
       COALESCE(se.plot, ''), COALESCE(se.cast_list, ''), se.director, se.genre,
       se.release_date, se.rating, se.rating_5based, se.youtube_trailer, se.episode_run_time, se.updated_at
FROM series se
LEFT JOIN categories c ON c.id = se.category_id
WHERE se.enabled = 1`
	args := []any{}
	if categoryID != "" {
		if cid, err := strconv.ParseInt(categoryID, 10, 64); err == nil {
			query += ` AND se.category_id = ?`
			args = append(args, cid)
		}
	}
	if restricted {
		query += `
 AND se.id IN (
   SELECT bs.series_id FROM bouquet_series bs
   JOIN package_bouquets pb ON pb.bouquet_id = bs.bouquet_id
   WHERE pb.package_id = ?
 )`
		args = append(args, packageID)
	}
	query += ` ORDER BY c.sort_order, se.id`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]seriesRowLite, 0)
	for rows.Next() {
		var r seriesRowLite
		if err := rows.Scan(&r.ID, &r.Name, &r.CategoryID, &r.CoverURL, &r.BackdropURL,
			&r.Plot, &r.Cast, &r.Director, &r.Genre, &r.ReleaseDate, &r.Rating, &r.Rating5Based,
			&r.YoutubeTrailer, &r.EpisodeRunTime, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Server) seriesList(ctx context.Context, sub *subscriberAuth, categoryID string) ([]map[string]any, error) {
	rows, err := s.seriesRows(ctx, sub, categoryID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for i, r := range rows {
		backdrop := []string{}
		if r.BackdropURL != "" {
			backdrop = append(backdrop, r.BackdropURL)
		}
		out = append(out, map[string]any{
			"num":              i + 1,
			"name":             r.Name,
			"series_id":        r.ID,
			"cover":            r.CoverURL,
			"plot":             r.Plot,
			"cast":             r.Cast,
			"director":         r.Director,
			"genre":            r.Genre,
			"releaseDate":      r.ReleaseDate,
			"last_modified":    strconv.FormatInt(r.UpdatedAt.Unix(), 10),
			"rating":           ratingString(r.Rating),
			"rating_5based":    round2(r.Rating5Based),
			"backdrop_path":    backdrop,
			"youtube_trailer":  r.YoutubeTrailer,
			"episode_run_time": r.EpisodeRunTime,
			"category_id":      strconv.FormatInt(r.CategoryID, 10),
		})
	}
	return out, nil
}

func (s *Server) subscriberCanAccessSeries(ctx context.Context, sub *subscriberAuth, seriesID int64) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, `SELECT enabled FROM series WHERE id = ?`, seriesID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !enabled {
		return false, nil
	}
	restricted, packageID, err := s.subscriberStreamScope(ctx, sub)
	if err != nil {
		return false, err
	}
	if !restricted {
		return true, nil
	}
	var count int
	err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM bouquet_series bs
JOIN package_bouquets pb ON pb.bouquet_id = bs.bouquet_id
WHERE pb.package_id = ? AND bs.series_id = ?`, packageID, seriesID).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// epgListings builds legacy EPG listing objects (base64 title/description).
func (s *Server) epgListings(ctx context.Context, epgChannelID string, limit int, upcomingOnly bool) ([]map[string]any, error) {
	out := make([]map[string]any, 0)
	if epgChannelID == "" {
		return out, nil
	}
	query := `
SELECT id, title, COALESCE(description, ''), lang, start_at, stop_at
FROM epg_programmes WHERE epg_channel_id = ?`
	if upcomingOnly {
		query += ` AND stop_at >= UTC_TIMESTAMP(6) ORDER BY start_at ASC LIMIT ?`
	} else {
		query += ` ORDER BY start_at ASC LIMIT ?`
	}
	if limit <= 0 || limit > 2000 {
		limit = 2000
	}
	rows, err := s.db.QueryContext(ctx, query, epgChannelID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id                int64
			title, desc, lang string
			startAt, stopAt   time.Time
		)
		if err := rows.Scan(&id, &title, &desc, &lang, &startAt, &stopAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id":              strconv.FormatInt(id, 10),
			"epg_id":          "1",
			"title":           b64(title),
			"lang":            lang,
			"start":           startAt.UTC().Format("2006-01-02 15:04:05"),
			"end":             stopAt.UTC().Format("2006-01-02 15:04:05"),
			"description":     b64(desc),
			"channel_id":      epgChannelID,
			"start_timestamp": strconv.FormatInt(startAt.Unix(), 10),
			"stop_timestamp":  strconv.FormatInt(stopAt.Unix(), 10),
		})
	}
	return out, rows.Err()
}

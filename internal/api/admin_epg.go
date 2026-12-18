package api

import (
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"xtream-rebuild/internal/domain"
)

// ---------------------------------------------------------------------------
// EPG sources
// ---------------------------------------------------------------------------

const epgSourceSelect = `
SELECT id, name, url, last_imported_at, last_status, programme_count, channel_count, created_at, updated_at
FROM epg_sources`

func scanEPGSource(sc interface{ Scan(...any) error }) (domain.EPGSource, error) {
	var src domain.EPGSource
	err := sc.Scan(&src.ID, &src.Name, &src.URL, &src.LastImportedAt, &src.LastStatus,
		&src.ProgrammeCount, &src.ChannelCount, &src.CreatedAt, &src.UpdatedAt)
	return src, err
}

func (s *Server) getEPGSource(ctx context.Context, id int64) (domain.EPGSource, error) {
	return scanEPGSource(s.db.QueryRowContext(ctx, epgSourceSelect+` WHERE id = ?`, id))
}

func (s *Server) handleListEPGSources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), epgSourceSelect+` ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load epg sources")
		return
	}
	defer rows.Close()
	out := make([]domain.EPGSource, 0)
	for rows.Next() {
		src, err := scanEPGSource(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read epg sources")
			return
		}
		out = append(out, src)
	}
	writeData(w, http.StatusOK, out)
}

type epgSourceReq struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func validateEPGURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return true
}

func (s *Server) handleCreateEPGSource(w http.ResponseWriter, r *http.Request) {
	var req epgSourceReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.URL = strings.TrimSpace(req.URL)
	if req.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if !validateEPGURL(req.URL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "url must be http or https")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO epg_sources (name, url) VALUES (?, ?)`, req.Name, req.URL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not create epg source")
		return
	}
	id, _ := res.LastInsertId()
	s.audit(r, "epg_source.create", "epg_source", id, map[string]any{"name": req.Name, "url": req.URL})
	src, _ := s.getEPGSource(r.Context(), id)
	writeData(w, http.StatusCreated, src)
}

type epgSourceUpdateReq struct {
	Name *string `json:"name"`
	URL  *string `json:"url"`
}

func (s *Server) handleUpdateEPGSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid epg source id")
		return
	}
	existing, err := s.getEPGSource(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "epg source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load epg source")
		return
	}
	var req epgSourceUpdateReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.URL != nil {
		existing.URL = strings.TrimSpace(*req.URL)
	}
	if existing.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "name is required")
		return
	}
	if !validateEPGURL(existing.URL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "url must be http or https")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE epg_sources SET name = ?, url = ? WHERE id = ?`, existing.Name, existing.URL, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not update epg source")
		return
	}
	s.audit(r, "epg_source.update", "epg_source", id, map[string]any{"name": existing.Name})
	updated, _ := s.getEPGSource(r.Context(), id)
	writeData(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteEPGSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid epg source id")
		return
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM epg_sources WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete epg source")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "epg source not found")
		return
	}
	s.audit(r, "epg_source.delete", "epg_source", id, nil)
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ---------------------------------------------------------------------------
// XMLTV parsing and import
// ---------------------------------------------------------------------------

type xmltvChannel struct {
	ID           string   `xml:"id,attr"`
	DisplayNames []string `xml:"display-name"`
	Icon         struct {
		Src string `xml:"src,attr"`
	} `xml:"icon"`
}

type xmltvProgramme struct {
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Channel string `xml:"channel,attr"`
	Title   struct {
		Text string `xml:",chardata"`
		Lang string `xml:"lang,attr"`
	} `xml:"title"`
	Desc struct {
		Text string `xml:",chardata"`
		Lang string `xml:"lang,attr"`
	} `xml:"desc"`
}

func parseXMLTVTime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	for _, layout := range []string{"20060102150405 -0700", "20060102150405-0700", "20060102150405"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid xmltv time %q", v)
}

// importXMLTV streams an XMLTV document into the database, replacing
// programmes for every channel present in the document.
func (s *Server) importXMLTV(ctx context.Context, sourceID int64, body io.Reader) (channels int, programmes int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	dec := xml.NewDecoder(io.LimitReader(body, 256<<20))
	cleared := make(map[string]bool)
	upsertChannel, err := tx.PrepareContext(ctx, `
INSERT INTO epg_channels (source_id, xmltv_id, display_name, icon_url) VALUES (?, ?, ?, ?)
ON DUPLICATE KEY UPDATE source_id = VALUES(source_id),
  display_name = IF(VALUES(display_name) <> '', VALUES(display_name), display_name),
  icon_url = IF(VALUES(icon_url) <> '', VALUES(icon_url), icon_url)`)
	if err != nil {
		return 0, 0, err
	}
	defer upsertChannel.Close()

	insertProgramme, err := tx.PrepareContext(ctx, `
INSERT INTO epg_programmes (epg_channel_id, title, description, lang, start_at, stop_at)
VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer insertProgramme.Close()

	clearChannel := func(channelID string) error {
		if cleared[channelID] {
			return nil
		}
		cleared[channelID] = true
		_, err := tx.ExecContext(ctx, `DELETE FROM epg_programmes WHERE epg_channel_id = ?`, channelID)
		return err
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, 0, fmt.Errorf("xml parse: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "channel":
			var ch xmltvChannel
			if err := dec.DecodeElement(&ch, &se); err != nil {
				return 0, 0, fmt.Errorf("xml channel: %w", err)
			}
			id := strings.TrimSpace(ch.ID)
			if id == "" {
				continue
			}
			name := id
			if len(ch.DisplayNames) > 0 && strings.TrimSpace(ch.DisplayNames[0]) != "" {
				name = strings.TrimSpace(ch.DisplayNames[0])
			}
			if _, err := upsertChannel.ExecContext(ctx, sourceID, id, name, strings.TrimSpace(ch.Icon.Src)); err != nil {
				return 0, 0, err
			}
			channels++
		case "programme":
			var p xmltvProgramme
			if err := dec.DecodeElement(&p, &se); err != nil {
				return 0, 0, fmt.Errorf("xml programme: %w", err)
			}
			channelID := strings.TrimSpace(p.Channel)
			title := strings.TrimSpace(p.Title.Text)
			if channelID == "" || title == "" {
				continue
			}
			startAt, err1 := parseXMLTVTime(p.Start)
			stopAt, err2 := parseXMLTVTime(p.Stop)
			if err1 != nil || err2 != nil {
				continue
			}
			if err := clearChannel(channelID); err != nil {
				return 0, 0, err
			}
			lang := strings.TrimSpace(p.Title.Lang)
			if lang == "" {
				lang = strings.TrimSpace(p.Desc.Lang)
			}
			if _, err := insertProgramme.ExecContext(ctx, channelID, title, strings.TrimSpace(p.Desc.Text), lang, startAt, stopAt); err != nil {
				return 0, 0, err
			}
			programmes++
		}
	}

	var chCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM epg_channels WHERE source_id = ?`, sourceID).Scan(&chCount); err != nil {
		return 0, 0, err
	}
	var pCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM epg_programmes`).Scan(&pCount); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return channels, programmes, nil
}

func (s *Server) handleImportEPGSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid epg source id")
		return
	}
	src, err := s.getEPGSource(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "epg source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load epg source")
		return
	}
	if src.URL == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "epg source has no url")
		return
	}
	if !validateEPGURL(src.URL) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "url must be http or https")
		return
	}
	client := &http.Client{Timeout: 90 * time.Second}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, src.URL, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	req.Header.Set("User-Agent", "xtream-rebuild-epg/1.0")
	resp, err := client.Do(req)
	if err != nil {
		s.recordEPGImportFailure(r, id, "fetch failed: "+err.Error())
		writeError(w, http.StatusBadGateway, "fetch_failed", "could not fetch epg source")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("upstream status %d", resp.StatusCode)
		s.recordEPGImportFailure(r, id, msg)
		writeError(w, http.StatusBadGateway, "fetch_failed", msg)
		return
	}
	channels, programmes, err := s.importXMLTV(r.Context(), id, resp.Body)
	if err != nil {
		log.Printf("epg import failed for source %d: %v", id, err)
		s.recordEPGImportFailure(r, id, err.Error())
		writeError(w, http.StatusUnprocessableEntity, "import_failed", err.Error())
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
UPDATE epg_sources SET last_imported_at = UTC_TIMESTAMP(6), last_status = 'ok',
  programme_count = ?, channel_count = ? WHERE id = ?`, programmes, channels, id); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "imported but could not update source")
		return
	}
	s.audit(r, "epg_source.import", "epg_source", id, map[string]any{"channels": channels, "programmes": programmes})
	updated, _ := s.getEPGSource(r.Context(), id)
	writeData(w, http.StatusOK, map[string]any{
		"source":     updated,
		"channels":   channels,
		"programmes": programmes,
	})
}

func (s *Server) recordEPGImportFailure(r *http.Request, id int64, msg string) {
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, _ = s.db.ExecContext(r.Context(), `UPDATE epg_sources SET last_status = ? WHERE id = ?`, "error: "+msg, id)
	s.audit(r, "epg_source.import_failed", "epg_source", id, map[string]any{"error": msg})
}

// ---------------------------------------------------------------------------
// EPG channels / programmes (admin listing)
// ---------------------------------------------------------------------------

func (s *Server) handleListEPGChannels(w http.ResponseWriter, r *http.Request) {
	query := `
SELECT c.id, c.source_id, c.xmltv_id, c.display_name, c.icon_url,
       (SELECT COUNT(*) FROM epg_programmes p WHERE p.epg_channel_id = c.xmltv_id) AS programme_count,
       c.created_at, c.updated_at
FROM epg_channels c WHERE 1 = 1`
	args := []any{}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		query += ` AND (c.xmltv_id LIKE ? OR c.display_name LIKE ?)`
		args = append(args, "%"+q+"%", "%"+q+"%")
	}
	query += ` ORDER BY c.display_name, c.xmltv_id LIMIT 500`
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load epg channels")
		return
	}
	defer rows.Close()
	out := make([]domain.EPGChannel, 0)
	for rows.Next() {
		var ch domain.EPGChannel
		if err := rows.Scan(&ch.ID, &ch.SourceID, &ch.XmltvID, &ch.DisplayName, &ch.IconURL,
			&ch.ProgrammeCount, &ch.CreatedAt, &ch.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read epg channels")
			return
		}
		out = append(out, ch)
	}
	writeData(w, http.StatusOK, out)
}

func (s *Server) handleListEPGProgrammes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := `
SELECT p.id, p.epg_channel_id, p.title, COALESCE(p.description, ''), p.lang, p.start_at, p.stop_at
FROM epg_programmes p WHERE 1 = 1`
	args := []any{}
	if ch := strings.TrimSpace(q.Get("channel_id")); ch != "" {
		query += ` AND p.epg_channel_id = ?`
		args = append(args, ch)
	}
	if qText := strings.TrimSpace(q.Get("q")); qText != "" {
		query += ` AND (p.title LIKE ? OR p.epg_channel_id LIKE ?)`
		args = append(args, "%"+qText+"%", "%"+qText+"%")
	}
	order := ` ORDER BY p.start_at DESC LIMIT 500`
	if ch := strings.TrimSpace(q.Get("channel_id")); ch != "" {
		order = ` ORDER BY p.start_at ASC LIMIT 500`
	}
	rows, err := s.db.QueryContext(r.Context(), query+order, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not load programmes")
		return
	}
	defer rows.Close()
	out := make([]domain.EPGProgramme, 0)
	for rows.Next() {
		var p domain.EPGProgramme
		if err := rows.Scan(&p.ID, &p.EpgChannelID, &p.Title, &p.Description, &p.Lang, &p.StartAt, &p.StopAt); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not read programmes")
			return
		}
		out = append(out, p)
	}
	writeData(w, http.StatusOK, out)
}

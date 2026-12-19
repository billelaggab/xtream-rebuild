package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"xtream-rebuild/internal/auth"
	"xtream-rebuild/internal/platform/config"
)

type ctxKey string

const authKey ctxKey = "auth"

type AuthInfo struct {
	SessionID   int64
	StaffID     int64
	Username    string
	RoleID      int64
	RoleName    string
	Permissions []string
	CSRF        string
	ViaCookie   bool
}

type Server struct {
	db            *sql.DB
	cfg           config.Config
	mux           *http.ServeMux
	pw            *pwCache
	flood         *floodLimiter
	startedAt     time.Time
	authFailures  atomic.Uint64
	antiShareHits atomic.Uint64
	floodBlocks   atomic.Uint64
	// trustedProxies decides whether proxy headers may set the client IP.
	trustedProxies ipMatcher
	// media is the read-only server-side media library for VOD/series.
	media *mediaLibrary
}

func New(conn *sql.DB, cfg config.Config) *Server {
	trusted := cfg.TrustedProxies
	if trusted == nil {
		trusted = defaultTrustedProxies()
	}
	mediaExts := cfg.MediaExtensions
	if len(mediaExts) == 0 {
		mediaExts = config.DefaultMediaExtensions
	}
	s := &Server{
		db:             conn,
		cfg:            cfg,
		mux:            http.NewServeMux(),
		pw:             newPWCache(30 * time.Second),
		flood:          newFloodLimiter(time.Minute),
		startedAt:      time.Now(),
		trustedProxies: parseTrustedProxies(trusted),
		media:          newMediaLibrary(cfg.MediaRoots, mediaExts),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.logging(s.recoverer(s.securityHeaders(s.mux)))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	s.mux.HandleFunc("GET /readyz", s.handleReady)

	// Legacy-compatible client surface.
	s.mux.HandleFunc("GET /player_api.php", s.handlePlayerAPI)
	s.mux.HandleFunc("POST /player_api.php", s.handlePlayerAPI)
	s.mux.HandleFunc("GET /panel_api.php", s.handlePanelAPI)
	s.mux.HandleFunc("POST /panel_api.php", s.handlePanelAPI)
	s.mux.HandleFunc("GET /xmltv.php", s.handleXMLTV)
	s.mux.HandleFunc("GET /get.php", s.handleGetPlaylist)
	s.mux.HandleFunc("GET /live/{username}/{password}/{file}", s.handleLivePlaylist)
	s.mux.HandleFunc("GET /live/{username}/{password}/{streamID}/{segment}", s.handleLiveSegment)
	// Radio stations share the live HLS pipeline (streamd writes to hls/live/<id>).
	s.mux.HandleFunc("GET /radio/{username}/{password}/{file}", s.handleLivePlaylist)
	s.mux.HandleFunc("GET /radio/{username}/{password}/{streamID}/{segment}", s.handleLiveSegment)
	s.mux.HandleFunc("GET /movie/{username}/{password}/{file}", s.handleMoviePlay)
	s.mux.HandleFunc("HEAD /movie/{username}/{password}/{file}", s.handleMoviePlay)
	s.mux.HandleFunc("GET /series/{username}/{password}/{file}", s.handleSeriesPlay)
	s.mux.HandleFunc("HEAD /series/{username}/{password}/{file}", s.handleSeriesPlay)
	s.mux.HandleFunc("GET /timeshift/{username}/{password}/{duration}/{file}", s.handleTimeshiftPlaylist)
	s.mux.HandleFunc("HEAD /timeshift/{username}/{password}/{duration}/{file}", s.handleTimeshiftPlaylist)
	s.mux.HandleFunc("GET /timeshift/{username}/{password}/{duration}/{streamID}/{segment}", s.handleTimeshiftSegment)

	// Legacy client surface: Stalker/MAG and Enigma2.
	s.mux.HandleFunc("GET /portal.php", s.handlePortal)
	s.mux.HandleFunc("POST /portal.php", s.handlePortal)
	s.mux.HandleFunc("GET /enigma2.php", s.handleEnigma2)
	s.mux.HandleFunc("POST /enigma2.php", s.handleEnigma2)

	// Admin API: auth.
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.mux.Handle("POST /api/v1/auth/logout", s.requireAuth(http.HandlerFunc(s.handleLogout)))
	s.mux.Handle("GET /api/v1/auth/me", s.requireAuth(http.HandlerFunc(s.handleMe)))

	// Admin API: dashboard/sessions.
	s.mux.Handle("GET /api/v1/dashboard", s.protect(s.handleDashboard, "dashboard.read"))
	s.mux.Handle("GET /api/v1/sessions", s.protect(s.handleListSessions, "dashboard.read"))

	// Admin API: servers.
	s.mux.Handle("GET /api/v1/servers", s.protect(s.handleListServers, "servers.read"))
	s.mux.Handle("POST /api/v1/servers", s.protect(s.handleCreateServer, "servers.write"))
	s.mux.Handle("PUT /api/v1/servers/{id}", s.protect(s.handleUpdateServer, "servers.write"))
	s.mux.Handle("DELETE /api/v1/servers/{id}", s.protect(s.handleDeleteServer, "servers.write"))

	// Admin API: categories.
	s.mux.Handle("GET /api/v1/categories", s.protect(s.handleListCategories, "catalog.read"))
	s.mux.Handle("POST /api/v1/categories", s.protect(s.handleCreateCategory, "catalog.write"))
	s.mux.Handle("PUT /api/v1/categories/{id}", s.protect(s.handleUpdateCategory, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/categories/{id}", s.protect(s.handleDeleteCategory, "catalog.write"))

	// Admin API: streams.
	s.mux.Handle("GET /api/v1/streams", s.protect(s.handleListStreams, "catalog.read"))
	s.mux.Handle("POST /api/v1/streams", s.protect(s.handleCreateStream, "catalog.write"))
	s.mux.Handle("GET /api/v1/streams/{id}", s.protect(s.handleGetStream, "catalog.read"))
	s.mux.Handle("PUT /api/v1/streams/{id}", s.protect(s.handleUpdateStream, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/streams/{id}", s.protect(s.handleDeleteStream, "catalog.write"))
	s.mux.Handle("POST /api/v1/streams/{id}/start", s.protect(s.handleStartStream, "catalog.write"))
	s.mux.Handle("POST /api/v1/streams/{id}/stop", s.protect(s.handleStopStream, "catalog.write"))

	// Admin API: bouquets.
	s.mux.Handle("GET /api/v1/bouquets", s.protect(s.handleListBouquets, "catalog.read"))
	s.mux.Handle("POST /api/v1/bouquets", s.protect(s.handleCreateBouquet, "catalog.write"))
	s.mux.Handle("PUT /api/v1/bouquets/{id}", s.protect(s.handleUpdateBouquet, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/bouquets/{id}", s.protect(s.handleDeleteBouquet, "catalog.write"))
	s.mux.Handle("POST /api/v1/bouquets/{id}/items", s.protect(s.handleAddBouquetItem, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/bouquets/{id}/items/{streamID}", s.protect(s.handleRemoveBouquetItem, "catalog.write"))

	// Admin API: packages.
	s.mux.Handle("GET /api/v1/packages", s.protect(s.handleListPackages, "catalog.read"))
	s.mux.Handle("POST /api/v1/packages", s.protect(s.handleCreatePackage, "catalog.write"))
	s.mux.Handle("PUT /api/v1/packages/{id}", s.protect(s.handleUpdatePackage, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/packages/{id}", s.protect(s.handleDeletePackage, "catalog.write"))
	s.mux.Handle("POST /api/v1/packages/{id}/bouquets", s.protect(s.handleAddPackageBouquet, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/packages/{id}/bouquets/{bouquetID}", s.protect(s.handleRemovePackageBouquet, "catalog.write"))

	// Admin API: subscribers.
	s.mux.Handle("GET /api/v1/subscribers", s.protect(s.handleListSubscribers, "subscribers.read"))
	s.mux.Handle("POST /api/v1/subscribers", s.protect(s.handleCreateSubscriber, "subscribers.write"))
	s.mux.Handle("PUT /api/v1/subscribers/{id}", s.protect(s.handleUpdateSubscriber, "subscribers.write"))
	s.mux.Handle("DELETE /api/v1/subscribers/{id}", s.protect(s.handleDeleteSubscriber, "subscribers.write"))

	// Admin API: server-side media file browser for VOD/series.
	s.mux.Handle("GET /api/v1/media/roots", s.protect(s.handleMediaRoots, "catalog.read"))
	s.mux.Handle("GET /api/v1/media/browse", s.protect(s.handleMediaBrowse, "catalog.read"))

	// Admin API: artwork/audio uploads, served publicly from /uploads/.
	s.mux.HandleFunc("GET /uploads/{kind}/{name}", s.handleServeUpload)
	s.mux.Handle("POST /api/v1/uploads", s.protect(s.handleUpload, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/uploads/{kind}/{name}", s.protect(s.handleDeleteUpload, "catalog.write"))

	// Admin API: radio stations with ordered audio playlists.
	s.mux.Handle("GET /api/v1/radio", s.protect(s.handleListRadio, "radio.read"))
	s.mux.Handle("POST /api/v1/radio", s.protect(s.handleCreateRadio, "radio.write"))
	s.mux.Handle("GET /api/v1/radio/{id}", s.protect(s.handleGetRadio, "radio.read"))
	s.mux.Handle("PUT /api/v1/radio/{id}", s.protect(s.handleUpdateRadio, "radio.write"))
	s.mux.Handle("DELETE /api/v1/radio/{id}", s.protect(s.handleDeleteRadio, "radio.write"))
	s.mux.Handle("POST /api/v1/radio/{id}/tracks", s.protect(s.handleCreateRadioTrack, "radio.write"))
	s.mux.Handle("PUT /api/v1/radio/{id}/tracks/order", s.protect(s.handleReorderRadioTracks, "radio.write"))
	s.mux.Handle("DELETE /api/v1/radio/tracks/{trackID}", s.protect(s.handleDeleteRadioTrack, "radio.write"))

	// Admin API: VOD (streams of type vod + vod_details).
	s.mux.Handle("GET /api/v1/vod", s.protect(s.handleListVOD, "catalog.read"))
	s.mux.Handle("POST /api/v1/vod", s.protect(s.handleCreateVOD, "catalog.write"))
	s.mux.Handle("PUT /api/v1/vod/{id}", s.protect(s.handleUpdateVOD, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/vod/{id}", s.protect(s.handleDeleteVOD, "catalog.write"))

	// Admin API: series, seasons, episodes.
	s.mux.Handle("GET /api/v1/series", s.protect(s.handleListSeries, "catalog.read"))
	s.mux.Handle("POST /api/v1/series", s.protect(s.handleCreateSeries, "catalog.write"))
	s.mux.Handle("GET /api/v1/series/{id}", s.protect(s.handleGetSeries, "catalog.read"))
	s.mux.Handle("PUT /api/v1/series/{id}", s.protect(s.handleUpdateSeries, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/series/{id}", s.protect(s.handleDeleteSeries, "catalog.write"))
	s.mux.Handle("POST /api/v1/series/{id}/seasons", s.protect(s.handleCreateSeason, "catalog.write"))
	s.mux.Handle("PUT /api/v1/seasons/{id}", s.protect(s.handleUpdateSeason, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/seasons/{id}", s.protect(s.handleDeleteSeason, "catalog.write"))
	s.mux.Handle("POST /api/v1/series/{id}/episodes", s.protect(s.handleCreateEpisode, "catalog.write"))
	s.mux.Handle("PUT /api/v1/episodes/{id}", s.protect(s.handleUpdateEpisode, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/episodes/{id}", s.protect(s.handleDeleteEpisode, "catalog.write"))
	s.mux.Handle("POST /api/v1/bouquets/{id}/series", s.protect(s.handleAddBouquetSeries, "catalog.write"))
	s.mux.Handle("DELETE /api/v1/bouquets/{id}/series/{seriesID}", s.protect(s.handleRemoveBouquetSeries, "catalog.write"))

	// Admin API: EPG sources, channels and programmes.
	s.mux.Handle("GET /api/v1/epg/sources", s.protect(s.handleListEPGSources, "epg.read"))
	s.mux.Handle("POST /api/v1/epg/sources", s.protect(s.handleCreateEPGSource, "epg.write"))
	s.mux.Handle("PUT /api/v1/epg/sources/{id}", s.protect(s.handleUpdateEPGSource, "epg.write"))
	s.mux.Handle("DELETE /api/v1/epg/sources/{id}", s.protect(s.handleDeleteEPGSource, "epg.write"))
	s.mux.Handle("POST /api/v1/epg/sources/{id}/import", s.protect(s.handleImportEPGSource, "epg.write"))
	s.mux.Handle("GET /api/v1/epg/channels", s.protect(s.handleListEPGChannels, "epg.read"))
	s.mux.Handle("GET /api/v1/epg/programmes", s.protect(s.handleListEPGProgrammes, "epg.read"))

	// Admin API: roles.
	s.mux.Handle("GET /api/v1/roles", s.protect(s.handleListRoles, "roles.read"))
	s.mux.Handle("POST /api/v1/roles", s.protect(s.handleCreateRole, "roles.write"))
	s.mux.Handle("PUT /api/v1/roles/{id}", s.protect(s.handleUpdateRole, "roles.write"))
	s.mux.Handle("DELETE /api/v1/roles/{id}", s.protect(s.handleDeleteRole, "roles.write"))

	// Admin API: resellers.
	s.mux.Handle("GET /api/v1/resellers", s.protect(s.handleListResellers, "resellers.read"))
	s.mux.Handle("POST /api/v1/resellers", s.protect(s.handleCreateReseller, "resellers.write"))
	s.mux.Handle("PUT /api/v1/resellers/{id}", s.protect(s.handleUpdateReseller, "resellers.write"))
	s.mux.Handle("DELETE /api/v1/resellers/{id}", s.protect(s.handleDeleteReseller, "resellers.write"))
	s.mux.Handle("POST /api/v1/resellers/{id}/credits", s.protect(s.handleResellerCredits, "resellers.write"))
	s.mux.Handle("PUT /api/v1/resellers/{id}/packages", s.protect(s.handleResellerPackages, "resellers.write"))

	// Admin API: support tickets.
	s.mux.Handle("GET /api/v1/tickets", s.protect(s.handleListTickets, "tickets.read"))
	s.mux.Handle("POST /api/v1/tickets", s.protect(s.handleCreateTicket, "tickets.write"))
	s.mux.Handle("GET /api/v1/tickets/{id}", s.protect(s.handleGetTicket, "tickets.read"))
	s.mux.Handle("PUT /api/v1/tickets/{id}", s.protect(s.handleUpdateTicket, "tickets.write"))
	s.mux.Handle("POST /api/v1/tickets/{id}/messages", s.protect(s.handleCreateTicketMessage, "tickets.write"))

	// Admin API: settings.
	s.mux.Handle("GET /api/v1/settings", s.protect(s.handleGetSettings, "settings.read"))
	s.mux.Handle("PUT /api/v1/settings/{key}", s.protect(s.handlePutSetting, "settings.write"))

	// Internal streamd control plane.
	s.mux.Handle("GET /internal/streamd/desired", s.requireInternal(http.HandlerFunc(s.handleDesiredStreams)))
	s.mux.Handle("POST /internal/streamd/heartbeat", s.requireInternal(http.HandlerFunc(s.handleHeartbeat)))
	s.mux.Handle("POST /internal/streamd/events", s.requireInternal(http.HandlerFunc(s.handleStreamdEvents)))

	// Streaming auth hooks (nginx-rtmp / edge) and Prometheus metrics.
	s.mux.Handle("POST /stream-auth/play", s.requireInternal(http.HandlerFunc(s.handleStreamAuthPlay)))
	s.mux.Handle("POST /stream-auth/publish", s.requireInternal(http.HandlerFunc(s.handleStreamAuthPublish)))
	s.mux.HandleFunc("GET /metrics", s.handleMetrics)

	// Admin API: Phase 3 (LB telemetry, transcoding, devices, security, health).
	s.mux.Handle("GET /api/v1/servers/{id}", s.protect(s.handleGetServer, "servers.read"))
	s.mux.Handle("POST /api/v1/servers/{id}/test", s.protect(s.handleTestServer, "servers.read"))
	s.mux.Handle("GET /api/v1/transcoding", s.protect(s.handleListTranscoding, "settings.read"))
	s.mux.Handle("POST /api/v1/transcoding", s.protect(s.handleCreateTranscoding, "settings.write"))
	s.mux.Handle("PUT /api/v1/transcoding/{id}", s.protect(s.handleUpdateTranscoding, "settings.write"))
	s.mux.Handle("DELETE /api/v1/transcoding/{id}", s.protect(s.handleDeleteTranscoding, "settings.write"))
	s.mux.Handle("GET /api/v1/mag", s.protect(s.handleListMAG, "devices.read"))
	s.mux.Handle("POST /api/v1/mag", s.protect(s.handleCreateMAG, "devices.write"))
	s.mux.Handle("PUT /api/v1/mag/{id}", s.protect(s.handleUpdateMAG, "devices.write"))
	s.mux.Handle("DELETE /api/v1/mag/{id}", s.protect(s.handleDeleteMAG, "devices.write"))
	s.mux.Handle("GET /api/v1/enigma", s.protect(s.handleListEnigma, "devices.read"))
	s.mux.Handle("POST /api/v1/enigma", s.protect(s.handleCreateEnigma, "devices.write"))
	s.mux.Handle("PUT /api/v1/enigma/{id}", s.protect(s.handleUpdateEnigma, "devices.write"))
	s.mux.Handle("DELETE /api/v1/enigma/{id}", s.protect(s.handleDeleteEnigma, "devices.write"))
	s.mux.Handle("GET /api/v1/security/blocked", s.protect(s.handleListBlocked, "security.read"))
	s.mux.Handle("POST /api/v1/security/blocked", s.protect(s.handleCreateBlocked, "security.write"))
	s.mux.Handle("DELETE /api/v1/security/blocked/{id}", s.protect(s.handleDeleteBlocked, "security.write"))
	s.mux.Handle("GET /api/v1/security/events", s.protect(s.handleListSecurityEvents, "security.read"))
	s.mux.Handle("GET /api/v1/security/summary", s.protect(s.handleSecuritySummary, "security.read"))
	s.mux.Handle("GET /api/v1/health", s.protect(s.handleHealth, "dashboard.read"))
}

// RunMaintenance periodically archives stale viewing sessions until ctx is done.
func (s *Server) RunMaintenance(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			jobCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			s.archiveStaleSessions(jobCtx)
			cancel()
		}
	}
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "db_unavailable", "database is not reachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) protect(next http.HandlerFunc, perm string) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if perm != "" {
			info := currentAuth(r)
			if info == nil || !hasPermission(info.Permissions, perm) {
				writeError(w, http.StatusForbidden, "forbidden", "missing permission: "+perm)
				return
			}
		}
		next(w, r)
	}))
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		viaCookie := false

		if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
			token = strings.TrimSpace(h[7:])
		}
		if token == "" {
			if c, err := r.Cookie("xtream_session"); err == nil {
				token = c.Value
				viaCookie = true
			}
		}
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}

		var info AuthInfo
		var permsRaw []byte
		err := s.db.QueryRowContext(r.Context(), `
SELECT se.id, se.staff_id, se.csrf_token, st.username, st.role_id, ro.name, ro.permissions
FROM admin_sessions se
JOIN staff_accounts st ON st.id = se.staff_id
JOIN roles ro ON ro.id = st.role_id
WHERE se.token_hash = ? AND se.expires_at > UTC_TIMESTAMP(6) AND st.status = 'active'`,
			auth.HashToken(token),
		).Scan(&info.SessionID, &info.StaffID, &info.CSRF, &info.Username, &info.RoleID, &info.RoleName, &permsRaw)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired session")
			return
		}
		if err != nil {
			log.Printf("auth query error: %v", err)
			writeError(w, http.StatusInternalServerError, "server_error", "could not verify session")
			return
		}
		if err := json.Unmarshal(permsRaw, &info.Permissions); err != nil {
			info.Permissions = []string{}
		}
		info.ViaCookie = viaCookie

		if viaCookie && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			header := r.Header.Get("X-CSRF-Token")
			if subtle.ConstantTimeCompare([]byte(header), []byte(info.CSRF)) != 1 {
				writeError(w, http.StatusForbidden, "csrf_error", "invalid CSRF token")
				return
			}
		}

		ctx := context.WithValue(r.Context(), authKey, &info)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireInternal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Internal-Token")
		// nginx-rtmp hooks cannot set custom headers, so streaming auth hooks
		// accept the internal token as a query parameter instead.
		if token == "" && strings.HasPrefix(r.URL.Path, "/stream-auth/") {
			token = r.URL.Query().Get("internal_token")
		}
		if s.cfg.InternalToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.InternalToken)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid internal token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func currentAuth(r *http.Request) *AuthInfo {
	info, _ := r.Context().Value(authKey).(*AuthInfo)
	return info
}

func hasPermission(perms []string, required string) bool {
	for _, p := range perms {
		if p == "*" || p == required {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeData(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, map[string]any{"data": data})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is empty")
		}
		return err
	}
	return nil
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		log.Printf("%s %s -> %d (%d bytes, %s)", r.Method, r.URL.Path, sw.status, sw.bytes, time.Since(start).Round(time.Millisecond))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic handling %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				writeError(w, http.StatusInternalServerError, "server_error", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

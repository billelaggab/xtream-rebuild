package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Admin uploads: artwork images and radio audio files.
// Files are stored under <UPLOAD_DIR>/<kind>/<name> and served publicly from
// /uploads/<kind>/<name> (proxied by the edge to the API).
// ---------------------------------------------------------------------------

const (
	uploadKindArtwork = "artwork"
	uploadKindAudio   = "audio"
)

var uploadExts = map[string]map[string]bool{
	uploadKindArtwork: {"png": true, "jpg": true, "jpeg": true, "webp": true, "gif": true, "avif": true},
	uploadKindAudio:   {"mp3": true, "m4a": true, "aac": true, "flac": true, "ogg": true, "wav": true, "opus": true},
}

var uploadNameRE = regexp.MustCompile(`^[0-9]{10,}-[0-9a-f]{16}\.[a-z0-9]{2,5}$`)

var uploadMimeOverrides = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".avif": "image/avif",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".ogg":  "audio/ogg",
	".wav":  "audio/wav",
	".opus": "audio/ogg",
}

type uploadResult struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	URL  string `json:"url"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
}

func uploadKind(raw string) (string, bool) {
	kind := strings.ToLower(strings.TrimSpace(raw))
	if kind == "" {
		kind = uploadKindArtwork
	}
	if _, ok := uploadExts[kind]; !ok {
		return "", false
	}
	return kind, true
}

func (s *Server) maxUploadBytes() int64 {
	if s.cfg.MaxUploadBytes > 0 {
		return s.cfg.MaxUploadBytes
	}
	return 128 << 20
}

func (s *Server) uploadDir() string {
	if strings.TrimSpace(s.cfg.UploadDir) != "" {
		return s.cfg.UploadDir
	}
	return "./data/uploads"
}

func (s *Server) uploadFilePath(kind, name string) (string, bool) {
	if !uploadNameRE.MatchString(name) {
		return "", false
	}
	return filepath.Join(s.uploadDir(), kind, name), true
}

// handleUpload handles POST /api/v1/uploads?kind=artwork|audio (multipart).
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	kind, ok := uploadKind(r.URL.Query().Get("kind"))
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "kind must be artwork or audio")
		return
	}
	maxBytes := s.maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "expected multipart/form-data body")
		return
	}

	var saved *uploadResult
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "uploaded file exceeds the configured limit")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_upload", "could not read multipart body")
			return
		}
		filename := part.FileName()
		if filename == "" || part.FormName() != "file" {
			part.Close()
			continue
		}
		if saved != nil {
			part.Close()
			continue
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
		if !uploadExts[kind][ext] {
			part.Close()
			writeError(w, http.StatusUnprocessableEntity, "invalid_file_type", "file type is not allowed for "+kind)
			return
		}
		var rnd [8]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			part.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not allocate upload name")
			return
		}
		name := fmt.Sprintf("%d-%s.%s", time.Now().Unix(), hex.EncodeToString(rnd[:]), ext)
		dir := filepath.Join(s.uploadDir(), kind)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			part.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not prepare upload directory")
			return
		}
		dstPath := filepath.Join(dir, name)
		f, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			part.Close()
			writeError(w, http.StatusInternalServerError, "server_error", "could not store uploaded file")
			return
		}
		written, copyErr := io.Copy(f, io.LimitReader(part, maxBytes+1))
		closeErr := f.Close()
		part.Close()
		if copyErr != nil {
			_ = os.Remove(dstPath)
			var maxErr *http.MaxBytesError
			if errors.As(copyErr, &maxErr) || written > maxBytes {
				writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "uploaded file exceeds the configured limit")
				return
			}
			writeError(w, http.StatusBadRequest, "invalid_upload", "could not read uploaded file")
			return
		}
		if written > maxBytes {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "uploaded file exceeds the configured limit")
			return
		}
		if closeErr != nil {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusInternalServerError, "server_error", "could not finish writing uploaded file")
			return
		}
		relPath := "/uploads/" + kind + "/" + name
		contentType := uploadContentType(name)
		saved = &uploadResult{
			Kind: kind,
			Path: relPath,
			URL:  s.publicBaseURL(r) + relPath,
			Name: filename,
			Size: written,
			Mime: contentType,
		}
	}
	if saved == nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "multipart field \"file\" is required")
		return
	}
	s.audit(r, "upload.create", "upload", 0, map[string]any{
		"kind": saved.Kind, "path": saved.Path, "name": saved.Name, "size": saved.Size,
	})
	writeData(w, http.StatusCreated, saved)
}

func uploadContentType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := uploadMimeOverrides[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// handleServeUpload serves GET /uploads/{kind}/{name} publicly.
func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")
	if _, ok := uploadExts[kind]; !ok {
		http.NotFound(w, r)
		return
	}
	path, ok := s.uploadFilePath(kind, name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", uploadContentType(name))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// handleDeleteUpload removes a previously uploaded file.
func (s *Server) handleDeleteUpload(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")
	if _, ok := uploadExts[kind]; !ok {
		writeError(w, http.StatusNotFound, "not_found", "upload not found")
		return
	}
	path, ok := s.uploadFilePath(kind, name)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "upload not found")
		return
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "not_found", "upload not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "server_error", "could not delete upload")
		return
	}
	s.audit(r, "upload.delete", "upload", 0, map[string]any{"kind": kind, "name": name})
	writeData(w, http.StatusOK, map[string]bool{"deleted": true})
}

// uploadLocalName extracts the file name from a stored /uploads/<kind>/<name>
// path. It is used by the radio streamd integration tests and validation.
func uploadLocalName(source string) (kind, name string, ok bool) {
	trimmed := strings.TrimSpace(source)
	if i := strings.Index(trimmed, "/uploads/"); i >= 0 {
		trimmed = trimmed[i:]
	}
	if !strings.HasPrefix(trimmed, "/uploads/") {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(trimmed, "/uploads/"), "/")
	if len(parts) != 2 || !uploadNameRE.MatchString(parts[1]) {
		return "", "", false
	}
	if _, allowed := uploadExts[parts[0]]; !allowed {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// validateAudioSource accepts a remote/stream URL or a /uploads/audio path.
func validateAudioSource(source string) bool {
	s := strings.TrimSpace(source)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	for _, prefix := range []string{"http://", "https://", "rtsp://", "rtmp://", "udp://", "rtp://", "srt://"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	kind, _, ok := uploadLocalName(s)
	return ok && kind == uploadKindAudio
}

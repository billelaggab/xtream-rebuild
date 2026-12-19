package api

import (
	"errors"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"xtream-rebuild/internal/platform/config"
)

const maxMediaEntries = 2000

var (
	errMediaRootNotFound = errors.New("media root not found")
	errMediaNotFound     = errors.New("media path not found")
	errInvalidMediaPath  = errors.New("invalid media path")
	errMediaNotDir       = errors.New("not a directory")
	errMediaNotAllowed   = errors.New("media path is outside the configured roots")
)

// mediaLibrary exposes read-only access to server-side media directories and
// resolves local playback sources safely inside those directories.
type mediaLibrary struct {
	roots map[string]mediaRoot
	exts  map[string]bool
}

type mediaRoot struct {
	Key   string
	Label string
	Abs   string
}

type mediaRootInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

type mediaEntry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	IsDir     bool      `json:"is_dir"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"mod_time"`
	Extension string    `json:"extension,omitempty"`
	SourceURL string    `json:"source_url,omitempty"`
}

type mediaListing struct {
	Root      string       `json:"root"`
	Path      string       `json:"path"`
	Entries   []mediaEntry `json:"entries"`
	Truncated bool         `json:"truncated"`
}

func newMediaLibrary(roots map[string]string, extensions []string) *mediaLibrary {
	if len(extensions) == 0 {
		extensions = config.DefaultMediaExtensions
	}
	lib := &mediaLibrary{
		roots: make(map[string]mediaRoot, len(roots)),
		exts:  make(map[string]bool),
	}
	for key, dir := range roots {
		key = strings.TrimSpace(key)
		dir = strings.TrimSpace(dir)
		if key == "" || dir == "" {
			continue
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		lib.roots[key] = mediaRoot{Key: key, Label: key, Abs: filepath.Clean(abs)}
	}
	for _, ext := range extensions {
		ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
		if ext != "" {
			lib.exts[ext] = true
		}
	}
	return lib
}

func (lib *mediaLibrary) rootList() []mediaRootInfo {
	out := make([]mediaRootInfo, 0, len(lib.roots))
	for _, r := range lib.roots {
		out = append(out, mediaRootInfo{Key: r.Key, Label: r.Label, Path: r.Abs})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func (lib *mediaLibrary) canonicalRoot(rootKey string) (mediaRoot, error) {
	rootKey = strings.TrimSpace(rootKey)
	if rootKey == "" && len(lib.roots) == 1 {
		for k := range lib.roots {
			rootKey = k
		}
	}
	root, ok := lib.roots[rootKey]
	if !ok {
		return mediaRoot{}, errMediaRootNotFound
	}
	return root, nil
}

// resolve maps rootKey + a browser-relative path to a real filesystem path.
// It rejects ".." segments, absolute paths and symlinks that escape the root.
func (lib *mediaLibrary) resolve(rootKey, rel string) (rootReal, realPath, cleanRel string, err error) {
	root, err := lib.canonicalRoot(rootKey)
	if err != nil {
		return "", "", "", err
	}
	cleanRel, err = cleanMediaRel(rel)
	if err != nil {
		return "", "", "", err
	}
	rootReal, err = filepath.EvalSymlinks(root.Abs)
	if err != nil {
		return "", "", "", errMediaNotFound
	}
	rootReal, err = filepath.Abs(rootReal)
	if err != nil {
		return "", "", "", errMediaNotFound
	}
	target := rootReal
	if cleanRel != "" {
		target = filepath.Join(rootReal, filepath.FromSlash(cleanRel))
	}
	if !withinDir(rootReal, target) {
		return "", "", "", errInvalidMediaPath
	}
	realPath, err = filepath.EvalSymlinks(target)
	if err != nil {
		return "", "", "", errMediaNotFound
	}
	if !withinDir(rootReal, realPath) {
		return "", "", "", errInvalidMediaPath
	}
	return rootReal, realPath, cleanRel, nil
}

func (lib *mediaLibrary) browse(rootKey, rel string) (mediaListing, error) {
	root, err := lib.canonicalRoot(rootKey)
	if err != nil {
		return mediaListing{}, err
	}
	rootReal, dirReal, cleanRel, err := lib.resolve(root.Key, rel)
	if err != nil {
		return mediaListing{}, err
	}
	info, err := os.Stat(dirReal)
	if err != nil {
		return mediaListing{}, errMediaNotFound
	}
	if !info.IsDir() {
		return mediaListing{}, errMediaNotDir
	}
	dirents, err := os.ReadDir(dirReal)
	if err != nil {
		return mediaListing{}, err
	}
	listing := mediaListing{Root: root.Key, Path: cleanRel, Entries: make([]mediaEntry, 0, len(dirents))}
	for _, de := range dirents {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		entryReal, err := filepath.EvalSymlinks(filepath.Join(dirReal, name))
		if err != nil {
			continue
		}
		// Symlinks that point outside the configured root are hidden.
		if !withinDir(rootReal, entryReal) {
			continue
		}
		st, err := os.Stat(entryReal)
		if err != nil {
			continue
		}
		relPath := name
		if cleanRel != "" {
			relPath = path.Join(cleanRel, name)
		}
		entry := mediaEntry{Name: name, Path: relPath, IsDir: st.IsDir(), ModTime: st.ModTime().UTC()}
		if st.IsDir() {
			listing.Entries = append(listing.Entries, entry)
			continue
		}
		if !st.Mode().IsRegular() {
			continue
		}
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
		if !lib.exts[ext] {
			continue
		}
		entry.Size = st.Size()
		entry.Extension = ext
		entry.SourceURL = fileURL(entryReal)
		listing.Entries = append(listing.Entries, entry)
	}
	sort.SliceStable(listing.Entries, func(i, j int) bool {
		a, b := listing.Entries[i], listing.Entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
	if len(listing.Entries) > maxMediaEntries {
		listing.Entries = listing.Entries[:maxMediaEntries]
		listing.Truncated = true
	}
	return listing, nil
}

// resolveLocalSource resolves a file:// URI or absolute path to a real file
// path, enforcing that it stays inside one of the configured media roots.
func (lib *mediaLibrary) resolveLocalSource(source string) (string, error) {
	p, ok := localSourcePath(source)
	if !ok {
		return "", errMediaNotFound
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", errMediaNotFound
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errMediaNotFound
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", errMediaNotFound
	}
	if !info.Mode().IsRegular() {
		return "", errMediaNotAllowed
	}
	for _, root := range lib.roots {
		rootReal, err := filepath.EvalSymlinks(root.Abs)
		if err != nil {
			continue
		}
		if withinDir(rootReal, realPath) {
			return realPath, nil
		}
	}
	return "", errMediaNotAllowed
}

// serveLocalSource serves a local media file with Range support. It returns
// false when the source is not a local path so the caller can redirect.
func (s *Server) serveLocalSource(w http.ResponseWriter, r *http.Request, source string) bool {
	if !isLocalSource(source) {
		return false
	}
	realPath, err := s.media.resolveLocalSource(source)
	if err != nil {
		if errors.Is(err, errMediaNotAllowed) {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			http.Error(w, "Not found", http.StatusNotFound)
		}
		return true
	}
	serveMediaFile(w, r, realPath)
	return true
}

// cleanMediaRel normalizes a browser-supplied relative path and rejects any
// attempt to leave the root directory.
func cleanMediaRel(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if strings.ContainsRune(rel, 0) || strings.Contains(rel, ":") {
		return "", errInvalidMediaPath
	}
	rel = strings.ReplaceAll(rel, `\`, "/")
	rel = strings.TrimLeft(rel, "/")
	if rel == "" {
		return "", nil
	}
	parts := strings.Split(rel, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", errInvalidMediaPath
		}
		out = append(out, p)
	}
	return strings.Join(out, "/"), nil
}

func withinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isLocalSource reports whether a stored source_url refers to a server-side
// file (file:// URI or absolute path) rather than a remote URL.
func isLocalSource(source string) bool {
	s := strings.TrimSpace(source)
	if s == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(s), "file:") {
		return true
	}
	if strings.Contains(s, "://") {
		return false
	}
	return filepath.IsAbs(s)
}

func localSourcePath(source string) (string, bool) {
	s := strings.TrimSpace(source)
	if s == "" {
		return "", false
	}
	if strings.HasPrefix(strings.ToLower(s), "file:") {
		u, err := url.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "file") {
			return "", false
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", false
		}
		p := u.Path
		if p == "" {
			p = u.Opaque
		}
		if p == "" {
			return "", false
		}
		if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		return filepath.FromSlash(p), true
	}
	if strings.Contains(s, "://") {
		return "", false
	}
	if filepath.IsAbs(s) {
		return s, true
	}
	return "", false
}

// fileURL builds a file:// URI for an absolute local path.
func fileURL(abs string) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func mediaContentType(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	switch ext {
	case "mp4", "m4v":
		return "video/mp4"
	case "mkv":
		return "video/x-matroska"
	case "webm":
		return "video/webm"
	case "avi":
		return "video/x-msvideo"
	case "mov":
		return "video/quicktime"
	case "ts", "m2ts":
		return "video/mp2t"
	case "mpg", "mpeg":
		return "video/mpeg"
	case "wmv":
		return "video/x-ms-wmv"
	case "flv":
		return "video/x-flv"
	case "ogv":
		return "video/ogg"
	case "3gp":
		return "video/3gpp"
	case "mp3":
		return "audio/mpeg"
	case "m4a":
		return "audio/mp4"
	case "aac":
		return "audio/aac"
	case "flac":
		return "audio/flac"
	case "ogg", "oga":
		return "audio/ogg"
	case "wav":
		return "audio/wav"
	}
	if ct := mime.TypeByExtension("." + ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// serveMediaFile streams a local VOD/episode file with Range and HEAD support.
func serveMediaFile(w http.ResponseWriter, r *http.Request, filePath string) {
	info, err := os.Stat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
	w.Header().Set("Content-Type", mediaContentType(ext))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) handleMediaRoots(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, s.media.rootList())
}

func (s *Server) handleMediaBrowse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	listing, err := s.media.browse(q.Get("root"), q.Get("path"))
	if err != nil {
		switch {
		case errors.Is(err, errMediaRootNotFound):
			writeError(w, http.StatusNotFound, "not_found", "media root not found")
		case errors.Is(err, errInvalidMediaPath):
			writeError(w, http.StatusUnprocessableEntity, "invalid_path", "invalid media path")
		case errors.Is(err, errMediaNotDir):
			writeError(w, http.StatusUnprocessableEntity, "not_a_directory", "path is not a directory")
		case errors.Is(err, errMediaNotFound):
			writeError(w, http.StatusNotFound, "not_found", "directory not found")
		default:
			writeError(w, http.StatusInternalServerError, "server_error", "could not browse media")
		}
		return
	}
	writeData(w, http.StatusOK, listing)
}

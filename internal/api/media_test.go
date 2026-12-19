package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanMediaRel(t *testing.T) {
	okCases := map[string]string{
		"":                   "",
		".":                  "",
		"movies":             "movies",
		"/movies/action":     "movies/action",
		`movies\action\`:     "movies/action",
		"movies//action/./a": "movies/action/a",
	}
	for in, want := range okCases {
		got, err := cleanMediaRel(in)
		if err != nil || got != want {
			t.Errorf("cleanMediaRel(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
	badCases := []string{"..", "../etc", "movies/../../etc", `movies\..\..\etc`, "C:/Windows", "a\x00b"}
	for _, in := range badCases {
		if got, err := cleanMediaRel(in); err == nil {
			t.Errorf("cleanMediaRel(%q) = %q, want error", in, got)
		}
	}
}

func TestMediaBrowse(t *testing.T) {
	root := t.TempDir()
	action := filepath.Join(root, "movies", "action")
	if err := os.MkdirAll(action, 0o755); err != nil {
		t.Fatal(err)
	}
	movie := filepath.Join(action, "My Movie.mp4")
	if err := os.WriteFile(movie, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "movies", "notes.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "movies", ".hidden.mp4"), []byte("hidden"), 0o644); err != nil {
		t.Fatal(err)
	}

	lib := newMediaLibrary(map[string]string{"media": root}, nil)

	top, err := lib.browse("", "")
	if err != nil {
		t.Fatalf("browse root: %v", err)
	}
	if top.Root != "media" || top.Path != "" || len(top.Entries) != 1 || !top.Entries[0].IsDir || top.Entries[0].Name != "movies" {
		t.Fatalf("unexpected root listing: %+v", top)
	}

	sub, err := lib.browse("media", "movies/action")
	if err != nil {
		t.Fatalf("browse subdir: %v", err)
	}
	if len(sub.Entries) != 1 {
		t.Fatalf("expected one media file, got %+v", sub.Entries)
	}
	e := sub.Entries[0]
	if e.IsDir || e.Name != "My Movie.mp4" || e.Path != "movies/action/My Movie.mp4" || e.Extension != "mp4" || e.Size != 10 {
		t.Fatalf("unexpected entry: %+v", e)
	}
	if !strings.HasPrefix(e.SourceURL, "file://") {
		t.Fatalf("expected file:// source url, got %q", e.SourceURL)
	}
	// The generated URL must resolve back to the original file.
	resolved, err := lib.resolveLocalSource(e.SourceURL)
	if err != nil {
		t.Fatalf("resolve source: %v", err)
	}
	wantReal, _ := filepath.EvalSymlinks(movie)
	if resolved != wantReal {
		t.Fatalf("resolved %q, want %q", resolved, wantReal)
	}

	// notes.txt is filtered out by extension.
	files, err := lib.browse("media", "movies")
	if err != nil {
		t.Fatalf("browse movies: %v", err)
	}
	for _, en := range files.Entries {
		if en.Name == "notes.txt" || en.Name == ".hidden.mp4" {
			t.Fatalf("unexpected entry %q in listing", en.Name)
		}
	}

	if _, err := lib.browse("media", "../"); !errors.Is(err, errInvalidMediaPath) {
		t.Fatalf("expected invalid path for traversal, got %v", err)
	}
	if _, err := lib.browse("media", "movies/../../etc"); !errors.Is(err, errInvalidMediaPath) {
		t.Fatalf("expected invalid path for nested traversal, got %v", err)
	}
	if _, err := lib.browse("nope", ""); !errors.Is(err, errMediaRootNotFound) {
		t.Fatalf("expected root not found, got %v", err)
	}
	if _, err := lib.browse("media", "movies/action/My Movie.mp4"); !errors.Is(err, errMediaNotDir) {
		t.Fatalf("expected not a directory, got %v", err)
	}
	if _, err := lib.browse("media", "missing"); !errors.Is(err, errMediaNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestMediaRootsAreIsolated(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootA, "a.mp4"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootB, "b.mp4"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := newMediaLibrary(map[string]string{"a": rootA, "b": rootB}, nil)
	roots := lib.rootList()
	if len(roots) != 2 || roots[0].Key != "a" || roots[1].Key != "b" {
		t.Fatalf("unexpected roots: %+v", roots)
	}
	if _, err := lib.browse("a", "b.mp4"); err == nil {
		t.Fatal("file from another root must not be visible")
	}
	if _, err := lib.browse("b", "a.mp4"); err == nil {
		t.Fatal("file from another root must not be visible")
	}
}

func TestLocalSourceResolution(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	inside := filepath.Join(root, "movie.mkv")
	os.WriteFile(inside, []byte("video"), 0o644)
	out := filepath.Join(outside, "secret.mp4")
	os.WriteFile(out, []byte("secret"), 0o644)

	lib := newMediaLibrary(map[string]string{"media": root}, nil)

	// file:// URI built from the absolute path round-trips.
	u := fileURL(inside)
	p, ok := localSourcePath(u)
	if !ok || filepath.Clean(p) != filepath.Clean(inside) {
		t.Fatalf("file URL round-trip: %q -> (%q, %v), want %q", u, p, ok, inside)
	}
	// Plain absolute paths are also accepted.
	if got, err := lib.resolveLocalSource(inside); err != nil || got == "" {
		t.Fatalf("resolve absolute inside: %q, %v", got, err)
	}
	if _, err := lib.resolveLocalSource(out); !errors.Is(err, errMediaNotAllowed) {
		t.Fatalf("expected outside file to be rejected, got %v", err)
	}
	if _, err := lib.resolveLocalSource("file:///etc/passwd"); err == nil {
		t.Fatal("expected /etc/passwd to be rejected")
	}
	if isLocalSource("http://example.com/movie.mp4") {
		t.Fatal("remote URL must not be treated as local")
	}
	if !isLocalSource(u) || !isLocalSource(inside) {
		t.Fatal("file URL and absolute path must be local")
	}
	if _, ok := localSourcePath("file://remote-host/movie.mp4"); ok {
		t.Fatal("file URL with remote host must be rejected")
	}
}

func TestMediaSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.mp4"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		// Creating symlinks on Windows requires elevated privileges; skip when
		// not available instead of failing the suite.
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.mp4"), filepath.Join(root, "escape.mp4")); err != nil {
		t.Skipf("file symlinks unavailable: %v", err)
	}
	lib := newMediaLibrary(map[string]string{"media": root}, nil)

	top, err := lib.browse("media", "")
	if err != nil {
		t.Fatalf("browse root: %v", err)
	}
	for _, e := range top.Entries {
		if e.Name == "escape" || e.Name == "escape.mp4" {
			t.Fatalf("symlink escaping the root must not be listed: %+v", e)
		}
	}
	if _, err := lib.browse("media", "escape"); !errors.Is(err, errInvalidMediaPath) {
		t.Fatalf("expected symlink dir escape to be rejected, got %v", err)
	}
	if _, err := lib.resolveLocalSource(filepath.Join(root, "escape.mp4")); !errors.Is(err, errMediaNotAllowed) {
		t.Fatalf("expected symlink file escape to be rejected, got %v", err)
	}
}

func TestServeLocalSourceRange(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "movie.mp4")
	if err := os.WriteFile(file, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{media: newMediaLibrary(map[string]string{"media": root}, nil)}

	req := httptest.NewRequest(http.MethodGet, "/movie/u/p/1.mp4", nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	if !s.serveLocalSource(rec, req, fileURL(file)) {
		t.Fatal("expected local source to be served")
	}
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got := rec.Body.String(); got != "2345" {
		t.Fatalf("body = %q, want 2345", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Fatalf("content-type = %q", ct)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 2-5/10" {
		t.Fatalf("content-range = %q", cr)
	}

	// Remote URLs are left to the caller for redirect handling.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/movie/u/p/1.mp4", nil)
	if s.serveLocalSource(rec, req, "http://example.com/movie.mp4") {
		t.Fatal("remote source must not be served locally")
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("remote source should not write a body, got %q", rec.Body.String())
	}

	// Outside-root file is forbidden.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/movie/u/p/1.mp4", nil)
	outside := filepath.Join(t.TempDir(), "secret.mp4")
	os.WriteFile(outside, []byte("secret"), 0o644)
	if !s.serveLocalSource(rec, req, fileURL(outside)) {
		t.Fatal("local source should be handled")
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

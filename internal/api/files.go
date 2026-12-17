package api

import (
	"net/http"
	"os"
	"strings"
)

var osStat = os.Stat

// serveHLSFile streams an HLS playlist or segment with Range support.
// It rejects symlinks and anything that is not a regular file.
func serveHLSFile(w http.ResponseWriter, r *http.Request, path, contentType string) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasSuffix(path, ".m3u8") {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

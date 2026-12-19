package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr                   string
	DBDSN                  string
	MigrationsDir          string
	HLSDir                 string
	PublicHost             string
	PublicHTTPPort         string
	InternalToken          string
	BootstrapAdminUser     string
	BootstrapAdminPassword string
	SessionTTL             time.Duration
	// TrustedProxies lists CIDRs/IPs allowed to supply client IP headers
	// (X-Forwarded-For / X-Real-IP). Defaults to loopback only; set
	// TRUSTED_PROXIES=none to ignore proxy headers entirely.
	TrustedProxies []string
	// MediaRoots maps a short root key (used by the admin file browser) to a
	// directory on the server that holds VOD / series media files. Configured
	// with MEDIA_ROOTS (e.g. "movies=/media/movies,series=/media/series").
	MediaRoots map[string]string
	// MediaExtensions lists the allowed media file extensions (without dots,
	// lower case) shown in the file browser. Configured with MEDIA_EXTENSIONS.
	MediaExtensions []string
	// UploadDir is the writable directory for admin-uploaded artwork and
	// radio audio files. Configured with UPLOAD_DIR and exposed publicly under
	// /uploads/.
	UploadDir string
	// MaxUploadBytes caps a single uploaded file. Configured with
	// MAX_UPLOAD_BYTES (default 128 MiB).
	MaxUploadBytes int64
}

func Load() Config {
	return Config{
		Addr:                   env("API_ADDR", ":8080"),
		DBDSN:                  env("DB_DSN", "xtream:xtream@tcp(127.0.0.1:3306)/xtream?parseTime=true&multiStatements=true&charset=utf8mb4"),
		MigrationsDir:          env("MIGRATIONS_DIR", "migrations"),
		HLSDir:                 env("HLS_DIR", "./data/hls"),
		PublicHost:             os.Getenv("PUBLIC_HOST"),
		PublicHTTPPort:         env("PUBLIC_HTTP_PORT", "8080"),
		InternalToken:          env("INTERNAL_TOKEN", "dev-internal-token"),
		BootstrapAdminUser:     env("BOOTSTRAP_ADMIN_USER", "admin"),
		BootstrapAdminPassword: env("BOOTSTRAP_ADMIN_PASSWORD", "admin"),
		SessionTTL:             24 * time.Hour,
		TrustedProxies:         trustedProxyList(),
		MediaRoots:             mediaRootList(),
		MediaExtensions:        mediaExtensionList(),
		UploadDir:              env("UPLOAD_DIR", "./data/uploads"),
		MaxUploadBytes:         envInt64("MAX_UPLOAD_BYTES", 128<<20),
	}
}

func envInt64(key string, fallback int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

// DefaultMediaExtensions is the fallback allow-list of media file extensions
// shown by the server-side file browser when MEDIA_EXTENSIONS is unset.
var DefaultMediaExtensions = []string{
	"mp4", "m4v", "mkv", "avi", "mov", "webm", "ts", "m2ts", "mpg", "mpeg",
	"wmv", "flv", "ogv", "3gp", "mp3", "m4a", "aac", "flac", "ogg", "wav",
}

func mediaRootList() map[string]string {
	raw := strings.TrimSpace(os.Getenv("MEDIA_ROOTS"))
	if raw == "" {
		raw = "media=" + env("MEDIA_DIR", "./data/media")
	}
	out := make(map[string]string)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, path, ok := strings.Cut(part, "=")
		if !ok {
			key = filepath.Base(strings.TrimRight(part, `/\`))
			path = part
		}
		key = strings.TrimSpace(key)
		path = strings.TrimSpace(path)
		if key == "" || path == "" {
			continue
		}
		out[key] = path
	}
	return out
}

func mediaExtensionList() []string {
	raw := strings.TrimSpace(os.Getenv("MEDIA_EXTENSIONS"))
	if raw == "" {
		return append([]string(nil), DefaultMediaExtensions...)
	}
	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "."))
		if ext == "" || seen[ext] {
			continue
		}
		seen[ext] = true
		out = append(out, ext)
	}
	if len(out) == 0 {
		return append([]string(nil), DefaultMediaExtensions...)
	}
	return out
}

func trustedProxyList() []string {
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if raw == "" {
		return []string{"127.0.0.0/8", "::1/128"}
	}
	if strings.EqualFold(raw, "none") {
		// A non-nil sentinel tells the API to trust no proxy headers at all.
		return []string{"none"}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

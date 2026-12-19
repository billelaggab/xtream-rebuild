package config

import (
	"os"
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
	}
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

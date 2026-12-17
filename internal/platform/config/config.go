package config

import (
	"os"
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
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

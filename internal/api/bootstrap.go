package api

import (
	"context"
	"database/sql"
	"log"
	"strconv"

	"xtream-rebuild/internal/auth"
	"xtream-rebuild/internal/platform/config"
)

// Bootstrap ensures the default role, admin account and main server row exist.
func Bootstrap(ctx context.Context, conn *sql.DB, cfg config.Config) error {
	if _, err := conn.ExecContext(ctx, `INSERT IGNORE INTO roles (name, permissions) VALUES ('Admin', '["*"]')`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `
INSERT IGNORE INTO roles (name, permissions) VALUES
('Reseller', '["dashboard.read","catalog.read","subscribers.read","subscribers.write","tickets.read","tickets.write"]')`); err != nil {
		return err
	}

	var roleID int64
	if err := conn.QueryRowContext(ctx, `SELECT id FROM roles WHERE name = 'Admin'`).Scan(&roleID); err != nil {
		return err
	}

	var staffCount int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff_accounts`).Scan(&staffCount); err != nil {
		return err
	}
	if staffCount == 0 {
		hash, err := auth.HashPassword(cfg.BootstrapAdminPassword)
		if err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `
INSERT INTO staff_accounts (username, password_hash, role_id, status) VALUES (?, ?, ?, 'active')`,
			cfg.BootstrapAdminUser, hash, roleID); err != nil {
			return err
		}
		log.Printf("bootstrap: created staff account %q (change the default password in production)", cfg.BootstrapAdminUser)
	}

	host := cfg.PublicHost
	if host == "" {
		host = "localhost"
	}
	httpPort := 8080
	if p, err := strconv.Atoi(cfg.PublicHTTPPort); err == nil && p > 0 && p <= 65535 {
		httpPort = p
	}
	if _, err := conn.ExecContext(ctx, `
INSERT IGNORE INTO servers (id, name, host, http_port, https_port, rtmp_port, is_main, status)
VALUES (1, 'Main Server', ?, ?, 8443, 8880, 1, 'offline')`, host, httpPort); err != nil {
		return err
	}
	return nil
}

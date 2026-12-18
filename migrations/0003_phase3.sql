-- Xtream Rebuild: Phase 3 (LB scheduling, transcoding, TV archive, MAG/Enigma2, security, monitoring)
-- All timestamps are UTC.

-- ---------------------------------------------------------------------------
-- Multi-server load balancing: latest heartbeat metrics per server.
-- ---------------------------------------------------------------------------
ALTER TABLE servers
  ADD COLUMN cpu_percent DECIMAL(5,2) NOT NULL DEFAULT 0 AFTER status,
  ADD COLUMN load_avg DECIMAL(8,2) NOT NULL DEFAULT 0 AFTER cpu_percent,
  ADD COLUMN mem_percent DECIMAL(5,2) NOT NULL DEFAULT 0 AFTER load_avg,
  ADD COLUMN net_mbps DECIMAL(10,2) NOT NULL DEFAULT 0 AFTER mem_percent,
  ADD COLUMN active_streams INT UNSIGNED NOT NULL DEFAULT 0 AFTER net_mbps,
  ADD COLUMN active_clients INT UNSIGNED NOT NULL DEFAULT 0 AFTER active_streams,
  ADD COLUMN agent_version VARCHAR(64) NOT NULL DEFAULT '' AFTER active_clients,
  ADD COLUMN max_streams INT UNSIGNED NOT NULL DEFAULT 0 AFTER agent_version,
  ADD COLUMN weight INT UNSIGNED NOT NULL DEFAULT 1 AFTER max_streams,
  ADD KEY idx_servers_heartbeat (last_heartbeat_at);

-- ---------------------------------------------------------------------------
-- Stream lifecycle telemetry.
-- ---------------------------------------------------------------------------
ALTER TABLE stream_instances
  ADD COLUMN restart_count INT UNSIGNED NOT NULL DEFAULT 0 AFTER last_error,
  ADD COLUMN bitrate_kbps INT UNSIGNED NOT NULL DEFAULT 0 AFTER restart_count,
  ADD COLUMN source VARCHAR(1024) NOT NULL DEFAULT '' AFTER bitrate_kbps;

-- ---------------------------------------------------------------------------
-- Transcoding profiles.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS transcoding_profiles (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  name VARCHAR(128) NOT NULL,
  video_codec VARCHAR(32) NOT NULL DEFAULT 'libx264',
  audio_codec VARCHAR(32) NOT NULL DEFAULT 'aac',
  video_bitrate_kbps INT UNSIGNED NOT NULL DEFAULT 2000,
  audio_bitrate_kbps INT UNSIGNED NOT NULL DEFAULT 128,
  width INT UNSIGNED NOT NULL DEFAULT 0,
  height INT UNSIGNED NOT NULL DEFAULT 0,
  preset VARCHAR(32) NOT NULL DEFAULT 'veryfast',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_transcoding_profiles_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ---------------------------------------------------------------------------
-- Stream scheduling / transcoding / on-demand / TV archive.
-- ---------------------------------------------------------------------------
ALTER TABLE streams
  ADD COLUMN server_id BIGINT UNSIGNED NULL AFTER category_id,
  ADD COLUMN transcode_profile_id BIGINT UNSIGNED NULL AFTER server_id,
  ADD COLUMN on_demand TINYINT(1) NOT NULL DEFAULT 0 AFTER transcode_profile_id,
  ADD COLUMN tv_archive TINYINT(1) NOT NULL DEFAULT 0 AFTER on_demand,
  ADD COLUMN tv_archive_duration INT UNSIGNED NOT NULL DEFAULT 0 AFTER tv_archive,
  ADD KEY idx_streams_server (server_id),
  ADD KEY idx_streams_profile (transcode_profile_id),
  ADD CONSTRAINT fk_streams_server FOREIGN KEY (server_id) REFERENCES servers (id) ON DELETE SET NULL,
  ADD CONSTRAINT fk_streams_profile FOREIGN KEY (transcode_profile_id) REFERENCES transcoding_profiles (id) ON DELETE SET NULL;

-- ---------------------------------------------------------------------------
-- MAG / Stalker devices.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS mag_devices (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  subscriber_id BIGINT UNSIGNED NOT NULL,
  mac VARCHAR(32) NOT NULL,
  model VARCHAR(64) NOT NULL DEFAULT '',
  firmware VARCHAR(64) NOT NULL DEFAULT '',
  status ENUM('active','disabled') NOT NULL DEFAULT 'active',
  last_seen_at DATETIME(6) NULL,
  last_ip VARCHAR(64) NOT NULL DEFAULT '',
  last_ua VARCHAR(512) NOT NULL DEFAULT '',
  token_hash CHAR(64) NULL,
  token_expires_at DATETIME(6) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_mag_devices_mac (mac),
  KEY idx_mag_devices_subscriber (subscriber_id),
  KEY idx_mag_devices_token (token_hash),
  CONSTRAINT fk_mag_devices_subscriber FOREIGN KEY (subscriber_id) REFERENCES subscribers (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ---------------------------------------------------------------------------
-- Enigma2 devices.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS enigma_devices (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  subscriber_id BIGINT UNSIGNED NOT NULL,
  device_key VARCHAR(128) NOT NULL,
  name VARCHAR(128) NOT NULL DEFAULT '',
  status ENUM('active','disabled') NOT NULL DEFAULT 'active',
  last_seen_at DATETIME(6) NULL,
  last_ip VARCHAR(64) NOT NULL DEFAULT '',
  last_ua VARCHAR(512) NOT NULL DEFAULT '',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_enigma_devices_key (device_key),
  KEY idx_enigma_devices_subscriber (subscriber_id),
  CONSTRAINT fk_enigma_devices_subscriber FOREIGN KEY (subscriber_id) REFERENCES subscribers (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- ---------------------------------------------------------------------------
-- Security: blocked IPs/user agents and suspicious activity events.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS blocked_entities (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  kind ENUM('ip','ua') NOT NULL,
  pattern VARCHAR(512) NOT NULL,
  reason VARCHAR(255) NOT NULL DEFAULT '',
  expires_at DATETIME(6) NULL,
  created_by BIGINT UNSIGNED NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_blocked_entities_kind_pattern (kind, pattern(191)),
  KEY idx_blocked_entities_expires (expires_at),
  CONSTRAINT fk_blocked_entities_creator FOREIGN KEY (created_by) REFERENCES staff_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS security_events (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  subscriber_id BIGINT UNSIGNED NULL,
  kind VARCHAR(64) NOT NULL,
  client_ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(512) NOT NULL DEFAULT '',
  country VARCHAR(64) NOT NULL DEFAULT '',
  isp VARCHAR(128) NOT NULL DEFAULT '',
  stream_id BIGINT UNSIGNED NULL,
  detail VARCHAR(512) NOT NULL DEFAULT '',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_security_events_subscriber (subscriber_id),
  KEY idx_security_events_kind (kind, created_at),
  KEY idx_security_events_created (created_at),
  CONSTRAINT fk_security_events_subscriber FOREIGN KEY (subscriber_id) REFERENCES subscribers (id) ON DELETE SET NULL,
  CONSTRAINT fk_security_events_stream FOREIGN KEY (stream_id) REFERENCES streams (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Default security settings (all safe for single-client setups).
INSERT IGNORE INTO settings (setting_key, value) VALUES
  ('security.anti_share_enabled', 'true'),
  ('security.anti_share_max_ips', '2'),
  ('security.flood_limit_per_minute', '0'),
  ('security.block_message', '"Access denied"');

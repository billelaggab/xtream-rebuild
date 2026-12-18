-- Xtream Rebuild: Phase 4 (legacy migration tracking, idempotency keys)
-- All timestamps are UTC.

-- Legacy ID linkage so the legacy migration tool can be re-run safely
-- (INSERT ... WHERE legacy_id IS NULL / ON DUPLICATE KEY UPDATE).
ALTER TABLE roles
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_roles_legacy (legacy_id);

ALTER TABLE staff_accounts
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_staff_legacy (legacy_id);

ALTER TABLE categories
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_categories_legacy (legacy_id);

ALTER TABLE streams
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_streams_legacy (legacy_id);

ALTER TABLE bouquets
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_bouquets_legacy (legacy_id);

ALTER TABLE packages
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_packages_legacy (legacy_id);

ALTER TABLE subscribers
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_subscribers_legacy (legacy_id);

ALTER TABLE servers
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_servers_legacy (legacy_id);

ALTER TABLE transcoding_profiles
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_transcoding_profiles_legacy (legacy_id);

ALTER TABLE series
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_series_legacy (legacy_id);

ALTER TABLE episodes
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_episodes_legacy (legacy_id);

ALTER TABLE mag_devices
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_mag_devices_legacy (legacy_id);

ALTER TABLE enigma_devices
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_enigma_devices_legacy (legacy_id);

ALTER TABLE epg_sources
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_epg_sources_legacy (legacy_id);

ALTER TABLE epg_programmes
  ADD COLUMN legacy_id BIGINT UNSIGNED NULL AFTER id,
  ADD UNIQUE KEY uq_epg_programmes_legacy (legacy_id);

-- Audit trail of migration runs (apply mode only).
CREATE TABLE IF NOT EXISTS migration_runs (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  mode ENUM('dry-run','apply') NOT NULL,
  source_label VARCHAR(255) NOT NULL DEFAULT '',
  sections JSON NULL,
  warnings_count INT UNSIGNED NOT NULL DEFAULT 0,
  duration_ms INT UNSIGNED NOT NULL DEFAULT 0,
  started_at DATETIME(6) NOT NULL,
  finished_at DATETIME(6) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_migration_runs_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

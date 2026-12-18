-- Xtream Rebuild: Phase 2 (VOD, Series, EPG, roles/resellers, tickets)
-- All timestamps are UTC.

-- Reseller ownership on subscriber lines.
ALTER TABLE subscribers
  ADD COLUMN reseller_id BIGINT UNSIGNED NULL AFTER package_id,
  ADD KEY idx_subscribers_reseller (reseller_id),
  ADD CONSTRAINT fk_subscribers_reseller FOREIGN KEY (reseller_id) REFERENCES staff_accounts (id) ON DELETE SET NULL;

-- VOD metadata attached to a streams row of type 'vod'.
CREATE TABLE IF NOT EXISTS vod_details (
  stream_id BIGINT UNSIGNED NOT NULL,
  container_extension VARCHAR(16) NOT NULL DEFAULT 'mp4',
  rating DECIMAL(3,1) NOT NULL DEFAULT 0,
  rating_5based DECIMAL(3,2) NOT NULL DEFAULT 0,
  plot TEXT NULL,
  cast_list TEXT NULL,
  director VARCHAR(255) NOT NULL DEFAULT '',
  genre VARCHAR(255) NOT NULL DEFAULT '',
  release_date VARCHAR(32) NOT NULL DEFAULT '',
  duration_secs INT UNSIGNED NOT NULL DEFAULT 0,
  tmdb_id VARCHAR(64) NOT NULL DEFAULT '',
  youtube_trailer VARCHAR(255) NOT NULL DEFAULT '',
  backdrop_url VARCHAR(512) NOT NULL DEFAULT '',
  is_adult TINYINT(1) NOT NULL DEFAULT 0,
  added_at DATETIME(6) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (stream_id),
  CONSTRAINT fk_vod_details_stream FOREIGN KEY (stream_id) REFERENCES streams (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Series catalog.
CREATE TABLE IF NOT EXISTS series (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  name VARCHAR(255) NOT NULL,
  category_id BIGINT UNSIGNED NULL,
  cover_url VARCHAR(512) NOT NULL DEFAULT '',
  backdrop_url VARCHAR(512) NOT NULL DEFAULT '',
  plot TEXT NULL,
  cast_list TEXT NULL,
  director VARCHAR(255) NOT NULL DEFAULT '',
  genre VARCHAR(255) NOT NULL DEFAULT '',
  release_date VARCHAR(32) NOT NULL DEFAULT '',
  rating DECIMAL(3,1) NOT NULL DEFAULT 0,
  rating_5based DECIMAL(3,2) NOT NULL DEFAULT 0,
  youtube_trailer VARCHAR(255) NOT NULL DEFAULT '',
  episode_run_time VARCHAR(64) NOT NULL DEFAULT '',
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_series_category (category_id),
  KEY idx_series_enabled (enabled),
  CONSTRAINT fk_series_category FOREIGN KEY (category_id) REFERENCES categories (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS seasons (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  series_id BIGINT UNSIGNED NOT NULL,
  season_number INT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  overview TEXT NULL,
  air_date VARCHAR(32) NOT NULL DEFAULT '',
  cover_url VARCHAR(512) NOT NULL DEFAULT '',
  cover_big_url VARCHAR(512) NOT NULL DEFAULT '',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_seasons_series_number (series_id, season_number),
  CONSTRAINT fk_seasons_series FOREIGN KEY (series_id) REFERENCES series (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS episodes (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  series_id BIGINT UNSIGNED NOT NULL,
  season_id BIGINT UNSIGNED NULL,
  season_number INT NOT NULL,
  episode_num INT NOT NULL,
  title VARCHAR(255) NOT NULL,
  source_url TEXT NOT NULL,
  container_extension VARCHAR(16) NOT NULL DEFAULT 'mp4',
  plot TEXT NULL,
  duration_secs INT UNSIGNED NOT NULL DEFAULT 0,
  rating DECIMAL(3,1) NOT NULL DEFAULT 0,
  logo_url VARCHAR(512) NOT NULL DEFAULT '',
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  added_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_episodes_series (series_id),
  KEY idx_episodes_season (season_id),
  KEY idx_episodes_series_season_num (series_id, season_number, episode_num),
  CONSTRAINT fk_episodes_series FOREIGN KEY (series_id) REFERENCES series (id) ON DELETE CASCADE,
  CONSTRAINT fk_episodes_season FOREIGN KEY (season_id) REFERENCES seasons (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Series membership in bouquets (VOD uses streams/bouquet_items).
CREATE TABLE IF NOT EXISTS bouquet_series (
  bouquet_id BIGINT UNSIGNED NOT NULL,
  series_id BIGINT UNSIGNED NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (bouquet_id, series_id),
  KEY idx_bouquet_series_series (series_id),
  CONSTRAINT fk_bouquet_series_bouquet FOREIGN KEY (bouquet_id) REFERENCES bouquets (id) ON DELETE CASCADE,
  CONSTRAINT fk_bouquet_series_series FOREIGN KEY (series_id) REFERENCES series (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- EPG/XMLTV storage.
CREATE TABLE IF NOT EXISTS epg_sources (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  name VARCHAR(191) NOT NULL,
  url VARCHAR(512) NOT NULL DEFAULT '',
  last_imported_at DATETIME(6) NULL,
  last_status VARCHAR(255) NULL,
  programme_count INT UNSIGNED NOT NULL DEFAULT 0,
  channel_count INT UNSIGNED NOT NULL DEFAULT 0,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS epg_channels (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  source_id BIGINT UNSIGNED NULL,
  xmltv_id VARCHAR(191) NOT NULL,
  display_name VARCHAR(255) NOT NULL DEFAULT '',
  icon_url VARCHAR(512) NOT NULL DEFAULT '',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uq_epg_channels_xmltv (xmltv_id),
  KEY idx_epg_channels_source (source_id),
  KEY idx_epg_channels_name (display_name),
  CONSTRAINT fk_epg_channels_source FOREIGN KEY (source_id) REFERENCES epg_sources (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS epg_programmes (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  epg_channel_id VARCHAR(191) NOT NULL,
  title VARCHAR(512) NOT NULL,
  description TEXT NULL,
  lang VARCHAR(16) NOT NULL DEFAULT '',
  start_at DATETIME(6) NOT NULL,
  stop_at DATETIME(6) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_epg_programmes_channel_start (epg_channel_id, start_at),
  KEY idx_epg_programmes_start (start_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Support tickets.
CREATE TABLE IF NOT EXISTS tickets (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  subscriber_id BIGINT UNSIGNED NULL,
  staff_id BIGINT UNSIGNED NULL,
  subject VARCHAR(255) NOT NULL,
  status ENUM('open','answered','closed') NOT NULL DEFAULT 'open',
  priority ENUM('low','normal','high') NOT NULL DEFAULT 'normal',
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_tickets_subscriber (subscriber_id),
  KEY idx_tickets_staff (staff_id),
  KEY idx_tickets_status (status),
  CONSTRAINT fk_tickets_subscriber FOREIGN KEY (subscriber_id) REFERENCES subscribers (id) ON DELETE SET NULL,
  CONSTRAINT fk_tickets_staff FOREIGN KEY (staff_id) REFERENCES staff_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS ticket_messages (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  ticket_id BIGINT UNSIGNED NOT NULL,
  sender ENUM('subscriber','staff') NOT NULL,
  staff_id BIGINT UNSIGNED NULL,
  body TEXT NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_ticket_messages_ticket (ticket_id, created_at),
  KEY idx_ticket_messages_staff (staff_id),
  CONSTRAINT fk_ticket_messages_ticket FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE CASCADE,
  CONSTRAINT fk_ticket_messages_staff FOREIGN KEY (staff_id) REFERENCES staff_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Package allowances for resellers and credit ledger.
CREATE TABLE IF NOT EXISTS reseller_packages (
  reseller_id BIGINT UNSIGNED NOT NULL,
  package_id BIGINT UNSIGNED NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (reseller_id, package_id),
  KEY idx_reseller_packages_package (package_id),
  CONSTRAINT fk_reseller_packages_reseller FOREIGN KEY (reseller_id) REFERENCES staff_accounts (id) ON DELETE CASCADE,
  CONSTRAINT fk_reseller_packages_package FOREIGN KEY (package_id) REFERENCES packages (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS credit_transactions (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  staff_id BIGINT UNSIGNED NOT NULL,
  delta DECIMAL(12,2) NOT NULL,
  balance_after DECIMAL(12,2) NOT NULL,
  reason VARCHAR(255) NOT NULL DEFAULT '',
  actor_staff_id BIGINT UNSIGNED NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_credit_transactions_staff (staff_id, created_at),
  KEY idx_credit_transactions_actor (actor_staff_id),
  CONSTRAINT fk_credit_transactions_staff FOREIGN KEY (staff_id) REFERENCES staff_accounts (id) ON DELETE CASCADE,
  CONSTRAINT fk_credit_transactions_actor FOREIGN KEY (actor_staff_id) REFERENCES staff_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

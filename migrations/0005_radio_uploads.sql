-- Xtream Rebuild: Radio module (stations share the streams table) and ordered
-- audio playlists for uploaded radio tracks.
-- All timestamps are UTC.

ALTER TABLE categories
  MODIFY COLUMN type ENUM('live','vod','series','radio') NOT NULL DEFAULT 'live';

ALTER TABLE streams
  MODIFY COLUMN type ENUM('live','vod','series','radio') NOT NULL DEFAULT 'live';

CREATE TABLE IF NOT EXISTS radio_tracks (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  stream_id BIGINT UNSIGNED NOT NULL,
  position INT UNSIGNED NOT NULL DEFAULT 1,
  title VARCHAR(255) NOT NULL DEFAULT '',
  source_url VARCHAR(1024) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY idx_radio_tracks_stream (stream_id, position),
  CONSTRAINT fk_radio_tracks_stream FOREIGN KEY (stream_id) REFERENCES streams (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

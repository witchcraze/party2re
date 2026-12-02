-- 156_server_side_screenshots.sql: Replace client-authored photo columns with server-side captures and add public screenshot feed.

ALTER TABLE character_photos
    ADD COLUMN IF NOT EXISTS capture_json JSON NULL,
    DROP COLUMN IF EXISTS title,
    DROP COLUMN IF EXISTS location,
    DROP COLUMN IF EXISTS image_url,
    DROP COLUMN IF EXISTS caption,
    DROP COLUMN IF EXISTS metadata;

ALTER TABLE contest_entries
    ADD COLUMN IF NOT EXISTS capture_json JSON NULL,
    DROP COLUMN IF EXISTS image_url,
    DROP COLUMN IF EXISTS caption;

ALTER TABLE contest_legends
    ADD COLUMN IF NOT EXISTS capture_json JSON NULL,
    DROP COLUMN IF EXISTS image_url,
    DROP COLUMN IF EXISTS caption;

CREATE TABLE IF NOT EXISTS screenshot_feed (
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    id CHAR(32) NOT NULL UNIQUE,
    capture_json JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    INDEX idx_screenshot_feed_seq (seq DESC)
);

INSERT IGNORE INTO schema_migrations (version) VALUES ('156_server_side_screenshots');

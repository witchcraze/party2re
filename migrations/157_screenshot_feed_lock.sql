-- Serializes concurrent public screenshot feed appends and cap enforcement.
CREATE TABLE IF NOT EXISTS screenshot_feed_lock (
    id TINYINT NOT NULL PRIMARY KEY
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
INSERT IGNORE INTO screenshot_feed_lock (id) VALUES (1);

INSERT IGNORE INTO schema_migrations (version) VALUES ('157_screenshot_feed_lock');

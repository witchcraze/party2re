-- The timed training prototype had no legacy counterpart or production entry point (#2712).
DROP TABLE IF EXISTS activities;
INSERT IGNORE INTO schema_migrations (version) VALUES ('152_drop_activities');

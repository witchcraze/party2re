-- Remove unused player notification inbox table (#4250).
DROP TABLE IF EXISTS player_notifications;

INSERT IGNORE INTO schema_migrations (version) VALUES ('178_drop_player_notifications');

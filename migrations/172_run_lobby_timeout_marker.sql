-- 172_run_lobby_timeout_marker.sql: Durable waiting-lobby timeout settlement marker on runs (Issue #3551).
ALTER TABLE runs ADD COLUMN IF NOT EXISTS lobby_timed_out_at DATETIME(6) NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('172_run_lobby_timeout_marker');

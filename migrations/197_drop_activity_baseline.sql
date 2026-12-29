-- A rollout baseline now counts as a save at its recorded instant (#4960).
ALTER TABLE character_activity DROP COLUMN is_baseline;

INSERT IGNORE INTO schema_migrations (version) VALUES ('197_drop_activity_baseline');

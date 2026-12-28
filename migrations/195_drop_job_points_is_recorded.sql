-- Every saved SP is now a job record (#4818).
DELETE FROM character_job_points WHERE NOT is_recorded;
ALTER TABLE character_job_points DROP COLUMN is_recorded;

INSERT IGNORE INTO schema_migrations (version) VALUES ('195_drop_job_points_is_recorded');

-- Weekly job-change board values, recorded at the latest change of the week (#3670, #3893).
ALTER TABLE weekly_job_changes
    ADD COLUMN IF NOT EXISTS guild_name VARCHAR(64) NOT NULL DEFAULT '' AFTER change_count,
    ADD COLUMN IF NOT EXISTS color VARCHAR(16) NOT NULL DEFAULT '' AFTER guild_name,
    ADD COLUMN IF NOT EXISTS icon VARCHAR(64) NOT NULL DEFAULT '' AFTER color;

INSERT IGNORE INTO schema_migrations (version) VALUES ('177_weekly_job_change_display');

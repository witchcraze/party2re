CREATE TABLE IF NOT EXISTS guild_point_decay_runs (
    scheduled_date DATE NOT NULL PRIMARY KEY
);

INSERT IGNORE INTO schema_migrations (version) VALUES ('168_guild_point_decay_runs');

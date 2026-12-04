ALTER TABLE gvg_standings
    DROP COLUMN IF EXISTS wins,
    DROP COLUMN IF EXISTS losses,
    DROP COLUMN IF EXISTS draws,
    DROP COLUMN IF EXISTS victory_points;

INSERT IGNORE INTO schema_migrations (version) VALUES ('159_drop_gvg_standings_counters');

ALTER TABLE guild_decorations
    ADD COLUMN IF NOT EXISTS ordinal INT NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('174_guild_decoration_ordinal');

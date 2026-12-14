-- characters.name is the only login name (#3736).
ALTER TABLE players
    DROP COLUMN IF EXISTS username;

INSERT IGNORE INTO schema_migrations (version) VALUES ('176_drop_players_username');

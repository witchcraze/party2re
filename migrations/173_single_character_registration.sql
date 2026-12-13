ALTER TABLE players
    MODIFY username VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL;

ALTER TABLE characters
    ADD UNIQUE INDEX IF NOT EXISTS uq_characters_player (player_id);

INSERT IGNORE INTO schema_migrations (version) VALUES ('173_single_character_registration');

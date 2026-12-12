-- Per-character gameplay save clock (UTC epoch seconds), independent of account login.
-- is_baseline marks an existing character's rollout instant, which is not an actual save.
CREATE TABLE IF NOT EXISTS character_activity (
    character_id CHAR(32) NOT NULL PRIMARY KEY,
    last_gameplay_at BIGINT NOT NULL,
    is_baseline BOOLEAN NOT NULL,
    CONSTRAINT fk_character_activity_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) ENGINE=InnoDB;

INSERT IGNORE INTO character_activity (character_id, last_gameplay_at, is_baseline)
SELECT id, UNIX_TIMESTAMP(), TRUE FROM characters;

INSERT IGNORE INTO schema_migrations (version) VALUES ('169_character_activity');

-- The gameplay save owns the sampled presence clock and the public snapshots, so a due
-- sample is published at commit without locking the characters row. Snapshots live for
-- 15 minutes and no production path wrote one before this migration.
ALTER TABLE character_activity
    ADD COLUMN IF NOT EXISTS presence_sampled_at BIGINT NULL DEFAULT NULL;

ALTER TABLE characters
    DROP COLUMN IF EXISTS presence_sampled_at;

DROP TABLE IF EXISTS character_presence_snapshots;

-- Display fields are an immutable copy taken at publication. published_at orders rows
-- recorded in the same second.
CREATE TABLE character_presence_snapshots (
    character_id CHAR(32) NOT NULL,
    kind VARCHAR(8) NOT NULL,
    recorded_at BIGINT NOT NULL,
    published_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    name VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    color VARCHAR(7) NOT NULL,
    guild_id CHAR(32) NOT NULL DEFAULT '',
    guild_name VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    icon_url VARCHAR(512) NOT NULL DEFAULT '',
    aura_effect INT NOT NULL DEFAULT 0,
    login_message VARCHAR(60) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    PRIMARY KEY (character_id, kind),
    INDEX idx_presence_recorded (recorded_at),
    CONSTRAINT fk_presence_activity FOREIGN KEY (character_id) REFERENCES character_activity (character_id) ON DELETE CASCADE
) ENGINE=InnoDB;

INSERT IGNORE INTO schema_migrations (version) VALUES ('170_presence_save_clock');

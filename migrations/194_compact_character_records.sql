-- Keep only the values something reads (#4649, #4799).

-- One clear count per character, stage and season instead of one row per clear.
CREATE TABLE IF NOT EXISTS character_stage_clears (
    character_id CHAR(32) NOT NULL,
    stage_id VARCHAR(64) NOT NULL,
    season VARCHAR(32) NOT NULL DEFAULT '',
    clear_count INT NOT NULL,
    PRIMARY KEY (character_id, stage_id, season),
    CONSTRAINT fk_character_stage_clears_character FOREIGN KEY (character_id) REFERENCES characters (id)
);
INSERT INTO character_stage_clears (character_id, stage_id, season, clear_count)
SELECT character_id, adventure_type,
       IF(season = '', ELT(seasonal_sub_id + 1, '', 'spring', 'summer', 'autumn', 'winter'), season) AS clear_season, COUNT(*)
FROM adventures
WHERE resolved AND is_cleared
GROUP BY character_id, adventure_type, clear_season;
DROP TABLE adventures;

-- character_job_points.is_recorded already holds every job a character has left.
UPDATE character_job_points p
JOIN character_job_history h ON h.character_id = p.character_id AND h.from_job_id = p.job_id
SET p.is_recorded = TRUE;
DROP TABLE character_job_history;

-- A penalty stays until it is applied or lapses, a notice until it is confirmed.
DELETE FROM rescue_records WHERE applied_at IS NOT NULL;
ALTER TABLE rescue_records
    DROP COLUMN applied_at,
    DROP INDEX idx_rescue_records_char,
    ADD UNIQUE INDEX uk_rescue_records_character (character_id);

DELETE FROM character_delivery_notices WHERE is_cleared;
ALTER TABLE character_delivery_notices
    ADD INDEX idx_delivery_notices_character (character_id, created_at DESC),
    DROP INDEX idx_delivery_notices_char_cleared,
    DROP COLUMN is_cleared;

-- Only the latest awakening decides whether Ramia is present.
CREATE TABLE IF NOT EXISTS altar_ramia_awakening (
    id TINYINT NOT NULL PRIMARY KEY,
    character_id VARCHAR(64) NOT NULL,
    character_name VARCHAR(64) NOT NULL,
    expires_at TIMESTAMP NOT NULL
);
INSERT INTO altar_ramia_awakening (id, character_id, character_name, expires_at)
SELECT 1, character_id, character_name, expires_at FROM altar_ramia_awakenings ORDER BY awakened_at DESC, id DESC LIMIT 1;
DROP TABLE altar_ramia_awakenings;

INSERT IGNORE INTO schema_migrations (version) VALUES ('194_compact_character_records');

-- Align store tables' character_id type and collation with characters.id (#4161).
-- Migration 067 declared them as VARCHAR(64) with table-level utf8mb4_unicode_ci,
-- while characters.id (migration 002) is CHAR(32) inheriting the database default
-- collation (e.g. utf8mb4_uca1400_ai_ci on MariaDB 11.4+), causing Error 1267 on joins.
-- Read characters.id's actual charset/collation dynamically so this works on any MariaDB
-- version and custom database collation, and stays idempotent on re-run.
DELIMITER //
BEGIN NOT ATOMIC
    DECLARE char_cs VARCHAR(64);
    DECLARE char_coll VARCHAR(64);

    SELECT CHARACTER_SET_NAME, COLLATION_NAME
      INTO char_cs, char_coll
      FROM information_schema.COLUMNS
     WHERE TABLE_SCHEMA = DATABASE()
       AND TABLE_NAME = 'characters'
       AND COLUMN_NAME = 'id';

    SET @sql = CONCAT(
        'ALTER TABLE character_stores MODIFY character_id CHAR(32) CHARACTER SET ',
        char_cs, ' COLLATE ', char_coll, ' NOT NULL'
    );
    PREPARE stmt FROM @sql;
    EXECUTE stmt;
    DEALLOCATE PREPARE stmt;

    SET @sql = CONCAT(
        'ALTER TABLE store_sales MODIFY character_id CHAR(32) CHARACTER SET ',
        char_cs, ' COLLATE ', char_coll, ' NOT NULL'
    );
    PREPARE stmt FROM @sql;
    EXECUTE stmt;
    DEALLOCATE PREPARE stmt;

    SET @sql = CONCAT(
        'ALTER TABLE store_interiors MODIFY character_id CHAR(32) CHARACTER SET ',
        char_cs, ' COLLATE ', char_coll, ' NOT NULL'
    );
    PREPARE stmt FROM @sql;
    EXECUTE stmt;
    DEALLOCATE PREPARE stmt;
END//
DELIMITER ;

INSERT IGNORE INTO schema_migrations (version) VALUES ('186_align_store_character_id_collation');

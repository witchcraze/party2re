-- 175_reduce_adventures_to_clear_record.sql: Reduce adventures table to per-stage clear counts (#3363).

SET @backfill_cleared_sql := IF(
    (
        SELECT COUNT(*)
        FROM information_schema.columns
        WHERE table_schema = DATABASE()
          AND table_name = 'adventures'
          AND column_name IN ('outcome', 'winner_id')
    ) = 2,
    'UPDATE adventures SET is_cleared = TRUE WHERE is_cleared = FALSE AND outcome = ''win'' AND winner_id = character_id',
    'DO 0'
);
PREPARE backfill_cleared_stmt FROM @backfill_cleared_sql;
EXECUTE backfill_cleared_stmt;
DEALLOCATE PREPARE backfill_cleared_stmt;

DROP INDEX IF EXISTS idx_adventures_character_started ON adventures;
DROP INDEX IF EXISTS idx_adventures_character_outcome ON adventures;

ALTER TABLE adventures
    DROP COLUMN IF EXISTS started_at,
    DROP COLUMN IF EXISTS experience_reward,
    DROP COLUMN IF EXISTS outcome,
    DROP COLUMN IF EXISTS winner_id,
    DROP COLUMN IF EXISTS loser_id,
    DROP COLUMN IF EXISTS battle_turns,
    DROP COLUMN IF EXISTS floors_cleared,
    DROP COLUMN IF EXISTS party_size,
    DROP COLUMN IF EXISTS reward_experience,
    DROP COLUMN IF EXISTS reward_currency,
    DROP COLUMN IF EXISTS reward_crystals,
    DROP COLUMN IF EXISTS reward_item_definition_id,
    DROP COLUMN IF EXISTS reward_item_quantity;

INSERT IGNORE INTO schema_migrations (version) VALUES ('175_reduce_adventures_to_clear_record');

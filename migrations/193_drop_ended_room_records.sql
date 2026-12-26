-- Ended Colosseum rooms go with their acknowledgement (#4648). Casino departures and GvG
-- exit claims go a day after their last write (#4799); a claim always has its delivery (#4680).
DELETE FROM pvp_room_transitions
WHERE pending = FALSE AND JSON_VALUE(transition_json, '$.Detail.room.status') = 'disbanded';

ALTER TABLE casino_departures
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    ADD INDEX IF NOT EXISTS idx_casino_departures_updated (updated_at);

ALTER TABLE gvg_exit_claims
    DROP COLUMN IF EXISTS delivery_done,
    ADD INDEX IF NOT EXISTS idx_gvg_exit_claims_created (created_at);

-- Rows left by runs retired before a penalty ended; unpaid earnings stay claimable.
DELETE FROM run_recipients
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.run_id = run_recipients.run_id)
  AND (penalty_until IS NULL OR penalty_until <= UTC_TIMESTAMP(6))
  AND NOT (COALESCE(JSON_EXTRACT(recipient_json, '$.pending.experience'), 0) > 0
        OR COALESCE(JSON_EXTRACT(recipient_json, '$.pending.gold'), 0) > 0
        OR COALESCE(JSON_EXTRACT(recipient_json, '$.pending.crystals'), 0) > 0);

INSERT IGNORE INTO schema_migrations (version) VALUES ('193_drop_ended_room_records');

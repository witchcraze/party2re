-- 164_run_idle_sweep_and_coordination_retirement.sql: Index idle sweep candidates on runs (#3167) and backfill unadmitted coordination rows (#3346).
ALTER TABLE runs
    ADD COLUMN IF NOT EXISTS run_kind VARCHAR(64) AS (JSON_VALUE(state_json, '$.kind')) VIRTUAL,
    ADD COLUMN IF NOT EXISTS timed_out TINYINT(1) AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_VALUE(state_json, '$.timed_out') = '1' THEN 1 ELSE 0 END) VIRTUAL,
    ADD COLUMN IF NOT EXISTS has_members TINYINT(1) AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_TYPE(JSON_EXTRACT(state_json, '$.roster')) = 'ARRAY' AND JSON_LENGTH(state_json, '$.roster') > 0 THEN 1 ELSE 0 END) VIRTUAL,
    ADD COLUMN IF NOT EXISTS retained TINYINT(1) AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_VALUE(state_json, '$.retained') = '1' THEN 1 ELSE 0 END) VIRTUAL,
    ADD COLUMN IF NOT EXISTS last_activity_utc CHAR(29) CHARACTER SET ascii AS (
        CONCAT(
            LEFT(JSON_VALUE(state_json, '$.last_activity'), 19),
            '.',
            RPAD(
                IF(
                    LOCATE('.', JSON_VALUE(state_json, '$.last_activity')) > 0,
                    SUBSTRING_INDEX(SUBSTRING_INDEX(JSON_VALUE(state_json, '$.last_activity'), '.', -1), 'Z', 1),
                    ''
                ),
                9,
                '0'
            )
        )
    ) VIRTUAL;

CREATE INDEX IF NOT EXISTS idx_runs_live_idle ON runs (run_kind, timed_out, last_activity_utc, run_id, has_members, retained);

UPDATE runs SET disposed_at = UTC_TIMESTAMP(6) WHERE disposed_at IS NULL AND state_json IS NULL AND admission_json IS NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('164_run_idle_sweep_and_coordination_retirement');

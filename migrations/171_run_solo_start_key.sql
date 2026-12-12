-- 171_run_solo_start_key.sql: Durable solo start-key lookup separating solo retry identity from room run_id (Issue #3385).
ALTER TABLE runs ADD COLUMN IF NOT EXISTS start_key VARCHAR(64) NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_runs_start_key ON runs (start_key);
UPDATE runs SET start_key = run_id WHERE start_key IS NULL AND JSON_VALUE(admission_json, '$.generation') LIKE 'solo:%';

INSERT IGNORE INTO schema_migrations (version) VALUES ('171_run_solo_start_key');

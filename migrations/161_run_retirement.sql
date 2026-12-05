-- 161_run_retirement.sql: Disposal time for the run host's 24-hour retirement (Issue #3290).
-- Already-disposed runs age from this migration.
ALTER TABLE runs ADD COLUMN IF NOT EXISTS disposed_at DATETIME(6) NULL;
CREATE INDEX IF NOT EXISTS idx_runs_disposed_at ON runs (disposed_at);
UPDATE runs SET disposed_at = UTC_TIMESTAMP(6) WHERE disposed_at IS NULL AND state_json IS NULL AND admission_json IS NOT NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('161_run_retirement');

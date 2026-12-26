-- The persistent job memory (item-168) that a temporary one (item-243) covers.
ALTER TABLE characters
    ADD COLUMN IF NOT EXISTS covered_job_memory_job_id VARCHAR(64) NOT NULL DEFAULT '' AFTER job_memory_kind,
    ADD COLUMN IF NOT EXISTS covered_job_memory_sp INT NOT NULL DEFAULT 0 AFTER covered_job_memory_job_id,
    ADD COLUMN IF NOT EXISTS covered_job_memory_old_job_id VARCHAR(64) NOT NULL DEFAULT '' AFTER covered_job_memory_sp,
    ADD COLUMN IF NOT EXISTS covered_job_memory_old_sp INT NOT NULL DEFAULT 0 AFTER covered_job_memory_old_job_id;

INSERT IGNORE INTO schema_migrations (version) VALUES ('187_covered_job_memory');

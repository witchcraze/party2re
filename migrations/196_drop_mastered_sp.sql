-- character_job_points holds the only saved SP of a job (#4920).
INSERT IGNORE INTO character_job_points (character_id, job_id, earned_sp)
    SELECT character_id, job_id, mastered_sp FROM character_job_masteries;
ALTER TABLE character_job_masteries DROP COLUMN mastered_sp;

INSERT IGNORE INTO schema_migrations (version) VALUES ('196_drop_mastered_sp');

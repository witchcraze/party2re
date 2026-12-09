-- Stop old run writers before applying this data migration.
START TRANSACTION;

-- Active snapshots also carry the disposition used to admit a returning member.
UPDATE runs AS r
SET state_json = JSON_MERGE_PATCH(state_json, (
    SELECT JSON_OBJECT('recipients', JSON_OBJECTAGG(actor_id, JSON_OBJECT('disposition', 'removed')))
    FROM JSON_TABLE(JSON_KEYS(r.state_json, '$.recipients'), '$[*]' COLUMNS (actor_id VARCHAR(64) PATH '$')) AS actors
    WHERE JSON_VALUE(r.state_json, CONCAT('$.recipients.', JSON_QUOTE(actor_id), '.disposition')) = 'dejon'
))
WHERE JSON_SEARCH(state_json, 'one', 'dejon', NULL, '$.recipients.*.disposition') IS NOT NULL;

UPDATE run_recipients
SET disposition = 'removed', recipient_json = JSON_SET(recipient_json, '$.disposition', 'removed')
WHERE disposition = 'dejon';

COMMIT;

INSERT IGNORE INTO schema_migrations (version) VALUES ('165_run_removed_disposition');

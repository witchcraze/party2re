-- Saved monster and job appearances are asset IDs, not legacy image paths (#4337).
UPDATE character_monster_book
SET icon = REGEXP_REPLACE(icon, '^(mon|job)/([0-9]+(_[mf])?)\\.gif$', '\\1_\\2')
WHERE icon REGEXP '^(mon|job)/[0-9]+(_[mf])?\\.gif$';

UPDATE home_members
SET icon = REGEXP_REPLACE(icon, '^(mon|job)/([0-9]+(_[mf])?)\\.gif$', '\\1_\\2')
WHERE icon REGEXP '^(mon|job)/[0-9]+(_[mf])?\\.gif$';

UPDATE legend_records
SET icon = REGEXP_REPLACE(icon, '^(mon|job)/([0-9]+(_[mf])?)\\.gif$', '\\1_\\2')
WHERE icon REGEXP '^(mon|job)/[0-9]+(_[mf])?\\.gif$';

UPDATE weekly_job_changes
SET icon = REGEXP_REPLACE(icon, '^(mon|job)/([0-9]+(_[mf])?)\\.gif$', '\\1_\\2')
WHERE icon REGEXP '^(mon|job)/[0-9]+(_[mf])?\\.gif$';

-- A tamed monster was keyed by its icon before it had a species ID.
UPDATE character_monsters
SET monster_id = CONCAT('monster-', REGEXP_REPLACE(monster_id, '^mon/([0-9]+)\\.gif$', '\\1'))
WHERE monster_id REGEXP '^mon/[0-9]+\\.gif$';

-- Saved battle state names appearances under Icon, icon or RequesterIcon keys.
UPDATE runs
SET state_json = REGEXP_REPLACE(state_json, '("[A-Za-z_]*[Ii]con": ?")(mon|job)/([0-9]+(_[mf])?)\\.gif"', '\\1\\2_\\3"')
WHERE state_json REGEXP '"[A-Za-z_]*[Ii]con": ?"(mon|job)/[0-9]+(_[mf])?\\.gif"';

UPDATE challenge_hall_of_fame
SET members_json = REGEXP_REPLACE(members_json, '("[A-Za-z_]*[Ii]con": ?")(mon|job)/([0-9]+(_[mf])?)\\.gif"', '\\1\\2_\\3"')
WHERE members_json REGEXP '"[A-Za-z_]*[Ii]con": ?"(mon|job)/[0-9]+(_[mf])?\\.gif"';

-- A ranking snapshot keeps its entries' icons until the next rotation.
UPDATE ranking_snapshots
SET snapshot_data = REGEXP_REPLACE(snapshot_data, '("[A-Za-z_]*[Ii]con": ?")(mon|job)/([0-9]+(_[mf])?)\\.gif"', '\\1\\2_\\3"')
WHERE snapshot_data REGEXP '"[A-Za-z_]*[Ii]con": ?"(mon|job)/[0-9]+(_[mf])?\\.gif"';

INSERT IGNORE INTO schema_migrations (version) VALUES ('184_mon_job_asset_ids');

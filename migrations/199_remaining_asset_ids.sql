-- Wallpapers, guild marks and changed battle looks are saved by asset ID, not by file (#4893).
-- Each step leaves an asset ID alone, so a repeated run changes nothing.
UPDATE character_homes
SET bgimg = CONCAT('bg_', REGEXP_REPLACE(bgimg, '\\.gif$', ''))
WHERE bgimg REGEXP '\\.gif$';

UPDATE guilds
SET bgimg = CONCAT('bg_', REGEXP_REPLACE(bgimg, '\\.gif$', ''))
WHERE bgimg REGEXP '\\.gif$';

UPDATE character_stores
SET wallpaper = CONCAT('bg_', wallpaper)
WHERE wallpaper <> '' AND wallpaper NOT REGEXP '^bg_';
ALTER TABLE character_stores ALTER COLUMN wallpaper SET DEFAULT 'bg_none';

UPDATE guilds
SET mark = CONCAT('mark_', LPAD(mark, 3, '0'))
WHERE mark REGEXP '^[0-9]{1,3}$';
ALTER TABLE guilds ALTER COLUMN mark SET DEFAULT 'mark_000';

-- A medal's image follows from its kind.
ALTER TABLE guild_decorations DROP COLUMN IF EXISTS icon;

UPDATE character_monster_book
SET icon = IF(monster_id REGEXP '^monster-.', CONCAT('mon_', SUBSTRING(monster_id, 9)), 'chr_098')
WHERE icon LIKE 'assets/images/%';

-- Saved battles name looks under Icon, icon or RequesterIcon keys. job-79, job-82 and
-- job-84 read their look back; any other drawing becomes the unknown figure.
UPDATE runs
SET state_json = REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(state_json,
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#winged-([mf])"', '\\1job_79_\\2_change"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#mechanical-([mf])"', '\\1job_82_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#job-84-ex-([mf])"', '\\1job_84_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*"', '\\1chr_098"')
WHERE state_json LIKE '%"assets/images/%';

UPDATE replay_scenes
SET scene_json = REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(scene_json,
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#winged-([mf])"', '\\1job_79_\\2_change"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#mechanical-([mf])"', '\\1job_82_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#job-84-ex-([mf])"', '\\1job_84_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*"', '\\1chr_098"')
WHERE scene_json LIKE '%"assets/images/%';

UPDATE challenge_hall_of_fame
SET members_json = REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(REGEXP_REPLACE(members_json,
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#winged-([mf])"', '\\1job_79_\\2_change"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#mechanical-([mf])"', '\\1job_82_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*#job-84-ex-([mf])"', '\\1job_84_\\2_ex"'),
    '("[A-Za-z_]*[Ii]con": ?")assets/images/[^"]*"', '\\1chr_098"')
WHERE members_json LIKE '%"assets/images/%';

INSERT IGNORE INTO schema_migrations (version) VALUES ('199_remaining_asset_ids');

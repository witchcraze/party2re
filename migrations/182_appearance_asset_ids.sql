-- Saved appearances are asset IDs, not legacy image paths (#4086).
UPDATE home_members
SET icon = CONCAT('chr_', SUBSTRING(icon, 5, 3))
WHERE icon REGEXP '^chr/[0-9]{3}\\.gif$';

-- A home companion keeps its icon as its monster ID in the monster box.
UPDATE character_monsters
SET monster_id = CONCAT('chr_', SUBSTRING(monster_id, 5, 3))
WHERE monster_id REGEXP '^chr/[0-9]{3}\\.gif$';

UPDATE challenge_hall_of_fame
SET members_json = REPLACE(members_json, '"icon":"chr/099.gif"', '"icon":"chr_099"')
WHERE members_json LIKE '%"icon":"chr/099.gif"%';

-- The new-world wish wrote its icon here until #1924; avatars are imgur-only.
UPDATE character_profiles
SET avatar_url = ''
WHERE avatar_url LIKE 'chr/%';

INSERT IGNORE INTO schema_migrations (version) VALUES ('182_appearance_asset_ids');

-- The synthetic dungeon catalog (#1958) owned these tier/floor records; native maps have no legacy counterpart.
DROP TABLE IF EXISTS character_dungeon_records;

INSERT IGNORE INTO schema_migrations (version) VALUES ('127_drop_character_dungeon_records');

-- Dungeon runs on the shared run host (#2890): drop the Valkey engine's
-- expedition, settlement-claim and defeat-credit tables. Legacy keeps no
-- Dungeon history; map6 gold and kill rewards commit through characters and
-- run_receipts.
DROP TABLE IF EXISTS dungeon_defeat_credits;
DROP TABLE IF EXISTS dungeon_expedition_history;
DROP TABLE IF EXISTS dungeon_active_expeditions;
INSERT IGNORE INTO schema_migrations (version) VALUES ('158_drop_dungeon_engine');

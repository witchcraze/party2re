-- No production code reads or writes these tables (#3510, #4311).
DROP TABLE IF EXISTS battle_replays;
DROP TABLE IF EXISTS banquet_toasts;
DROP TABLE IF EXISTS celebration_banquets;
DROP TABLE IF EXISTS item_definitions;

INSERT IGNORE INTO schema_migrations (version) VALUES ('179_drop_unread_tables');

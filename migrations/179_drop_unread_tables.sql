-- No production code reads or writes these tables (#3510, #4311).
DROP TABLE IF EXISTS battle_replays;
DROP TABLE IF EXISTS banquet_toasts;
DROP TABLE IF EXISTS celebration_banquets;
DROP TABLE IF EXISTS item_definitions;

-- Dropped by 065, then revived where migrate.sh replayed the unrecorded 040 (#4313).
DROP TABLE IF EXISTS blackmarket_character_purchases;
DROP TABLE IF EXISTS blackmarket_market_state;

INSERT IGNORE INTO schema_migrations (version) VALUES ('179_drop_unread_tables');

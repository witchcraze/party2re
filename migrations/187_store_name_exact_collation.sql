-- Compare character_stores.store_name exactly, matching legacy Perl `eq`
-- (party2/lib/store.cgi:961-978, party2/lib/_town.cgi:201-216) and characters.name.
ALTER TABLE character_stores
    MODIFY store_name VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('187_store_name_exact_collation');

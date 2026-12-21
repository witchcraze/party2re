-- Legacy stores only m/f (new_entry.cgi, name_change.cgi). Another value has no
-- inferable meaning, so a row holding one stops this migration for manual repair (#4341).
-- A binary collation keeps 'M' and 'm ' out, and IF NOT EXISTS lets a repaired run resume.
ALTER TABLE characters
    MODIFY gender VARCHAR(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL,
    ADD CONSTRAINT IF NOT EXISTS chk_characters_gender CHECK (gender IN ('m', 'f'));

ALTER TABLE character_memories
    MODIFY gender VARCHAR(8) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL,
    ADD CONSTRAINT IF NOT EXISTS chk_character_memories_gender CHECK (gender IN ('m', 'f'));

INSERT IGNORE INTO schema_migrations (version) VALUES ('185_character_gender_check');

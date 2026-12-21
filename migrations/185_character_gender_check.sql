-- Legacy stores only m/f (new_entry.cgi, name_change.cgi). Another value has no
-- inferable meaning, so a row holding one stops this migration for manual repair (#4341).
ALTER TABLE characters
    ALTER COLUMN gender DROP DEFAULT,
    ADD CONSTRAINT chk_characters_gender CHECK (gender IN ('m', 'f'));

ALTER TABLE character_memories
    ADD CONSTRAINT chk_character_memories_gender CHECK (gender IN ('m', 'f'));

INSERT IGNORE INTO schema_migrations (version) VALUES ('185_character_gender_check');

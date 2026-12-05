-- Preserve box-entry order, initializing existing rows in their current display order.
ALTER TABLE character_monsters
    ADD COLUMN IF NOT EXISTS box_order BIGINT NOT NULL DEFAULT 0 AFTER location,
    ADD INDEX IF NOT EXISTS idx_char_monsters_order (character_id, box_order, id);

SET @box_order := 0;
UPDATE character_monsters
SET box_order = (@box_order := @box_order + 1),
    updated_at = updated_at
WHERE box_order = 0
ORDER BY created_at ASC, id ASC;

INSERT IGNORE INTO schema_migrations (version) VALUES ('162_character_monsters_box_order');

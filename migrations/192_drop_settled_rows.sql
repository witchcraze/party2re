-- Finished listings, requests and lottery rounds are deleted when they end, and only
-- the latest contest results stay (#4647). Their end states have no reader.
DELETE FROM fleamarket_listings WHERE status <> 'active';
DELETE FROM helper_quests WHERE completed_at IS NOT NULL;
DELETE FROM takarakuji_rounds WHERE is_drawn;
DELETE FROM contest_entries WHERE round < (SELECT MAX(round) FROM contest_rounds WHERE status = 'settled');
DELETE FROM contest_rounds WHERE round < (SELECT latest FROM (SELECT MAX(round) AS latest FROM contest_rounds WHERE status = 'settled') AS settled);

ALTER TABLE fleamarket_listings
    DROP FOREIGN KEY fk_fleamarket_buyer,
    DROP INDEX fk_fleamarket_buyer,
    ADD INDEX idx_fleamarket_seller (seller_character_id),
    DROP INDEX idx_fleamarket_seller_status,
    DROP INDEX idx_fleamarket_status_created,
    DROP COLUMN status,
    DROP COLUMN buyer_character_id,
    DROP COLUMN buyer_name,
    DROP COLUMN sold_at;

ALTER TABLE helper_quests
    DROP INDEX idx_helper_quests_completed,
    DROP COLUMN completed_at,
    DROP COLUMN completed_by;

ALTER TABLE takarakuji_rounds
    DROP INDEX idx_takarakuji_rounds_draw_date,
    DROP COLUMN is_drawn,
    DROP COLUMN drawn_at;

ALTER TABLE takarakuji_tickets
    DROP COLUMN won_rank,
    DROP COLUMN won_item_id;

INSERT IGNORE INTO schema_migrations (version) VALUES ('192_drop_settled_rows');

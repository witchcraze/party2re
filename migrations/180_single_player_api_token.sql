-- A player holds one personal access token; the newest is kept (#4316).
DELETE older
FROM player_api_tokens older
JOIN player_api_tokens newer
    ON newer.player_id = older.player_id
    AND (newer.created_at > older.created_at OR (newer.created_at = older.created_at AND newer.id > older.id));

ALTER TABLE player_api_tokens
    DROP PRIMARY KEY,
    DROP COLUMN id,
    DROP COLUMN name,
    ADD PRIMARY KEY (player_id),
    DROP INDEX idx_player_api_tokens_player;

INSERT IGNORE INTO schema_migrations (version) VALUES ('180_single_player_api_token');

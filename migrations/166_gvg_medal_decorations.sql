-- Stop the old GvG writer before transferring its medal counts.
SET SESSION max_recursive_iterations = 2147483647;
SET SESSION time_zone = '+00:00';

START TRANSACTION;

INSERT INTO guild_decorations (id, guild_id, kind, icon, created_at)
WITH RECURSIVE medals AS (
    SELECT guild_id, updated_at,
           ELT(counts.tier, 'bronze_medal', 'silver_medal', 'gold_medal', 'order', 'trophy', 'championship_cup', 'champion_cup') AS kind,
           counts.quantity, 1 AS ordinal
    FROM gvg_standings
    CROSS JOIN JSON_TABLE(JSON_ARRAY(bronze_medals, silver_medals, gold_medals, orders, trophies, championship_cups, champion_cups),
        '$[*]' COLUMNS (tier FOR ORDINALITY, quantity INT PATH '$')) AS counts
    WHERE counts.quantity > 0
    UNION ALL
    SELECT guild_id, updated_at, kind, quantity, ordinal + 1 FROM medals WHERE ordinal < quantity
)
SELECT REPLACE(UUID(), '-', ''), guild_id, kind,
       CONCAT('assets/images/placeholders/guild/', REPLACE(kind, '_', '-'), '.svg'), updated_at
FROM medals;

DELETE FROM gvg_standings;

COMMIT;

INSERT IGNORE INTO schema_migrations (version) VALUES ('166_gvg_medal_decorations');

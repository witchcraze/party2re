-- created_at always equalled published_at, and no query filters news by category (#4810).
ALTER TABLE news_articles
    DROP COLUMN IF EXISTS created_at,
    DROP INDEX IF EXISTS idx_news_category_published;

INSERT IGNORE INTO schema_migrations (version) VALUES ('191_news_single_timestamp');

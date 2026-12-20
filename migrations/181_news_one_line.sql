-- News is one line without an author (#4323); an exile petition quotes its whole reason.
ALTER TABLE news_articles
    DROP COLUMN author,
    MODIFY title VARCHAR(600) NOT NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('181_news_one_line');

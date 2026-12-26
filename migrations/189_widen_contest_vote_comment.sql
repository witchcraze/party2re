-- Widen contest_votes.comment to hold the legacy 500-character comment limit
-- (party2/lib/photo.cgi:176,199, party2/lib/system.cgi:724-725, party2/config.cgi_origin:72).
ALTER TABLE contest_votes
    MODIFY comment VARCHAR(500) NOT NULL DEFAULT '';

INSERT IGNORE INTO schema_migrations (version) VALUES ('189_widen_contest_vote_comment');

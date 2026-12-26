-- Compare guilds.name and contest_entries.title exactly, matching legacy Perl
-- (party2/lib/join_guild.cgi:254-258, party2/lib/photo.cgi:134-147) and characters.name.
ALTER TABLE guilds
    MODIFY name VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL;

ALTER TABLE contest_entries
    MODIFY title VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL;

INSERT IGNORE INTO schema_migrations (version) VALUES ('188_guild_name_contest_title_exact_collation');

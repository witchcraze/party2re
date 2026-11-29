-- Challenge runs on the shared run host (#2652): drop the Valkey-era session,
-- participant, transition, claim and command tables. Per-character records have
-- no legacy source (#2725); only challenge_hall_of_fame remains.
DROP TABLE IF EXISTS challenge_command_results;
DROP TABLE IF EXISTS challenge_character_claims;
DROP TABLE IF EXISTS challenge_participants;
DROP TABLE IF EXISTS challenge_run_transitions;
DROP TABLE IF EXISTS challenge_sessions;
DROP TABLE IF EXISTS character_challenge_records;
INSERT IGNORE INTO schema_migrations (version) VALUES ('153_drop_challenge_engine');

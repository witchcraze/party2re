-- GvG matches run on the shared run host (#2754): drop the batch round
-- engine's round-retry identity. Guild GP and medals commit with run receipts.
DROP TABLE IF EXISTS gvg_match_transitions;
INSERT IGNORE INTO schema_migrations (version) VALUES ('160_drop_gvg_match_transitions');

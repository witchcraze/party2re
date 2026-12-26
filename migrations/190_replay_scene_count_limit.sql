-- Replay capture is limited by scene count (#4645); byte sizes are no longer read.
ALTER TABLE replay_scenes DROP COLUMN IF EXISTS encoded_bytes;
ALTER TABLE replay_scene_sources DROP COLUMN IF EXISTS encoded_bytes;

INSERT IGNORE INTO schema_migrations (version) VALUES ('190_replay_scene_count_limit');

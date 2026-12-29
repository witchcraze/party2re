-- replay_scenes.actor_id has no reader (#4808). Run receipts retain who submitted recent commands.
ALTER TABLE replay_scenes DROP COLUMN IF EXISTS actor_id;

INSERT IGNORE INTO schema_migrations (version) VALUES ('198_drop_replay_scene_actor_id');

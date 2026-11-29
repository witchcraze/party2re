-- Repair legacy kind-3 shields and accessories misclassified as 'armor' before #3028.
-- Preserves original discovery rows, names, and discovered_at timestamps without touching completions.
UPDATE character_item_collection
SET category = 'item'
WHERE LOWER(category) = 'armor'
  AND item_id IN (
    'item-012', 'item-036', 'item-071', 'item-090', 'item-110',
    'item-112', 'item-116', 'item-117', 'item-118', 'item-121',
    'item-122', 'item-123', 'item-124', 'item-143', 'item-145',
    'item-146', 'item-149', 'item-152', 'item-153', 'item-154',
    'item-155', 'item-156', 'item-157', 'item-159', 'item-160',
    'item-161', 'item-162', 'item-163', 'item-167', 'item-186',
    'item-205', 'item-209', 'item-212', 'item-214', 'item-249',
    'item-251', 'item-252', 'item-253', 'item-254', 'item-255',
    'item-256'
  );

INSERT IGNORE INTO schema_migrations (version) VALUES ('154_correct_item_kind_collection_categories');

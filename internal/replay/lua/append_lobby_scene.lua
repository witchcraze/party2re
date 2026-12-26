-- KEYS[1] scenes, oldest first; ARGV[1] scene, ARGV[2] scenes to keep, ARGV[3] ttl seconds
redis.call('RPUSH', KEYS[1], ARGV[1])
redis.call('LTRIM', KEYS[1], -tonumber(ARGV[2]), -1)
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[3]))
return 1

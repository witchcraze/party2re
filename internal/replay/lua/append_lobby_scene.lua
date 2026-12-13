local total = tonumber(redis.call('GET', KEYS[2]) or '0')
local limit = tonumber(ARGV[1])
local ttl = tonumber(ARGV[3])
if total > limit then
    redis.call('EXPIRE', KEYS[1], ttl)
    redis.call('EXPIRE', KEYS[2], ttl)
    return 0
end
redis.call('RPUSH', KEYS[1], ARGV[2])
redis.call('INCRBY', KEYS[2], tonumber(ARGV[4]))
redis.call('EXPIRE', KEYS[1], ttl)
redis.call('EXPIRE', KEYS[2], ttl)
return 1

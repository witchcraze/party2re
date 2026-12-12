-- KEYS: the room body, then its members' reverse mappings.
-- ARGV: body, room ID, shared expiry in Unix milliseconds.
redis.call("SET", KEYS[1], ARGV[1], "PXAT", ARGV[3])
for i = 2, #KEYS do
    local owner = redis.call("GET", KEYS[i])
    if not owner or owner == ARGV[2] then
        redis.call("SET", KEYS[i], ARGV[2], "PXAT", ARGV[3])
    end
end
return "OK"

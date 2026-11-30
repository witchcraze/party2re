if redis.call("GET", KEYS[1]) == ARGV[1] then
    local secs = tonumber(ARGV[2])
    local value = ARGV[3] or "1"
    if ARGV[3] then
        local previous = tonumber(redis.call("GET", KEYS[2]))
        if previous and previous > tonumber(value) then
            return 1
        end
    end
    if secs and secs > 0 then
        redis.call("SET", KEYS[2], value, "EX", secs)
    else
        redis.call("SET", KEYS[2], value)
    end
    return 1
else
    return 0
end

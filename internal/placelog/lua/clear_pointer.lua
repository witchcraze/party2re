-- KEYS[1] character pointer; ARGV[1] expected pointer value
-- Delete the pointer only when it still matches the departure being cleaned up,
-- so a delayed Leave cannot erase a newer Refresh's pointer.
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
end
return 0

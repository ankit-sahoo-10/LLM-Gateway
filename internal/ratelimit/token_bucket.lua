-- Token bucket, evaluated atomically inside Redis.
-- KEYS[1]  bucket key
-- ARGV[1]  capacity (max tokens)
-- ARGV[2]  refill rate (tokens per second)
-- ARGV[3]  cost of this request
-- Returns {allowed (0/1), tokens left (floor), ms until enough tokens}
local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])

-- Use Redis' clock so every gateway instance agrees on time.
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)

local state = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(state[1])
local ts = tonumber(state[2])
if tokens == nil then
  tokens = capacity
  ts = now
end

local elapsed = math.max(0, now - ts)
tokens = math.min(capacity, tokens + elapsed * rate / 1000)

local allowed = 0
local wait = 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
else
  wait = math.ceil((cost - tokens) * 1000 / rate)
end

redis.call('HSET', key, 'tokens', tostring(tokens), 'ts', now)
-- Drop idle buckets once they would be full again anyway.
redis.call('PEXPIRE', key, math.ceil(capacity * 1000 / rate) + 1000)

return {allowed, math.floor(tokens), wait}

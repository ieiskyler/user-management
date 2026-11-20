package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var isBlockedScript = redis.NewScript(`
local values = redis.call("HMGET", KEYS[1], "window_start_ms", "blocked_until_ms")
if values[1] == false then
	return {0, 0}
end

local timeParts = redis.call("TIME")
local nowMs = tonumber(timeParts[1]) * 1000 + math.floor(tonumber(timeParts[2]) / 1000)
local windowStartMs = tonumber(values[1]) or 0
local blockedUntilMs = tonumber(values[2]) or 0

if blockedUntilMs > 0 then
	if nowMs < blockedUntilMs then
		return {1, blockedUntilMs - nowMs}
	end
	redis.call("DEL", KEYS[1])
	return {0, 0}
end

if nowMs - windowStartMs >= tonumber(ARGV[1]) then
	redis.call("DEL", KEYS[1])
end

return {0, 0}
`)

// allowScript reserves one login attempt atomically.
// Redis hash fields: count, window_start_ms, blocked_until_ms.
// KEYS[1] = account key; ARGV = window ms, max attempts, block ms.
// Returns {1, 0} when the attempt is allowed, or {0, remainingMs} when
// the account is blocked.
var allowScript = redis.NewScript(`
local values = redis.call(
	"HMGET",
	KEYS[1],
	"count",
	"window_start_ms",
	"blocked_until_ms"
)

-- convert the current time to milliseconds since epoch.
local timeParts = redis.call("TIME")
local nowMs =
	tonumber(timeParts[1]) * 1000 +
	math.floor(tonumber(timeParts[2]) / 1000)

-- parse the current state from Redis.
local count = tonumber(values[1]) or 0
local windowStartMs = tonumber(values[2]) or 0
local blockedUntilMs = tonumber(values[3]) or 0
local windowMs = tonumber(ARGV[1])
local maxAttempts = tonumber(ARGV[2])
local blockDurationMs = tonumber(ARGV[3])

if blockedUntilMs > 0 and nowMs < blockedUntilMs then
	return {0, blockedUntilMs - nowMs}
end

if blockedUntilMs > 0 then
	redis.call("DEL", KEYS[1])
	count = 0
	windowStartMs = 0
	blockedUntilMs = 0
end

if windowStartMs == 0 or nowMs - windowStartMs >= windowMs then
	count = 1
	windowStartMs = nowMs
else
	count = count + 1
end

if count >= maxAttempts then
	blockedUntilMs = nowMs + blockDurationMs
	redis.call(
		"HSET",
		KEYS[1],
		"count", count,
		"window_start_ms", windowStartMs,
		"blocked_until_ms", blockedUntilMs
	)
	redis.call("PEXPIRE", KEYS[1], blockDurationMs)
	return {1, 0}
end

redis.call(
	"HSET",
	KEYS[1],
	"count", count,
	"window_start_ms", windowStartMs,
	"blocked_until_ms", 0
)
redis.call("PEXPIRE", KEYS[1], windowMs)

return {1, 0}
`)

// Options configures a Redis-backed login limiter.
type Options struct {
	KeyPrefix     string
	MaxAttempts   int
	Window        time.Duration
	BlockDuration time.Duration
}

// RedisLoginLimiter stores login failure state in Redis.
type RedisLoginLimiter struct {
	client        *redis.Client
	keyPrefix     string
	maxAttempts   int
	window        time.Duration
	blockDuration time.Duration
}

// NewRedisLoginLimiter creates a Redis-backed login limiter.
func NewRedisLoginLimiter(client *redis.Client, options Options) (*RedisLoginLimiter, error) {
	if client == nil {
		return nil, errors.New("redis client must not be nil")
	}

	if options.KeyPrefix == "" {
		return nil, errors.New("key prefix must not be empty")
	}

	if options.MaxAttempts <= 0 {
		return nil, errors.New("max attempts must be greater than zero")
	}

	if options.Window <= 0 {
		return nil, errors.New("window must be greater than zero")
	}

	if options.BlockDuration <= 0 {
		return nil, errors.New("block duration must be greater than zero")
	}

	return &RedisLoginLimiter{
		client:        client,
		keyPrefix:     options.KeyPrefix,
		maxAttempts:   options.MaxAttempts,
		window:        options.Window,
		blockDuration: options.BlockDuration,
	}, nil
}

func (l *RedisLoginLimiter) redisKey(account string) string {
	accountHash := sha256.Sum256([]byte(account))

	return l.keyPrefix + ":" + hex.EncodeToString(accountHash[:])
}

// Allow atomically reserves one login attempt.
func (l *RedisLoginLimiter) Allow(ctx context.Context, account string) (bool, time.Duration, error) {
	values, err := allowScript.Run(
		ctx,
		l.client,
		[]string{l.redisKey(account)},
		l.window.Milliseconds(),
		l.maxAttempts,
		l.blockDuration.Milliseconds(),
	).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf(
			"allow login attempt: %w",
			err,
		)
	}

	if len(values) != 2 {
		return false, 0, fmt.Errorf(
			"unexpected redis rate-limit response length: %d",
			len(values),
		)
	}
	allowedValue := values[0]
	remainingMilliseconds := values[1]

	return allowedValue == 1,
		time.Duration(remainingMilliseconds) * time.Millisecond,
		nil
}

// IsBlocked reports whether an account is currently blocked.
func (l *RedisLoginLimiter) IsBlocked(ctx context.Context, account string) (bool, time.Duration, error) {
	values, err := isBlockedScript.Run(
		ctx,
		l.client,
		[]string{l.redisKey(account)},
		l.window.Milliseconds(),
	).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf("check login rate limiter: %w", err)
	}
	if len(values) != 2 {
		return false, 0, fmt.Errorf(
			"unexpected redis rate-limit response length: %d",
			len(values),
		)
	}
	return values[0] == 1, time.Duration(values[1]) * time.Millisecond, nil
}

// RecordFailure reserves one login attempt for backwards-compatible callers.
func (l *RedisLoginLimiter) RecordFailure(ctx context.Context, account string) error {
	_, _, err := l.Allow(ctx, account)
	return err
}

// Reset clears the login failure state for an account.
func (l *RedisLoginLimiter) Reset(ctx context.Context, account string) error {
	if err := l.client.Del(
		ctx,
		l.redisKey(account),
	).Err(); err != nil {
		return fmt.Errorf(
			"reset login rate limit: %w",
			err,
		)
	}

	return nil
}

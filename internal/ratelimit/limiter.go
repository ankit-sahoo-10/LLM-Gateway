// Package ratelimit implements a distributed token bucket on Redis.
package ratelimit

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed token_bucket.lua
var tokenBucketLua string

var script = redis.NewScript(tokenBucketLua)

type Result struct {
	Allowed    bool
	Remaining  int64
	RetryAfter time.Duration
}

type Limiter struct {
	rdb      redis.Scripter
	capacity int64
	rate     float64
	prefix   string
}

// New returns a limiter allowing bursts of capacity requests, refilled at
// rate requests per second.
func New(rdb redis.Scripter, capacity int64, rate float64) *Limiter {
	return &Limiter{rdb: rdb, capacity: capacity, rate: rate, prefix: "ratelimit:"}
}

func (l *Limiter) Capacity() int64 { return l.capacity }

// Allow takes one token from the bucket for id.
func (l *Limiter) Allow(ctx context.Context, id string) (Result, error) {
	// EvalSha first, falling back to EVAL when the script is not cached yet.
	vals, err := script.Run(ctx, l.rdb, []string{l.prefix + id}, l.capacity, l.rate, 1).Int64Slice()
	if err != nil {
		return Result{}, fmt.Errorf("rate limit script: %w", err)
	}
	return Result{
		Allowed:    vals[0] == 1,
		Remaining:  vals[1],
		RetryAfter: time.Duration(vals[2]) * time.Millisecond,
	}, nil
}

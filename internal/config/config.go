// Package config loads gateway settings from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port            string
	ShutdownTimeout time.Duration
	MockLatency     time.Duration
	MockEnabled     bool

	OpenAIKey     string
	OpenAIBaseURL string
	GeminiKey     string
	GeminiBaseURL string
	FallbackModel string

	RedisAddr         string
	RateLimitCapacity int
	RateLimitRate     float64
	RateLimitFailOpen bool

	CacheEnabled    bool
	CacheThreshold  float64
	CacheTTL        time.Duration
	CacheMaxEntries int
}

func Load() Config {
	return Config{
		Port:            getEnv("GATEWAY_PORT", "8080"),
		ShutdownTimeout: getDuration("GATEWAY_SHUTDOWN_TIMEOUT", 10*time.Second),
		MockLatency:     getDuration("MOCK_LATENCY", 50*time.Millisecond),
		MockEnabled:     getBool("MOCK_ENABLED", true),

		OpenAIKey:     os.Getenv("OPENAI_API_KEY"),
		OpenAIBaseURL: os.Getenv("OPENAI_BASE_URL"),
		GeminiKey:     os.Getenv("GEMINI_API_KEY"),
		GeminiBaseURL: os.Getenv("GEMINI_BASE_URL"),
		FallbackModel: os.Getenv("FALLBACK_MODEL"),

		RedisAddr:         os.Getenv("REDIS_ADDR"),
		RateLimitCapacity: getInt("RATE_LIMIT_CAPACITY", 60),
		RateLimitRate:     getFloat("RATE_LIMIT_REFILL_PER_SEC", 1),
		RateLimitFailOpen: getBool("RATE_LIMIT_FAIL_OPEN", true),

		CacheEnabled:    getBool("CACHE_ENABLED", true),
		CacheThreshold:  getFloat("CACHE_SIMILARITY_THRESHOLD", 0.9),
		CacheTTL:        getDuration("CACHE_TTL", time.Hour),
		CacheMaxEntries: getInt("CACHE_MAX_ENTRIES", 500),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}

func getFloat(key string, fallback float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return fallback
}

func getBool(key string, fallback bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}

package common

import (
	"os"
	"strconv"
	"time"
)

// Config contains runtime configuration for the application.
type Config struct {
	DatabaseURL        string
	DBMaxOpenConns     int
	DBMaxIdleConns     int
	RedisAddr          string
	RedisPassword      string
	RedisDB            int
	PaymentWorkerCount int
	Port               string
	EnableDevEndpoints bool
	ShutdownTimeout    time.Duration
}

// LoadConfig builds runtime config from environment variables.
func LoadConfig() Config {
	return Config{
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		DBMaxOpenConns:     envIntOrDefault("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns:     envIntOrDefault("DB_MAX_IDLE_CONNS", 25),
		RedisAddr:          os.Getenv("REDIS_ADDR"),
		RedisPassword:      os.Getenv("REDIS_PASSWORD"),
		RedisDB:            envIntOrDefault("REDIS_DB", 0),
		PaymentWorkerCount: envIntOrDefault("PAYMENT_WORKER_COUNT", 16),
		Port:               envOrDefault("PORT", "8081"),
		EnableDevEndpoints: envBoolOrDefault("ENABLE_DEV_ENDPOINTS", true),
		ShutdownTimeout:    envDurationOrDefault("SHUTDOWN_TIMEOUT", 10*time.Second),
	}
}

func envIntOrDefault(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}

	return parsed
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBoolOrDefault(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}

	return parsed
}

func envDurationOrDefault(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}

	return parsed
}

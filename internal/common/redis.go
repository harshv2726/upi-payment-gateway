package common

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	RedisClient *redis.Client
	ctxBG       = context.Background()
)

// InitRedis initializes the shared Redis client.
func InitRedis(addr, password string, db int) error {
	if addr == "" {
		return errors.New("redis address is empty")
	}

	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           db,
		PoolSize:     128,
		MinIdleConns: 16,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})

	if err := client.Ping(ctxBG).Err(); err != nil {
		return err
	}

	RedisClient = client
	return nil
}

// CloseRedis closes the shared Redis client.
func CloseRedis() error {
	if RedisClient == nil {
		return nil
	}
	return RedisClient.Close()
}

// RedisEnabled reports whether Redis is configured.
func RedisEnabled() bool {
	return RedisClient != nil
}

// RedisContext exposes the shared background context.
func RedisContext() context.Context {
	return ctxBG
}

// RedisSetJSON marshals and stores a value for the given TTL.
func RedisSetJSON(key string, value interface{}, ttl time.Duration) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return RedisClient.Set(ctxBG, key, payload, ttl).Err()
}

// RedisGetJSON fetches and unmarshals a cached JSON value.
func RedisGetJSON(key string, target interface{}) (bool, error) {
	result, err := RedisClient.Get(ctxBG, key).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(result), target); err != nil {
		return false, err
	}
	return true, nil
}

// RedisSetNX stores a value if the key does not already exist.
func RedisSetNX(key string, value interface{}, ttl time.Duration) (bool, error) {
	return RedisClient.SetNX(ctxBG, key, value, ttl).Result()
}

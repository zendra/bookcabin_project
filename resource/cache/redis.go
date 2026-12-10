// Package cache is the Redis cache.
package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/zendra/bookcabin_project/config"
)

// Redis is a cache backed by Redis.
type Redis struct {
	client *redis.Client
}

// NewRedis creates the Redis client. It connects on the first command.
func NewRedis(cfg config.RedisConfig) *Redis {
	return &Redis{client: redis.NewClient(&redis.Options{
		Addr:                  cfg.Addr,
		Password:              cfg.Password,
		DB:                    cfg.DB,
		Protocol:              cfg.Protocol,
		DialTimeout:           cfg.Timeout(),
		ReadTimeout:           cfg.Timeout(),
		WriteTimeout:          cfg.Timeout(),
		ContextTimeoutEnabled: true, // also stop when the caller's ctx ends
		MaxRetries:            -1,   // no retries
	})}
}

// Get returns the value at key. found is false when it's missing.
func (r *Redis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	val, err := r.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return val, true, nil
}

// Set stores val at key for ttl.
func (r *Redis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return r.client.Set(ctx, key, val, ttl).Err()
}

// Ping checks the connection.
func (r *Redis) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// Close closes the connection pool.
func (r *Redis) Close() error {
	return r.client.Close()
}

// Package cache: best-effort Redis cache, read-heavy data only, never transactions.
package cache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cache struct{ rdb *redis.Client }

func New(url string) (*Cache, error) {
	if url == "" {
		return nil, nil
	}
	o, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	o.DialTimeout, o.ReadTimeout, o.WriteTimeout, o.MaxRetries = 200*time.Millisecond, 100*time.Millisecond, 100*time.Millisecond, 1
	return &Cache{rdb: redis.NewClient(o)}, nil
}

func (c *Cache) Set(ctx context.Context, key string, v any, ttl time.Duration) error {
	if c == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.rdb.Set(ctx, key, b, ttl).Err()
}

func (c *Cache) Del(ctx context.Context, keys ...string) error {
	if c == nil {
		return nil
	}
	return c.rdb.Del(ctx, keys...).Err()
}

func (c *Cache) GetString(ctx context.Context, key string) string {
	if c == nil {
		return ""
	}
	s, _ := c.rdb.Get(ctx, key).Result()
	return s
}

func (c *Cache) SetString(ctx context.Context, key, val string, ttl time.Duration) error {
	if c == nil {
		return nil
	}
	return c.rdb.Set(ctx, key, val, ttl).Err()
}

// Load: miss fills with SET NX so a slow reader never overwrites a newer write-through value; null is never stored.
func Load[T any](ctx context.Context, c *Cache, key string, ttl time.Duration, read func() (T, error)) (T, error) {
	var v T
	if c != nil {
		if b, err := c.rdb.Get(ctx, key).Bytes(); err == nil && json.Unmarshal(b, &v) == nil {
			return v, nil
		}
	}
	v, err := read()
	if err != nil || c == nil {
		return v, err
	}
	if b, merr := json.Marshal(v); merr == nil && string(b) != "null" {
		c.rdb.SetNX(ctx, key, b, ttl)
	}
	return v, nil
}

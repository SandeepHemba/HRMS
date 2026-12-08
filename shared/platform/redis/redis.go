// Package redis wraps go-redis for sessions, rate limiting and permission caching.
package redis

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/SandeepHemba/HRMS/shared/config"
)

type Client struct {
	*goredis.Client
}

func New(ctx context.Context, cfg config.Redis) (*Client, error) {
	c := goredis.NewClient(&goredis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		PoolSize:     20,
	})
	if err := c.Ping(ctx).Err(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("redis: ping: %w", err)
	}
	return &Client{c}, nil
}

// fixedWindow atomically increments a counter and sets its TTL on first hit.
var fixedWindow = goredis.NewScript(`
local c = redis.call('INCR', KEYS[1])
if c == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return {c, redis.call('PTTL', KEYS[1])}
`)

// Allow implements a fixed-window rate limiter. It returns whether the call is
// permitted, the remaining quota and the time until the window resets.
func (c *Client) Allow(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, remaining int, retryAfter time.Duration, err error) {
	res, err := fixedWindow.Run(ctx, c.Client, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, 0, fmt.Errorf("redis: rate limit: %w", err)
	}
	count, pttl := res[0], res[1]
	if pttl < 0 {
		pttl = window.Milliseconds()
	}
	remaining = limit - int(count)
	if remaining < 0 {
		remaining = 0
	}
	return int(count) <= limit, remaining, time.Duration(pttl) * time.Millisecond, nil
}

// Session keys. A session is "live" iff its key exists; deleting it revokes every
// access token carrying that sid immediately, regardless of JWT expiry.
func SessionKey(sid string) string { return "hrms:session:" + sid }

func (c *Client) PutSession(ctx context.Context, sid, userID string, ttl time.Duration) error {
	return c.Set(ctx, SessionKey(sid), userID, ttl).Err()
}

func (c *Client) SessionLive(ctx context.Context, sid string) (bool, error) {
	n, err := c.Exists(ctx, SessionKey(sid)).Result()
	return n == 1, err
}

func (c *Client) DropSessions(ctx context.Context, sids ...string) error {
	if len(sids) == 0 {
		return nil
	}
	keys := make([]string, len(sids))
	for i, s := range sids {
		keys[i] = SessionKey(s)
	}
	return c.Del(ctx, keys...).Err()
}

// GetDel atomically reads and removes a key (single-use values).
func (c *Client) GetDel(ctx context.Context, key string) (string, bool, error) {
	v, err := c.Client.GetDel(ctx, key).Result()
	if err == goredis.Nil {
		return "", false, nil
	}
	return v, err == nil, err
}

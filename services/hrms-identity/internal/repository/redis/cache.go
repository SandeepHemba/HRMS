// Package redis adapts the shared Redis client to the identity domain's cache interfaces:
// live sessions, TOTP replay protection, password-reset one-time codes and rate limits.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/admin"
	"github.com/SandeepHemba/HRMS/services/hrms-identity/internal/domain/auth"
	sharedredis "github.com/SandeepHemba/HRMS/shared/platform/redis"
)

// Cache implements auth.Cache (and admin.SessionStore) on Redis.
type Cache struct {
	C *sharedredis.Client
}

var (
	_ auth.Cache         = (*Cache)(nil)
	_ admin.SessionStore = (*Cache)(nil)
)

func otpKey(uid uuid.UUID) string { return "hrms:pwreset:otp:" + uid.String() }
func attKey(uid uuid.UUID) string { return "hrms:pwreset:att:" + uid.String() }

// PutSession registers a live session.
func (c *Cache) PutSession(ctx context.Context, sid, uid string, ttl time.Duration) error {
	return c.C.PutSession(ctx, sid, uid, ttl)
}

// DropSessions revokes live sessions immediately.
func (c *Cache) DropSessions(ctx context.Context, sids ...string) error {
	return c.C.DropSessions(ctx, sids...)
}

// ClaimTOTP marks a code as used inside its validity window; false means it was replayed.
func (c *Cache) ClaimTOTP(ctx context.Context, userID uuid.UUID, code string) (bool, error) {
	return c.C.SetNX(ctx, fmt.Sprintf("hrms:totp:used:%s:%s", userID, code), 1, 100*time.Second).Result()
}

// Allow is a fixed-window rate limiter.
func (c *Cache) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	ok, _, retry, err := c.C.Allow(ctx, key, limit, window)
	return ok, retry, err
}

// StoreResetOTP stores the HMAC of a reset code.
func (c *Cache) StoreResetOTP(ctx context.Context, uid uuid.UUID, digest []byte, ttl time.Duration) error {
	return c.C.Set(ctx, otpKey(uid), digest, ttl).Err()
}

// ResetOTP returns the stored digest, empty when none.
func (c *Cache) ResetOTP(ctx context.Context, uid uuid.UUID) ([]byte, error) {
	b, err := c.C.Get(ctx, otpKey(uid)).Bytes()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return nil, err
	}
	return b, nil
}

// CountResetAttempt increments the attempt counter, starting its TTL on the first attempt.
func (c *Cache) CountResetAttempt(ctx context.Context, uid uuid.UUID, ttl time.Duration) (int64, error) {
	n, err := c.C.Incr(ctx, attKey(uid)).Result()
	if err != nil {
		return 0, err
	}
	if n == 1 {
		_ = c.C.Expire(ctx, attKey(uid), ttl).Err()
	}
	return n, nil
}

// ClearResetAttempts resets the attempt counter (best effort).
func (c *Cache) ClearResetAttempts(ctx context.Context, uid uuid.UUID) {
	_ = c.C.Del(ctx, attKey(uid)).Err()
}

// DiscardReset removes the code and its attempt counter (best effort).
func (c *Cache) DiscardReset(ctx context.Context, uid uuid.UUID) {
	_ = c.C.Del(ctx, otpKey(uid), attKey(uid)).Err()
}

// ConsumeResetOTP atomically removes the code; only the caller that removes it wins.
func (c *Cache) ConsumeResetOTP(ctx context.Context, uid uuid.UUID) (bool, error) {
	_, found, err := c.C.GetDel(ctx, otpKey(uid))
	return found, err
}

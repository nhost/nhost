package server

import (
	"errors"
	"fmt"
	"time"
)

// minRateLimitInterval is the shortest refill interval a rate-limit bucket can
// use. A shorter one, including an unset zero, can't refill tokens.
const minRateLimitInterval = time.Millisecond

var errRateLimitInterval = errors.New("interval must be at least 1ms")

// validateRateLimits rejects an enabled rate limiter whose bucket has an
// interval shorter than 1ms, naming the bucket and its setting. It runs before
// the pool opens. Disabled rate limiting ignores the buckets, so unset
// intervals keep working.
func validateRateLimits(cfg *RateLimitConfig) error {
	if !cfg.Enabled {
		return nil
	}

	for _, bucket := range []struct {
		name, setting string
		interval      time.Duration
	}{
		{"global", "global", cfg.Global.Interval},
		{"email", "email", cfg.Email.Interval},
		{"SMS", "sms", cfg.SMS.Interval},
		{"brute force", "brute-force", cfg.BruteForce.Interval},
		{"signups", "signups", cfg.Signups.Interval},
		{"OAuth2 server", "oauth2-server", cfg.OAuth2Server.Interval},
	} {
		if bucket.interval < minRateLimitInterval {
			return fmt.Errorf(
				"invalid %s rate limit interval %s (--rate-limit-%s-interval): %w",
				bucket.name, bucket.interval, bucket.setting, errRateLimitInterval,
			)
		}
	}

	return nil
}

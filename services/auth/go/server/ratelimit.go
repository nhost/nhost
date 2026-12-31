package server

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// minRateLimitInterval is the smallest positive window in whole milliseconds.
// The sliding window divides by the interval in milliseconds.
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
				"invalid %s rate limit interval %s (--rate-limit-%s-interval, AUTH_RATE_LIMIT_%s_INTERVAL): %w",
				bucket.name,
				bucket.interval,
				bucket.setting,
				strings.ToUpper(strings.ReplaceAll(bucket.setting, "-", "_")),
				errRateLimitInterval,
			)
		}
	}

	return nil
}

package controller

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/sql"
)

// throttle limits how often a user can attempt one kind of check, across IP
// addresses and Auth replicas. Its state is the user's auth.user_throttles row
// for key: the time at which the user has the full budget back.
type throttle struct {
	key    string
	step   time.Duration
	window time.Duration
}

// Up to window/step attempts at once, then one more per step.
//
//nolint:gochecknoglobals,mnd // read-only limits, one line per throttle; Go has no struct constants.
var throttleTOTP = throttle{key: "totp", step: 3 * time.Minute, window: 15 * time.Minute}

// consumeThrottle spends one of the user's attempts under t. It returns zero
// when the attempt may proceed, and otherwise how long until one may. A denied
// attempt leaves the state unchanged, and a storage failure denies the attempt.
func (wf *Workflows) consumeThrottle(
	ctx context.Context,
	userID uuid.UUID,
	t throttle,
	logger *slog.Logger,
) (time.Duration, *APIError) {
	retryAfterSeconds, err := wf.db.ConsumeThrottle(ctx, sql.ConsumeThrottleParams{
		StepSeconds:   t.step.Seconds(),
		WindowSeconds: t.window.Seconds(),
		UserID:        userID,
		Key:           t.key,
	})
	if err != nil {
		logger.ErrorContext(
			ctx, "error consuming throttle", slog.String("throttle", t.key), logError(err),
		)

		return 0, ErrInternalServerError
	}

	return time.Duration(retryAfterSeconds) * time.Second, nil
}

// clearThrottle gives the user back the full budget under t. A failure only
// leaves the user throttled for longer, so it is logged and not returned.
func (wf *Workflows) clearThrottle(
	ctx context.Context,
	userID uuid.UUID,
	t throttle,
	logger *slog.Logger,
) {
	if err := wf.db.ClearThrottle(ctx, sql.ClearThrottleParams{
		UserID: userID,
		Key:    t.key,
	}); err != nil {
		logger.ErrorContext(
			ctx, "error clearing throttle", slog.String("throttle", t.key), logError(err),
		)
	}
}

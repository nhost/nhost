package controller

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// reserveTOTPSignInAttempt spends one slot of the user's TOTP sign-in budget,
// which PostgreSQL owns and shares across replicas. It reports false when the
// budget is exhausted. A storage failure denies the check, and a reserved slot is
// never refunded, whatever the outcome of the check it admits.
func (wf *Workflows) reserveTOTPSignInAttempt(
	ctx context.Context,
	userID uuid.UUID,
	logger *slog.Logger,
) (bool, *APIError) {
	granted, err := wf.db.ReserveTOTPSignInAttempt(ctx, userID)
	if err != nil {
		logger.ErrorContext(ctx, "error reserving totp sign-in attempt", logError(err))
		return false, ErrInternalServerError
	}

	return granted, nil
}

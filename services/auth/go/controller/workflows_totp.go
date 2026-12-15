package controller

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/api"
)

// totpErrorResponse is an error response that every endpoint checking a TOTP
// code can send.
type totpErrorResponse interface {
	api.VerifySignInMfaTotpResponseObject
	api.ElevateTotpResponseObject
	api.VerifyChangeUserMfaResponseObject
}

// validateTOTP spends one of the user's TOTP attempts under throttleTOTP, which
// TOTP sign-in, elevation and MFA deactivation share, and then validates the code.
// A valid code gives the user back the full budget and returns nil. Otherwise it
// returns the response to send: an internal error when the attempt can't be
// recorded, the exhausted-budget error, or invalid-totp.
func (ctrl *Controller) validateTOTP( //nolint:ireturn
	ctx context.Context,
	userID uuid.UUID,
	code string,
	secret string,
	logger *slog.Logger,
) totpErrorResponse {
	granted, apiErr := ctrl.wf.consumeThrottle(ctx, userID, throttleTOTP, logger)

	switch {
	case apiErr != nil:
		return ctrl.sendError(apiErr)
	case !granted:
		logger.WarnContext(ctx, "too many totp attempts")

		return ctrl.totpAttemptsExhausted()
	case !ctrl.totp.Validate(code, secret):
		logger.WarnContext(ctx, "invalid totp")

		return ctrl.sendError(ErrInvalidTotp)
	}

	ctrl.wf.clearThrottle(ctx, userID, throttleTOTP, logger)

	return nil
}

// totpAttemptsExhausted reuses the otp-too-many-attempts identifier with a
// TOTP-specific status and message. The shared mapping tells email and SMS
// users to request a new code, which does not apply to an authenticator app.
// Retry-After is the throttle's step: a refused user gets one attempt back
// within a step, often sooner, so waiting that long is always enough. With
// concealed errors the client gets the generic error and no Retry-After, which
// would reveal the throttle.
func (ctrl *Controller) totpAttemptsExhausted() totpErrorResponse { //nolint:ireturn
	if ctrl.config.ConcealErrors {
		return ctrl.sendError(ErrTooManyOTPAttempts)
	}

	return TooManyAttemptsResponse{
		Body: ErrorResponse{
			Status:  http.StatusTooManyRequests,
			Error:   api.OtpTooManyAttempts,
			Message: "Too many TOTP attempts. Please try again later.",
		},
		RetryAfter: throttleTOTP.step,
	}
}

package controller

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/api"
)

// validateTOTP spends one of the user's TOTP attempts under throttleTOTP, which
// TOTP sign-in, elevation and MFA deactivation share, and then validates the code.
// A valid code gives the user back the full budget and returns nil. Otherwise it
// returns the response to send: an internal error when the attempt can't be
// recorded, the exhausted-budget error, or invalid-totp.
func (ctrl *Controller) validateTOTP(
	ctx context.Context,
	userID uuid.UUID,
	code string,
	secret string,
	logger *slog.Logger,
) *ErrorResponse {
	var response ErrorResponse

	granted, apiErr := ctrl.wf.consumeThrottle(ctx, userID, throttleTOTP, logger)

	switch {
	case apiErr != nil:
		response = ctrl.sendError(apiErr)
	case !granted:
		logger.WarnContext(ctx, "too many totp attempts")

		response = ctrl.totpAttemptsExhausted()
	case !ctrl.totp.Validate(code, secret):
		logger.WarnContext(ctx, "invalid totp")

		response = ctrl.sendError(ErrInvalidTotp)
	default:
		ctrl.wf.clearThrottle(ctx, userID, throttleTOTP, logger)

		return nil
	}

	return &response
}

// totpAttemptsExhausted reuses the otp-too-many-attempts identifier with a
// TOTP-specific status and message. The shared mapping tells email and SMS
// users to request a new code, which does not apply to an authenticator app.
func (ctrl *Controller) totpAttemptsExhausted() ErrorResponse {
	if ctrl.config.ConcealErrors {
		return ctrl.sendError(ErrTooManyOTPAttempts)
	}

	return ErrorResponse{
		Status:  http.StatusTooManyRequests,
		Error:   api.OtpTooManyAttempts,
		Message: "Too many TOTP attempts. Please try again later.",
	}
}

package controller_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/controller"
)

func TestTooManyAttemptsResponse(t *testing.T) {
	t.Parallel()

	visits := map[string]func(controller.TooManyAttemptsResponse, http.ResponseWriter) error{
		"sign in":        controller.TooManyAttemptsResponse.VisitVerifySignInMfaTotpResponse,
		"elevate":        controller.TooManyAttemptsResponse.VisitElevateTotpResponse,
		"deactivate mfa": controller.TooManyAttemptsResponse.VisitVerifyChangeUserMfaResponse,
	}

	cases := []struct {
		name               string
		retryAfter         time.Duration
		expectedRetryAfter []string
	}{
		{
			name:               "whole seconds",
			retryAfter:         2 * time.Minute,
			expectedRetryAfter: []string{"120"},
		},
		{
			name:               "rounded up so the client never retries too early",
			retryAfter:         1100 * time.Millisecond,
			expectedRetryAfter: []string{"2"},
		},
		{
			name:               "unknown",
			retryAfter:         0,
			expectedRetryAfter: nil,
		},
	}

	for endpoint, visit := range visits {
		for _, tc := range cases {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				t.Parallel()

				w := httptest.NewRecorder()

				if err := visit(totpAttemptsExhausted(tc.retryAfter), w); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				if w.Code != http.StatusTooManyRequests {
					t.Errorf("status = %d, want %d", w.Code, http.StatusTooManyRequests)
				}

				if diff := cmp.Diff(
					tc.expectedRetryAfter, w.Header().Values("Retry-After"),
				); diff != "" {
					t.Errorf("unexpected Retry-After (-want +got):\n%s", diff)
				}

				const expectedBody = `{"error":"otp-too-many-attempts",` +
					`"message":"Too many TOTP attempts. Please try again later.","status":429}` + "\n"
				if diff := cmp.Diff(expectedBody, w.Body.String()); diff != "" {
					t.Errorf("unexpected body (-want +got):\n%s", diff)
				}
			})
		}
	}
}

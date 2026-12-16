package oidc

import "errors"

var (
	ErrAudienceEmpty       = errors.New("audience-empty")
	ErrUnsupportedProvider = errors.New("unsupported-provider")
	ErrInvalidClaims       = errors.New("invalid-claims")
	ErrClaimNotFound       = errors.New("claim-not-found")
	ErrNonceMismatch       = errors.New("nonce-mismatch")
)

// ProviderErrorCode permits only standard protocol error codes in diagnostics.
// Unknown values can contain arbitrary upstream data and must not be logged.
func ProviderErrorCode(code string) string {
	switch code {
	case "invalid_request", "unauthorized_client", "access_denied", "unsupported_response_type",
		"invalid_scope", "server_error", "temporarily_unavailable", "interaction_required",
		"login_required", "account_selection_required", "consent_required", "invalid_request_uri",
		"invalid_request_object", "request_not_supported", "request_uri_not_supported",
		"registration_not_supported", "invalid_client", "invalid_grant", "unsupported_grant_type":
		return code
	default:
		return "unknown"
	}
}

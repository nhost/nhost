package server

import (
	"errors"
	"fmt"
	"time"
)

var errWebAuthnAttestationTimeout = errors.New(
	"must be zero for the library default, or at least 1ms",
)

// validateWebAuthn rejects an enabled WebAuthn attestation timeout that is
// negative or under 1ms. go-webauthn treats a value under 1ms as unset and
// uses its default, so such a value would silently not take effect. Zero
// keeps the library default. The standalone CLI always passes zero.
func validateWebAuthn(cfg *WebAuthnConfig) error {
	if !cfg.Enabled || cfg.AttestationTimeout == 0 {
		return nil
	}

	if cfg.AttestationTimeout < time.Millisecond {
		return fmt.Errorf(
			"invalid WebAuthn attestation timeout %s: %w",
			cfg.AttestationTimeout, errWebAuthnAttestationTimeout,
		)
	}

	return nil
}

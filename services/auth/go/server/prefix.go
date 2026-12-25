package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nhost/nhost/internal/lib/oapi"
	"github.com/nhost/nhost/services/auth/go/api"
)

var (
	errPrefixRoot = errors.New(
		"prefix resolves to the root and conflicts with the unprefixed health routes",
	)
	errPrefixRelative = errors.New("nonempty prefix must start with a slash")
)

func prefixError(prefix string, err error) error {
	return fmt.Errorf("invalid API prefix (--api-prefix, AUTH_API_PREFIX) %q: %w", prefix, err)
}

// checkGinPrefix applies the shared Gin checks to the canonical form of the
// prefix, which is what Gin registers. Auth also registers unprefixed health
// routes, so a nonempty prefix that resolves to the root conflicts with them.
// Storage, which has no such routes, accepts "/".
func checkGinPrefix(prefix string) error {
	canonical := oapi.CanonicalPrefix(prefix)
	if prefix != "" && canonical == "" {
		return errPrefixRoot
	}

	return oapi.CheckGinPrefix(canonical) //nolint:wrapcheck // prefixError adds the context.
}

// validatePrefix compiles Auth's OpenAPI request matcher for the mounted prefix,
// basePath followed by the canonical prefix, before any external work, so an
// invalid prefix fails before the pool opens. Build then attaches the same
// compiled matcher, with JWT authentication, once the controller exists. It
// returns the mounted prefix for route registration and middleware path checks.
// For example, under the engine the rate limiter must strip "/auth/v1" rather
// than "/auth/v1/" to keep the leading slash in "/signin/email-password".
// Errors keep Auth's order: server variables, a missing leading slash, Gin's
// rules, then the request router's URL and pattern errors. A failure in the
// embedded schema is not blamed on the prefix.
func validatePrefix(prefix, basePath string) (*oapi.RequestRouter, string, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, "", fmt.Errorf("loading OpenAPI schema: %w", err)
	}

	canonical := basePath + oapi.CanonicalPrefix(prefix)
	requestRouter, routerErr := oapi.NewRequestRouter(spec, canonical)

	var invalid *oapi.APIPrefixError

	invalidPrefix := errors.As(routerErr, &invalid)
	if invalidPrefix && errors.Is(invalid.Err, oapi.ErrPrefixVariable) {
		return nil, "", prefixError(prefix, invalid.Err)
	}

	if prefix != "" && !strings.HasPrefix(prefix, "/") {
		return nil, "", prefixError(prefix, errPrefixRelative)
	}

	if err := checkGinPrefix(prefix); err != nil {
		return nil, "", prefixError(prefix, err)
	}

	switch {
	case invalidPrefix:
		return nil, "", prefixError(prefix, invalid.Err)
	case routerErr != nil:
		return nil, "", fmt.Errorf("embedded OpenAPI schema: %w", routerErr)
	}

	return requestRouter, canonical, nil
}

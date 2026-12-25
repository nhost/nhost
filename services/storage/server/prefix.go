package server

import (
	"fmt"
)

// prefixError names the setting an invalid API root prefix came from. The
// checks themselves are shared with Auth in internal/lib/oapi and apply to the
// canonical form of the prefix, so "/" is accepted and serves at the root.
func prefixError(prefix string, err error) error {
	return fmt.Errorf("invalid APIRootPrefix (--api-root-prefix) %q: %w", prefix, err)
}

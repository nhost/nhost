//go:build integration

package integration_test

import (
	"context"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func (s *stack) sdk(t *testing.T) {
	t.Helper()

	if os.Getenv("NHOST_JS_DIST") == "" {
		if os.Getenv("ENGINE_INTEGRATION_SDK_REQUIRED") == "1" {
			t.Fatal("NHOST_JS_DIST is required")
		}

		t.Skip("set NHOST_JS_DIST to the built @nhost/nhost-js dist directory")
	}

	_, port, err := net.SplitHostPort(s.ingress.addr)
	check(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// SDK errors may contain credentials and signed URLs. Don't forward its streams.
	cmd := exec.CommandContext(ctx, "node", "sdk/smoke.mjs", port)
	check(t, cmd.Run())
}

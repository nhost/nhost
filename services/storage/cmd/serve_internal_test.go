package cmd

import (
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestCommandServeEnvPrefix(t *testing.T) {
	t.Parallel()

	const prefix = "STORAGE_"

	for _, flag := range commandServe(prefix).Flags {
		sourced, ok := flag.(cli.DocGenerationFlag)
		if !ok || len(sourced.GetEnvVars()) == 0 {
			t.Fatalf("--%s has no environment sources", flag.Names()[0])
		}

		for _, name := range sourced.GetEnvVars() {
			if !strings.HasPrefix(name, prefix) {
				t.Errorf("--%s reads %s without the %s prefix", flag.Names()[0], name, prefix)
			}
		}
	}
}

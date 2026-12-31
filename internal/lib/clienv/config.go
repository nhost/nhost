// Package clienv loads typed configuration through CLI flag environment sources.
package clienv

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"
)

var (
	errInvalidEnvironment = errors.New("invalid environment value")
	errMissingSettings    = errors.New("missing required settings")
)

// Load resolves defaults and environment sources on a fresh command, removing
// flags named in skip. Every remaining flag must have an environment variable.
// Required string flags must be nonempty. Load returns the names that supplied
// values without changing the environment. It doesn't run command hooks or
// flag actions, or apply custom separators.
func Load(cmd *cli.Command, skip ...string) ([]string, error) {
	cmd.Flags = slices.DeleteFunc(cmd.Flags, func(flag cli.Flag) bool {
		return slices.Contains(skip, flag.Names()[0])
	})

	var missing, consumed []string
	for _, flag := range cmd.Flags {
		name := sourceName(flag)

		// Never wrap urfave's errors: they can include the supplied value.
		if flag.PreParse() != nil || flag.PostParse() != nil {
			return nil, fmt.Errorf("%w for %s", errInvalidEnvironment, name)
		}

		if required, ok := flag.(cli.RequiredFlag); ok && required.IsRequired() &&
			(!flag.IsSet() || flag.Get() == "") {
			missing = append(missing, strings.Join(envVars(flag), " or "))
		}

		if flag.IsSet() && name != "" {
			consumed = append(consumed, name)
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s", errMissingSettings, strings.Join(missing, ", "))
	}

	return consumed, nil
}

func envVars(flag cli.Flag) []string {
	if sourced, ok := flag.(interface{ GetEnvVars() []string }); ok {
		return sourced.GetEnvVars()
	}

	return nil
}

func sourceName(flag cli.Flag) string {
	for _, name := range envVars(flag) {
		name = strings.TrimSpace(name)

		value, found := os.LookupEnv(name)
		if !found {
			continue
		}

		if value != "" {
			return name
		}

		// PostParse checks the flag's Value, not Get(), which can return a
		// string even for a pointer-backed GenericFlag.
		switch flag.(type) {
		case *cli.StringFlag, *cli.BoolFlag:
			return name
		}
	}

	return ""
}

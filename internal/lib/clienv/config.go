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
	errRequiredFlags      = errors.New("required flags not set")
)

// Load resolves defaults and environment sources on a fresh command, removing
// flags named in skip. Required string flags must be nonempty. Load returns the
// names that supplied values without changing the environment. It doesn't run
// command hooks or flag actions, or apply custom separators.
func Load(cmd *cli.Command, skip ...string) ([]string, error) {
	cmd.Flags = slices.DeleteFunc(cmd.Flags, func(flag cli.Flag) bool {
		return slices.Contains(skip, flag.Names()[0])
	})

	var missing, consumed []string
	for _, flag := range cmd.Flags {
		// Never wrap urfave's errors: they can include the supplied value.
		if flag.PreParse() != nil || flag.PostParse() != nil {
			return nil, fmt.Errorf(
				"%w for %s",
				errInvalidEnvironment,
				settingName(flag, sourceName(flag)),
			)
		}

		if required, ok := flag.(cli.RequiredFlag); ok && required.IsRequired() &&
			(!flag.IsSet() || flag.Get() == "") {
			missing = append(missing, settingName(flag, strings.Join(envVars(flag), ", ")))
		}

		if flag.IsSet() {
			if name := sourceName(flag); name != "" {
				consumed = append(consumed, name)
			}
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s", errRequiredFlags, strings.Join(missing, ", "))
	}

	return consumed, nil
}

func settingName(flag cli.Flag, source string) string {
	name := "--" + flag.Names()[0]
	if source != "" {
		name += " (" + source + ")"
	}

	return name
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

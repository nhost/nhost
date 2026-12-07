// Package clienv loads typed service configuration through standalone CLI flags.
package clienv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"
)

var (
	errInvalidEnvironment = errors.New("invalid environment value")
	errRequiredFlags      = errors.New("required flags not set")
)

// commandContext keeps the caller's deadline and cancellation, but hides the
// context values urfave uses to attach a command to its parent.
type commandContext struct{ context.Context } //nolint:containedctx // This context decorator changes only value lookup.

func (commandContext) Value(any) any { return nil }

// Config reads environment sources, defaults and required flags from a fresh
// standalone command, independently of any command in ctx. It runs the given
// mapping instead of the standalone action and omits flags named in skip.
// Mapping errors are returned unchanged and must not contain sensitive values.
func Config[T any]( //nolint:ireturn // T is the service's concrete config type.
	ctx context.Context,
	cmd *cli.Command,
	config func(*cli.Command) (T, error),
	skip ...string,
) (T, error) {
	var cfg T
	if err := ctx.Err(); err != nil {
		return cfg, fmt.Errorf("loading environment: %w", err)
	}

	cmd.Flags = slices.DeleteFunc(cmd.Flags, func(flag cli.Flag) bool {
		return slices.Contains(skip, flag.Names()[0])
	})
	cmd.Writer, cmd.ErrWriter = io.Discard, io.Discard

	var mappingErr error

	cmd.Action = func(_ context.Context, cmd *cli.Command) error {
		if ctx.Err() == nil {
			cfg, mappingErr = config(cmd)
		}

		return nil
	}

	// urfave's env parsing errors can contain raw values. Required flag names
	// can be reported safely by reading them from the flag definitions instead.
	var missing []string

	cmd.OnUsageError = func(_ context.Context, cmd *cli.Command, _ error, _ bool) error {
		for _, flag := range cmd.Flags {
			if required, ok := flag.(cli.RequiredFlag); ok && required.IsRequired() &&
				!flag.IsSet() {
				missing = append(missing, flag.Names()[0])
			}
		}

		return errInvalidEnvironment
	}

	//nolint:contextcheck // The wrapper delegates cancellation and deadline to ctx.
	err := cmd.Run(commandContext{Context: ctx}, []string{cmd.Name})
	if canceled := ctx.Err(); canceled != nil {
		return cfg, fmt.Errorf("loading environment: %w", canceled)
	}

	if err != nil {
		if len(missing) > 0 {
			return cfg, fmt.Errorf("%w: %s", errRequiredFlags, strings.Join(missing, ", "))
		}

		return cfg, invalidEnvironmentError(cmd.Flags)
	}

	return cfg, mappingErr
}

func invalidEnvironmentError(flags []cli.Flag) error {
	// urfave's PostParse loop stops at the first parse failure. Earlier flags
	// with a resolved source are marked set; the failed flag is not.
	for _, flag := range flags {
		sourced, ok := flag.(interface{ GetEnvVars() []string })
		if !ok || flag.IsSet() {
			continue
		}

		for _, name := range sourced.GetEnvVars() {
			value, found := os.LookupEnv(strings.TrimSpace(name))
			if !found {
				continue
			}

			if value != "" {
				return fmt.Errorf("%w for --%s (%s)", errInvalidEnvironment, flag.Names()[0], name)
			}

			// The first defined source wins, even when empty.
			break
		}
	}

	return errInvalidEnvironment
}

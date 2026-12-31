// nhost-engine runs Auth, Storage and Constellation on a shared HTTP listener.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/urfave/cli/v3"
)

// Version is set by the linker when building a release.
var Version string

func main() {
	runMain(os.Args, serve.Run)
}

func runMain(args []string, start startEngine) {
	// Keep Gin's text diagnostics out of the engine's JSON logs.
	gin.SetMode(gin.ReleaseMode)

	// Let the CLI resolve debug before creating the logger. Parse failures
	// reach the terminal error path without running the serve action.
	var logger *slog.Logger

	initLogger := func(debug bool) *slog.Logger {
		if logger == nil {
			logger = newLogger(debug)
			slog.SetDefault(logger)
		}

		return logger
	}

	if err := run(args, engineCommand(commandServe(start, initLogger))); err != nil {
		initLogger(false).Error("nhost-engine failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string, command *cli.Command) error {
	ctx, stop := serve.SignalContext(context.Background())
	defer stop()

	if err := command.Run(ctx, args); err != nil {
		return fmt.Errorf("running command: %w", err)
	}

	return nil
}

func engineCommand(serveCommand *cli.Command) *cli.Command {
	return &cli.Command{ //nolint:exhaustruct // Only configured CLI options are needed.
		Name:         "nhost-engine",
		OnUsageError: usageError,
		Version:      Version,
		Usage:        "Run Auth, Storage and Constellation on one HTTP listener",
		Commands:     []*cli.Command{serveCommand},
	}
}

// Let runMain report invalid flags instead of printing plain-text usage alongside JSON.
func usageError(_ context.Context, _ *cli.Command, err error, _ bool) error {
	return err
}

// nhost-engine runs Auth, Storage and Constellation on a shared HTTP listener.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/nhost/nhost/internal/lib/serve"
	"github.com/urfave/cli/v3"
)

// Version is set by the linker when building a release.
var Version string

func main() {
	runMain(os.Args, engineCommand(commandServe(serve.Run)))
}

func runMain(args []string, command *cli.Command) {
	// Keep Gin's text diagnostics out of the engine's JSON logs.
	gin.SetMode(gin.ReleaseMode)

	if err := run(args, command); err != nil {
		newLogger(false).Error("nhost-engine failed", "error", err)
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
		Name:     "nhost-engine",
		Version:  Version,
		Usage:    "Run Auth, Storage and Constellation on one HTTP listener",
		Commands: []*cli.Command{serveCommand},
	}
}

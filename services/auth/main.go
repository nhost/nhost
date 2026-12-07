package main

import (
	"context"
	"log"
	"os"

	"github.com/nhost/nhost/internal/lib/clidocs"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/auth/go/cmd"
	docs "github.com/urfave/cli-docs/v3"
	"github.com/urfave/cli/v3"
)

var Version string

//go:generate oapi-codegen -config go/api/server.cfg.yaml docs/openapi.yaml
//go:generate oapi-codegen -config go/api/types.cfg.yaml docs/openapi.yaml
func main() {
	serveCmd := cmd.CommandServe()
	app := &cli.Command{ //nolint:exhaustruct
		Name:    "auth",
		Version: Version,
		Usage:   "Nhost Auth API server",
		Flags:   serveCmd.Flags,
		Commands: []*cli.Command{
			clidocs.MarkdownCommand(docs.ToMarkdown),
		},
		Action: func(ctx context.Context, command *cli.Command) error {
			ctx, stop := serveutil.SignalContext(ctx)
			defer stop()

			return serveCmd.Action(ctx, command)
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

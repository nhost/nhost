package main

import (
	"context"
	"log"
	"os"

	"github.com/nhost/nhost/internal/lib/clidocs"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/storage/cmd"
	docs "github.com/urfave/cli-docs/v3"
	"github.com/urfave/cli/v3"
	_ "go.uber.org/automaxprocs" // automatically set GOMAXPROCS to match Linux container CPU quota
)

var Version string

//go:generate oapi-codegen -config api/server.cfg.yaml controller/openapi.yaml
//go:generate oapi-codegen -config api/types.cfg.yaml controller/openapi.yaml
//go:generate gqlgenc
func main() {
	serveCmd := cmd.CommandServe()
	app := &cli.Command{ //nolint:exhaustruct
		Name:    "storage",
		Version: Version,
		Usage:   "Nhost Storage API server",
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

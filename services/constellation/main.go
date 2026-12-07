package main

//go:generate oapi-codegen -config api/spec.cfg.yaml api/openapi.yaml
//go:generate oapi-codegen -config api/server.cfg.yaml api/openapi.yaml
//go:generate oapi-codegen -config api/types.cfg.yaml api/openapi.yaml

import (
	"context"
	"log"
	"os"

	"github.com/nhost/nhost/internal/lib/clidocs"
	serveutil "github.com/nhost/nhost/internal/lib/serve"
	"github.com/nhost/nhost/services/constellation/cmd"
	metadatacmd "github.com/nhost/nhost/services/constellation/cmd/metadata"
	docs "github.com/urfave/cli-docs/v3"
	"github.com/urfave/cli/v3"
)

var Version string

func main() {
	serve := cmd.CommandServe()
	action := serve.Action
	serve.Action = func(ctx context.Context, command *cli.Command) error {
		ctx, stop := serveutil.SignalContext(ctx)
		defer stop()

		return action(ctx, command)
	}

	app := &cli.Command{ //nolint:exhaustruct
		Name:    "constellation",
		Version: Version,
		Usage:   "GraphQL backend server for Nhost",
		Commands: []*cli.Command{
			clidocs.MarkdownCommand(docs.ToMarkdown),
			serve,
			metadatacmd.CommandMetadata(),
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

package main

//go:generate oapi-codegen -config api/spec.cfg.yaml api/openapi.yaml
//go:generate oapi-codegen -config api/server.cfg.yaml api/openapi.yaml
//go:generate oapi-codegen -config api/types.cfg.yaml api/openapi.yaml

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/nhost/nhost/services/constellation/cmd"
	metadatacmd "github.com/nhost/nhost/services/constellation/cmd/metadata"
	docs "github.com/urfave/cli-docs/v3"
	"github.com/urfave/cli/v3"
)

const (
	flagOutput = "output"
)

var Version string

func markdownDocs() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct
		Name:  "docs",
		Usage: "Generate markdown documentation for the CLI",
		Flags: []cli.Flag{
			&cli.StringFlag{ //nolint:exhaustruct
				Name:  flagOutput,
				Usage: "Output file (default: stdout)",
				Value: "",
			},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			md, err := docs.ToMarkdown(cmd.Root())
			if err != nil {
				return cli.Exit("failed to generate markdown documentation: "+err.Error(), 1)
			}

			out := os.Stdout
			if output := cmd.String(flagOutput); output != "" {
				out, err = os.OpenFile(
					output,
					os.O_CREATE|os.O_WRONLY|os.O_TRUNC,
					0o644, //nolint:mnd
				)
				if err != nil {
					return cli.Exit("failed to open output file: "+err.Error(), 1)
				}
			}
			defer out.Close()

			if _, err := out.WriteString(md); err != nil {
				return cli.Exit("failed to write markdown documentation: "+err.Error(), 1)
			}

			return nil
		},
	}
}

func main() {
	serve := cmd.CommandServe()
	action := serve.Action
	serve.Action = func(ctx context.Context, command *cli.Command) error {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()

		// Let a second signal terminate the process even while the runner is draining.
		stopOnSignal := context.AfterFunc(ctx, stop)
		defer stopOnSignal()

		return action(ctx, command)
	}

	app := &cli.Command{ //nolint:exhaustruct
		Name:    "constellation",
		Version: Version,
		Usage:   "GraphQL backend server for Nhost",
		Commands: []*cli.Command{
			markdownDocs(),
			serve,
			metadatacmd.CommandMetadata(),
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

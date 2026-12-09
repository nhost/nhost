package dev

import (
	"context"
	"fmt"

	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/dockercompose"
	"github.com/urfave/cli/v3"
)

const (
	flagVolumes = "volumes"
)

func CommandDown() *cli.Command {
	return &cli.Command{ //nolint:exhaustruct
		Name:    "down",
		Aliases: []string{},
		Usage:   "Stop local development environment",
		Action:  commandDown,
		Flags: []cli.Flag{
			&cli.BoolFlag{ //nolint:exhaustruct
				Name:  flagVolumes,
				Usage: "Remove volumes",
				Value: false,
			},
		},
	}
}

func commandDown(ctx context.Context, cmd *cli.Command) error {
	ce := clienv.FromCLI(cmd)

	composeFile := ce.Path.DockerCompose()
	if !clienv.PathExists(composeFile) {
		ce.Infoln("No Nhost development environment found to stop")

		return nil
	}

	dc := dockercompose.New(ce.Path.WorkingDir(), composeFile, ce.ProjectName())

	if err := dc.Stop(ctx, cmd.Bool(flagVolumes)); err != nil {
		return fmt.Errorf("failed to stop Nhost development environment: %w", err)
	}

	return nil
}

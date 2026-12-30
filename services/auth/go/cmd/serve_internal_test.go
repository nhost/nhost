package cmd

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestGetControllerUsesServiceAuditLogger(t *testing.T) {
	t.Parallel()

	cmd := &cli.Command{Flags: []cli.Flag{
		&cli.StringFlag{Name: flagSMTPHost, Value: "postmark"},
		&cli.StringFlag{
			Name:  flagHasuraGraphqlJWTSecret,
			Value: fmt.Sprintf(`{"type":"HS256","key":%q}`, rand.Text()),
		},
	}}
	logger := slog.New(slog.DiscardHandler)

	ctrl, _, err := getController(t.Context(), cmd, nil, nil, logger)
	if err != nil {
		t.Fatal(err)
	}

	if ctrl.AuditLogger != logger {
		t.Error("controller did not receive the service logger without request attributes")
	}
}

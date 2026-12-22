package clienv_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/clienv"
	"github.com/urfave/cli/v3"
)

func TestConfig(t *testing.T) {
	const badFirst, badSecond = "invalid-private-first", "invalid-private-second"

	for _, tt := range []struct {
		name      string
		first     string
		fallback  string
		second    string
		want      time.Duration
		wantError string
	}{
		{"default", "", "", "", time.Second, ""},
		{"fallback", "", "2s", "", 2 * time.Second, ""},
		{"first source wins", "3s", badFirst, "", 3 * time.Second, ""},
		{"valid before invalid", "3s", "", badSecond, 0, "--second (CLIENV_TEST_SECOND)"},
		{"first invalid wins", badFirst, "", badSecond, 0, "--first (CLIENV_TEST_FIRST)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setTestEnv(t, "CLIENV_TEST_FIRST", tt.first)
			setTestEnv(t, "CLIENV_TEST_FALLBACK", tt.fallback)
			setTestEnv(t, "CLIENV_TEST_SECOND", tt.second)
			t.Setenv("CLIENV_TEST_SKIP", badFirst)

			cmd := &cli.Command{
				Name: "serve",
				Flags: []cli.Flag{
					&cli.DurationFlag{
						Name:    "first",
						Value:   time.Second,
						Sources: cli.EnvVars("CLIENV_TEST_FIRST", "CLIENV_TEST_FALLBACK"),
					},
					&cli.DurationFlag{
						Name: "second", Sources: cli.EnvVars("CLIENV_TEST_SECOND"),
					},
					&cli.DurationFlag{
						Name: "skip", Sources: cli.EnvVars("CLIENV_TEST_SKIP"),
					},
				},
				Action: func(context.Context, *cli.Command) error {
					t.Fatal("standalone action was called")
					return nil
				},
			}

			got, err := clienv.Config(
				t.Context(),
				cmd,
				func(cmd *cli.Command) (time.Duration, error) {
					return cmd.Duration("first"), nil
				},
				"skip",
			)
			if tt.wantError == "" {
				if err != nil || got != tt.want {
					t.Errorf("config = %s, %v; want %s, nil", got, err, tt.want)
				}

				return
			}

			if err == nil || err.Error() != "invalid environment value for "+tt.wantError {
				t.Errorf("expected a redacted error naming %s", tt.wantError)
			}
		})
	}
}

func TestConfigRequiresFlags(t *testing.T) {
	const env = "CLIENV_TEST_REQUIRED"

	for _, tt := range []struct {
		name    string
		sources cli.ValueSourceChain
		empty   bool
		want    string
	}{
		{"no source", cli.EnvVars(), false, "--required"},
		{"unset", cli.EnvVars(env), false, "--required (CLIENV_TEST_REQUIRED)"},
		{"empty", cli.EnvVars(env), true, "--required (CLIENV_TEST_REQUIRED)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.empty {
				t.Setenv(env, "")
			} else {
				setTestEnv(t, env, "")
			}

			cmd := &cli.Command{
				Name: "serve",
				Flags: []cli.Flag{&cli.StringFlag{
					Name: "required", Required: true, Sources: tt.sources,
				}},
			}

			_, err := clienv.Config(t.Context(), cmd, func(*cli.Command) (string, error) {
				t.Fatal("mapping called without the required flag")
				return "", nil
			})
			if err == nil || err.Error() != "required flags not set: "+tt.want {
				t.Fatalf("expected a missing flag error naming %s", tt.want)
			}
		})
	}
}

func TestConfigIsolatesParentCommand(t *testing.T) {
	t.Parallel()

	calls := 0

	parent := &cli.Command{
		Name: "parent",
		Flags: []cli.Flag{&cli.StringFlag{
			Name: "outer-only", Value: "outer",
		}},
		Before: func(ctx context.Context, _ *cli.Command) (context.Context, error) {
			calls++
			return ctx, nil
		},
		Action: func(ctx context.Context, _ *cli.Command) error {
			cmd := &cli.Command{Name: "serve"}

			_, err := clienv.Config(ctx, cmd, func(cmd *cli.Command) (string, error) {
				if cmd.Root() != cmd || cmd.String("outer-only") != "" {
					t.Error("config command inherited its caller's command chain")
				}

				return "", nil
			})
			if err != nil {
				return fmt.Errorf("loading config in parent: %w", err)
			}

			return nil
		},
	}
	if err := parent.Run(t.Context(), []string{parent.Name}); err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Errorf("parent Before ran %d times, want one", calls)
	}
}

func TestConfigPreservesDeadlineAndCancellation(t *testing.T) {
	t.Parallel()

	deadline := time.Now().Add(time.Minute)

	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()

	cmd := &cli.Command{
		Name: "serve",
		Before: func(runCtx context.Context, _ *cli.Command) (context.Context, error) {
			if got, ok := runCtx.Deadline(); !ok || got != deadline {
				t.Errorf("command deadline = %v, %t; want %v", got, ok, deadline)
			}

			cancel()

			select {
			case <-runCtx.Done():
			default:
				t.Error("command did not observe caller cancellation")
			}

			return runCtx, nil
		},
	}

	_, err := clienv.Config(ctx, cmd, func(*cli.Command) (string, error) {
		t.Fatal("mapping called despite cancellation")
		return "", nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Config returned %v, want context.Canceled", err)
	}
}

func setTestEnv(t *testing.T, name, value string) {
	t.Helper()
	t.Setenv(name, value)

	if value == "" {
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

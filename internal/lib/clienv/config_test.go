package clienv_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/clienv"
	"github.com/urfave/cli/v3"
)

func TestLoad(t *testing.T) {
	const badFirst, badSecond = "invalid-private-first", "invalid-private-second"

	for _, tt := range []struct {
		name      string
		first     string
		fallback  string
		second    string
		want      time.Duration
		wantError string
		wantVars  []string
	}{
		{"default", "", "", "", time.Second, "", nil},
		{"fallback", "", "2s", "", 2 * time.Second, "", []string{"CLIENV_TEST_FALLBACK"}},
		{"first source wins", "3s", badFirst, "", 3 * time.Second, "", []string{"CLIENV_TEST_FIRST"}},
		{"valid before invalid", "3s", "", badSecond, 0, "CLIENV_TEST_SECOND", nil},
		{"first invalid wins", badFirst, "", badSecond, 0, "CLIENV_TEST_FIRST", nil},
		{"invalid fallback", "", badFirst, "", 0, "CLIENV_TEST_FALLBACK", nil},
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

			before := os.Environ()

			consumed, err := clienv.Load(cmd, "skip")
			if !slices.Equal(consumed, tt.wantVars) {
				t.Errorf("consumed names = %q; want %q", consumed, tt.wantVars)
			}

			if !slices.Equal(before, os.Environ()) {
				t.Error("Load changed the environment")
			}

			if tt.wantError == "" {
				if got := cmd.Duration("first"); err != nil || got != tt.want {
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

func TestLoadEmptySources(t *testing.T) {
	t.Setenv("CLIENV_TEST_STRING", "")
	t.Setenv("CLIENV_TEST_BOOL", "")
	t.Setenv("CLIENV_TEST_DURATION", "")
	t.Setenv("CLIENV_TEST_FALLBACK", "1s")

	cmd := &cli.Command{Name: "serve", Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "text",
			Sources: cli.EnvVars("CLIENV_TEST_STRING", "CLIENV_TEST_FALLBACK"),
		},
		&cli.BoolFlag{
			Name:    "enabled",
			Value:   true,
			Sources: cli.EnvVars("CLIENV_TEST_BOOL", "CLIENV_TEST_FALLBACK"),
		},
		&cli.DurationFlag{
			Name:    "timeout",
			Sources: cli.EnvVars("CLIENV_TEST_DURATION", "CLIENV_TEST_FALLBACK"),
		},
	}}

	consumed, err := clienv.Load(cmd)
	if got := cmd.Duration("timeout"); err != nil || got != time.Second {
		t.Fatalf("config = %s, %v; want 1s, nil", got, err)
	}

	if cmd.Bool("enabled") {
		t.Error("empty boolean should be false")
	}

	want := []string{"CLIENV_TEST_STRING", "CLIENV_TEST_BOOL", "CLIENV_TEST_FALLBACK"}
	if !slices.Equal(consumed, want) {
		t.Errorf("consumed names = %q; want %q", consumed, want)
	}
}

// Like Auth's enum flags, the flag value is a pointer but Get returns a string.
type testMode string

func (m *testMode) Get() any       { return string(*m) }
func (m *testMode) String() string { return string(*m) }

var errInvalidMode = errors.New("invalid mode")

func (m *testMode) Set(value string) error {
	if value != "auto" && value != "manual" {
		return errInvalidMode
	}

	*m = testMode(value)

	return nil
}

func TestLoadEmptyEnumSource(t *testing.T) {
	for _, tt := range []struct {
		name      string
		fallback  string
		limit     string
		wantError string
	}{
		{"malformed later flag", "", "bad", "invalid environment value for CLIENV_TEST_LIMIT"},
		{"valid fallback", "manual", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLIENV_TEST_MODE", "")
			setTestEnv(t, "CLIENV_TEST_FALLBACK", tt.fallback)
			setTestEnv(t, "CLIENV_TEST_LIMIT", tt.limit)

			mode := testMode("auto")
			cmd := &cli.Command{Name: "serve", Flags: []cli.Flag{
				&cli.GenericFlag{
					Name:    "mode",
					Value:   &mode,
					Sources: cli.EnvVars("CLIENV_TEST_MODE", "CLIENV_TEST_FALLBACK"),
				},
				&cli.IntFlag{Name: "limit", Sources: cli.EnvVars("CLIENV_TEST_LIMIT")},
			}}

			consumed, err := clienv.Load(cmd)
			if tt.wantError != "" {
				if err == nil || err.Error() != tt.wantError {
					t.Errorf("error = %v; want %s", err, tt.wantError)
				}

				return
			}

			if got := cmd.String("mode"); err != nil || got != tt.fallback {
				t.Fatalf("mode = %q, %v; want %q, nil", got, err, tt.fallback)
			}

			if !slices.Equal(consumed, []string{"CLIENV_TEST_FALLBACK"}) {
				t.Errorf("consumed names = %q; want only CLIENV_TEST_FALLBACK", consumed)
			}
		})
	}
}

func TestLoadRequiresSettings(t *testing.T) {
	const env = "CLIENV_TEST_REQUIRED"

	setTestEnv(t, "CLIENV_TEST_FALLBACK", "")

	for _, tt := range []struct {
		name    string
		sources cli.ValueSourceChain
		empty   bool
		want    string
	}{
		{"unset", cli.EnvVars(env), false, env},
		{"empty", cli.EnvVars(env), true, env},
		{
			"unset aliases", cli.EnvVars(env, "CLIENV_TEST_FALLBACK"), false,
			"CLIENV_TEST_REQUIRED or CLIENV_TEST_FALLBACK",
		},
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

			_, err := clienv.Load(cmd)
			if err == nil || err.Error() != "missing required settings: "+tt.want {
				t.Fatalf("expected a missing setting error naming %s", tt.want)
			}
		})
	}
}

var errInvalidLimit = errors.New("private validator error")

func TestLoadErrors(t *testing.T) {
	for _, tt := range []struct {
		name, limit, want string
	}{
		{
			"several missing", "",
			"missing required settings: CLIENV_TEST_FIRST or CLIENV_TEST_FALLBACK, CLIENV_TEST_LIMIT",
		},
		{"parse before missing", "bad", "invalid environment value for CLIENV_TEST_LIMIT"},
		{"validator before missing", "-1", "invalid environment value for CLIENV_TEST_LIMIT"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLIENV_TEST_FIRST", "")
			t.Setenv("CLIENV_TEST_FALLBACK", "unused")
			setTestEnv(t, "CLIENV_TEST_LIMIT", tt.limit)
			t.Setenv("CLIENV_TEST_LATER", "invalid-private")

			cmd := &cli.Command{Flags: []cli.Flag{
				&cli.StringFlag{
					Name: "first", Required: true,
					Sources: cli.EnvVars("CLIENV_TEST_FIRST", "CLIENV_TEST_FALLBACK"),
				},
				&cli.IntFlag{
					Name: "limit", Required: true, Sources: cli.EnvVars("CLIENV_TEST_LIMIT"),
					Validator: func(int) error { return errInvalidLimit },
				},
				&cli.StringFlag{Name: "later", Sources: cli.EnvVars("CLIENV_TEST_LATER")},
			}}

			_, err := clienv.Load(cmd)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("error = %v; want %s", err, tt.want)
			}
		})
	}
}

func TestLoadStringSlice(t *testing.T) {
	t.Setenv("CLIENV_TEST_LIST", "first,second")

	cmd := &cli.Command{Flags: []cli.Flag{
		&cli.StringSliceFlag{Name: "list", Sources: cli.EnvVars(" CLIENV_TEST_LIST ")},
	}}

	consumed, err := clienv.Load(cmd)
	if err != nil {
		t.Fatal(err)
	}

	if got := cmd.StringSlice("list"); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("list = %q; want first and second", got)
	}

	if !slices.Equal(consumed, []string{"CLIENV_TEST_LIST"}) {
		t.Errorf("consumed names = %q; want only CLIENV_TEST_LIST", consumed)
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

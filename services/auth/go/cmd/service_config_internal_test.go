package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/server"
	"github.com/urfave/cli/v3"
)

const (
	testEncryptionKey = "fixture-encryption-key"
	testVersion       = "fixture-auth-version"
)

func clearAuthEnv(t *testing.T) {
	t.Helper()

	for _, flag := range CommandServe().Flags {
		docFlag, ok := flag.(cli.DocGenerationFlag)
		if !ok {
			t.Fatalf("flag %q cannot declare environment sources", flag.Names()[0])
		}

		for _, key := range docFlag.GetEnvVars() {
			t.Setenv(key, "")

			if err := os.Unsetenv(key); err != nil {
				t.Fatalf("unset %s: %v", key, err)
			}
		}
	}
}

func runConfigCommand(t *testing.T, args []string, action cli.ActionFunc) {
	t.Helper()

	cmd := CommandServe()
	cmd.Name = "auth"
	cmd.Version = testVersion
	cmd.Action = action

	if err := cmd.Run(t.Context(), append([]string{"auth"}, args...)); err != nil {
		t.Fatalf("parse Auth flags: %v", err)
	}
}

func readServiceConfig(t *testing.T, args ...string) server.Config {
	t.Helper()

	var cfg server.Config

	runConfigCommand(t, args, func(_ context.Context, cmd *cli.Command) error {
		cfg = configFromCommand(cmd)
		return nil
	})

	return cfg
}

func dumpServiceConfig(t *testing.T, cfg *server.Config) string {
	t.Helper()

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal Auth config: %v", err)
	}

	return string(b) + "\n"
}

func assertConfigGolden(t *testing.T, path string, cfg *server.Config) {
	t.Helper()

	got := dumpServiceConfig(t, cfg)

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read Auth config golden: %v", err)
	}

	if diff := cmp.Diff(string(want), got); diff != "" {
		t.Errorf("unexpected Auth config (-want +got):\n%s", diff)
	}
}

func nonBooleanSentinel(t *testing.T, flag cli.Flag, index int) string {
	t.Helper()

	name := flag.Names()[0]
	fixture := "fixture-" + name
	// Include the flag's index so flags of the same numeric type cannot swap unnoticed.
	number := strconv.Itoa(10000 + index)

	switch flag.(type) {
	case *cli.StringFlag:
		// Secret-bearing flags use distinct placeholders that the repository's
		// Betterleaks configuration already ignores, so the golden file needs no
		// scanner exception.
		switch name {
		case flagSMTPPassword:
			return "password"
		case flagHasuraAdminSecret:
			return "test-admin-secret"
		}

		return fixture
	case *cli.StringSliceFlag:
		return fixture + "-first," + fixture + "-second"
	case *cli.IntFlag, *cli.UintFlag:
		return number
	case *cli.DurationFlag:
		return number + "ms"
	case *cli.GenericFlag:
		// Valid non-default enum values; these four enums have disjoint alternatives.
		switch name {
		case flagGravatarDefault:
			return "identicon"
		case flagGravatarRating:
			return "pg"
		case flagSMTPAuthMethod:
			return "LOGIN"
		case flagRequireElevatedClaim:
			return "required"
		}
	}

	t.Fatalf("no sentinel for %s (%T)", name, flag)

	return ""
}

//nolint:paralleltest // Run the real CLI with process-wide environment sources cleared.
func TestServiceConfigGoldens(t *testing.T) {
	clearAuthEnv(t)

	tests := []struct {
		name string
		path string
		args []string
	}{
		{
			"defaults",
			"testdata/config_defaults.golden",
			[]string{"--" + flagEncryptionKey + "=" + testEncryptionKey},
		},
		{"all non-boolean flags", "testdata/config_all_flags.golden", nil},
	}

	for i, flag := range CommandServe().Flags {
		if _, ok := flag.(*cli.BoolFlag); ok {
			continue
		}

		tests[1].args = append(
			tests[1].args,
			"--"+flag.Names()[0]+"="+nonBooleanSentinel(t, flag, i),
		)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := readServiceConfig(t, tt.args...)
			assertConfigGolden(t, tt.path, &cfg)
		})
	}
}

func configFields(t *testing.T, cfg *server.Config) map[string]any {
	t.Helper()

	var fields map[string]any
	if err := json.Unmarshal([]byte(dumpServiceConfig(t, cfg)), &fields); err != nil {
		t.Fatalf("decode config dump: %v", err)
	}

	return fields
}

func toggleConfigField(t *testing.T, fields map[string]any, path string) {
	t.Helper()

	parts := strings.Split(path, ".")
	for _, part := range parts[:len(parts)-1] {
		nested, ok := fields[part].(map[string]any)
		if !ok {
			t.Fatalf("expected config group %q in %q", part, path)
		}

		fields = nested
	}

	leaf := parts[len(parts)-1]

	value, ok := fields[leaf].(bool)
	if !ok {
		t.Fatalf("expected boolean config field %q", path)
	}

	fields[leaf] = !value
}

//nolint:paralleltest // Run the real CLI with process-wide environment sources cleared.
func TestServiceConfigBooleans(t *testing.T) {
	clearAuthEnv(t)

	required := "--" + flagEncryptionKey + "=" + testEncryptionKey
	defaults := readServiceConfig(t, required)

	tests := []struct {
		name  string
		field string
	}{
		{flagDebug, ""},         // CLI only
		{flagLogFormatTEXT, ""}, // CLI only
		{flagConcealErrors, "Users.ConcealErrors"},
		{flagDisableSignup, "Users.DisableSignup"},
		{flagDisableNewUsers, "Users.DisableNewUsers"},
		{flagGravatarEnabled, "Users.GravatarEnabled"},
		{flagPasswordHIBPEnabled, "Users.PasswordHIBPEnabled"},
		{flagEmailSigninEmailVerifiedRequired, "Users.RequireEmailVerification"},
		{flagEmailPasswordlessEnabled, "Users.EmailPasswordlessEnabled"},
		{flagAnonymousUsersEnabled, "Users.AnonymousUsersEnabled"},
		{flagSMTPSecure, "SMTP.Secure"},
		{flagOTPEmailEnabled, "OTP.EmailEnabled"},
		{flagOTPSmsEnabled, "OTP.SMSEnabled"},
		{flagWebauthnEnabled, "WebAuthn.Enabled"},
		{flagTOTPEnabled, "TOTP.Enabled"},
		{flagDisableAutoSignup, "OAuth.DisableAutoSignup"},
		{flagGoogleEnabled, "OAuth.Google.Enabled"},
		{flagGithubEnabled, "OAuth.GitHub.Enabled"},
		{flagAppleEnabled, "OAuth.Apple.Enabled"},
		{flagLinkedInEnabled, "OAuth.LinkedIn.Enabled"},
		{flagDiscordEnabled, "OAuth.Discord.Enabled"},
		{flagSpotifyEnabled, "OAuth.Spotify.Enabled"},
		{flagTwitchEnabled, "OAuth.Twitch.Enabled"},
		{flagGitlabEnabled, "OAuth.GitLab.Enabled"},
		{flagBitbucketEnabled, "OAuth.Bitbucket.Enabled"},
		{flagWorkosEnabled, "OAuth.WorkOS.Enabled"},
		{flagAzureadEnabled, "OAuth.AzureAD.Enabled"},
		{flagEntraIDEnabled, "OAuth.EntraID.Enabled"},
		{flagFacebookEnabled, "OAuth.Facebook.Enabled"},
		{flagWindowsliveEnabled, "OAuth.WindowsLive.Enabled"},
		{flagStravaEnabled, "OAuth.Strava.Enabled"},
		{flagTwitterEnabled, "OAuth.Twitter.Enabled"},
		{flagOAuth2ProviderEnabled, "OAuth2Provider.Enabled"},
		{flagOAuth2ProviderCIMDEnabled, "OAuth2Provider.CIMDEnabled"},
		{flagOAuth2ProviderCIMDAllowInsecureTransport, "OAuth2Provider.CIMDAllowInsecureTransport"},
		{flagRateLimitEnable, "RateLimit.Enabled"},
		{flagRateLimitEmailIsGlobal, "RateLimit.EmailIsGlobal"},
		{flagEnableChangeEnv, "EnableChangeEnv"},
	}

	names := make([]string, 0, len(tests))
	for _, tt := range tests {
		names = append(names, tt.name)
	}

	var declared []string

	cliDefaults := make(map[string]bool)
	for _, flag := range CommandServe().Flags {
		if boolFlag, ok := flag.(*cli.BoolFlag); ok {
			name := boolFlag.Names()[0]
			declared = append(declared, name)
			cliDefaults[name] = boolFlag.Value
		}
	}

	slices.Sort(names)
	slices.Sort(declared)

	if diff := cmp.Diff(declared, names); diff != "" {
		t.Fatalf("boolean flag coverage (-declared +tested):\n%s", diff)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := configFields(t, &defaults)
			if tt.field != "" {
				toggleConfigField(t, want, tt.field)
			}

			arg := fmt.Sprintf("--%s=%t", tt.name, !cliDefaults[tt.name])

			got := readServiceConfig(t, required, arg)
			if diff := cmp.Diff(want, configFields(t, &got)); diff != "" {
				t.Errorf("wrong Auth config change (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStandaloneIgnoresEngineSettings(t *testing.T) {
	clearAuthEnv(t)
	t.Setenv("AUTH_DATABASE_URL", "postgres://pool")
	t.Setenv("AUTH_MIGRATIONS_DATABASE_URL", "postgres://migrations")
	t.Setenv("AUTH_JWT_SECRET", "test-placeholder")

	cfg := readServiceConfig(t, "--"+flagEncryptionKey+"="+testEncryptionKey)
	assertConfigGolden(t, "testdata/config_defaults.golden", &cfg)
}

func TestServiceConfigPostgresPrecedence(t *testing.T) {
	clearAuthEnv(t)

	tests := []struct {
		name string
		env  map[string]string
		args []string
		want server.PostgresConfig
	}{
		{
			name: "CLI overrides environment and explicitly empty migration URL falls back",
			env: map[string]string{
				"POSTGRES_CONNECTION":            "postgres://environment",
				"POSTGRES_MIGRATIONS_CONNECTION": "postgres://environment-migrations",
			},
			args: []string{
				"--" + flagPostgresConnection + "=postgres://cli",
				"--" + flagPostgresMigrationsConnection + "=",
			},
			want: server.PostgresConfig{URL: "postgres://cli", MigrationsURL: ""},
		},
		{
			name: "primary environment variable wins and explicit migrations URL is used",
			env: map[string]string{
				"POSTGRES_CONNECTION":            "postgres://primary",
				"HASURA_GRAPHQL_DATABASE_URL":    "postgres://secondary",
				"POSTGRES_MIGRATIONS_CONNECTION": "postgres://migrations",
			},
			args: nil,
			want: server.PostgresConfig{
				URL:           "postgres://primary",
				MigrationsURL: "postgres://migrations",
			},
		},
		{
			name: "secondary environment variable is the fallback",
			env: map[string]string{
				"HASURA_GRAPHQL_DATABASE_URL": "postgres://secondary",
			},
			args: nil,
			want: server.PostgresConfig{URL: "postgres://secondary", MigrationsURL: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			cfg := readServiceConfig(
				t,
				append([]string{"--" + flagEncryptionKey + "=" + testEncryptionKey}, tt.args...)...)
			if diff := cmp.Diff(tt.want, cfg.Postgres); diff != "" {
				t.Errorf("wrong Postgres config (-want +got):\n%s", diff)
			}
		})
	}
}

//nolint:paralleltest // Run the real CLI with process-wide environment sources cleared.
func TestLogFlagsRedaction(t *testing.T) {
	clearAuthEnv(t)

	// Pin the current redaction set independently of the implementation's name heuristic.
	redacted := []string{
		flagEncryptionKey,
		flagPostgresConnection,
		flagPostgresMigrationsConnection,
		flagHasuraAdminSecret,
		flagHasuraGraphqlJWTSecret,
		flagPasswordMinLength,
		flagPasswordHIBPEnabled,
		flagEmailPasswordlessEnabled,
		flagAccessTokensExpiresIn,
		flagRefreshTokenExpiresIn,
		flagSMTPPassword,
		flagSMSTwilioAuthToken,
		flagSMSModicaPassword,
		flagSMSGenericHeaders,
		flagGoogleClientID,
		flagGoogleClientSecret,
		flagGithubClientID,
		flagGithubClientSecret,
		flagGithubTokenURL,
		flagAppleClientID,
		flagAppleKeyID,
		flagApplePrivateKey,
		flagLinkedInClientID,
		flagLinkedInClientSecret,
		flagDiscordClientID,
		flagDiscordClientSecret,
		flagSpotifyClientID,
		flagSpotifyClientSecret,
		flagTwitchClientID,
		flagTwitchClientSecret,
		flagGitlabClientID,
		flagGitlabClientSecret,
		flagBitbucketClientID,
		flagBitbucketClientSecret,
		flagWorkosClientID,
		flagWorkosClientSecret,
		flagAzureadClientID,
		flagAzureadClientSecret,
		flagEntraIDClientID,
		flagEntraIDClientSecret,
		flagFacebookClientID,
		flagFacebookClientSecret,
		flagWindowsliveClientID,
		flagWindowsliveClientSecret,
		flagStravaClientID,
		flagStravaClientSecret,
		flagTwitterConsumerKey,
		flagTwitterConsumerSecret,
		flagOAuth2ProviderAccessTokenTTL,
		flagOAuth2ProviderRefreshTokenTTL,
		flagTurnstileSecret,
	}

	var args []string

	sentinels := make(map[string]string, len(redacted))
	for i, flag := range CommandServe().Flags {
		name := flag.Names()[0]
		if !slices.Contains(redacted, name) {
			continue
		}

		if boolFlag, ok := flag.(*cli.BoolFlag); ok {
			args = append(args, fmt.Sprintf("--%s=%t", name, !boolFlag.Value))
			continue
		}

		sentinel := nonBooleanSentinel(t, flag, i)
		sentinels[name] = sentinel
		args = append(args, "--"+name+"="+sentinel)
	}

	var log bytes.Buffer
	runConfigCommand(t, args, func(ctx context.Context, cmd *cli.Command) error {
		logFlags(ctx, slog.New(slog.NewJSONHandler(&log, nil)), cmd)
		return nil
	})

	var entry struct {
		Flags map[string]any
	}
	if err := json.Unmarshal(log.Bytes(), &entry); err != nil {
		t.Fatalf("decode Auth startup log: %v", err)
	}

	for _, name := range redacted {
		if entry.Flags[name] != "********" {
			t.Errorf("--%s was not masked in the startup log", name)
		}
	}

	for name, sentinel := range sentinels {
		for _, value := range entry.Flags {
			if strings.Contains(fmt.Sprint(value), sentinel) {
				t.Errorf("--%s sentinel was present in the startup log", name)
			}
		}
	}
}

// TestServeRejectsShortRateLimitInterval runs the standalone serve action with
// rate limiting enabled and a zero email interval, and checks that the typed
// configuration reaches the service's validation. The pool connects lazily, so
// this cannot show that validation ran before it opened; the server package
// proves that with a pool opener that fails the test. With rate limiting
// disabled, the same zero interval is ignored and startup gets as far as the
// unreachable migration database.
//
//nolint:paralleltest // Run the real CLI with process-wide environment sources cleared.
func TestServeRejectsShortRateLimitInterval(t *testing.T) {
	clearAuthEnv(t)

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			"enabled",
			[]string{"--" + flagRateLimitEnable, "--" + flagRateLimitEmailInterval + "=0s"},
			"invalid email rate limit interval 0s (--rate-limit-email-interval, AUTH_RATE_LIMIT_EMAIL_INTERVAL)",
		},
		// Disabled rate limiting ignores the zero interval, so startup gets as
		// far as the unreachable migration database.
		{
			"disabled",
			[]string{"--" + flagRateLimitEmailInterval + "=0s"},
			"failed to apply migrations",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := CommandServe()
			cmd.Name = "auth"
			cmd.Version = testVersion
			cmd.Writer, cmd.ErrWriter = io.Discard, io.Discard

			err := cmd.Run(t.Context(), append([]string{
				"auth",
				"--" + flagEncryptionKey + "=" + strings.Repeat("ab", 32),
				"--" + flagPostgresConnection + "=postgres://user:secret@127.0.0.1:1/db?connect_timeout=1",
				"--" + flagPort + "=0",
			}, tc.args...))
			switch {
			case err == nil:
				t.Fatal("serve returned no error; want a startup failure")
			case !strings.Contains(err.Error(), tc.want):
				t.Fatalf("serve error = %v; want it to contain %q", err, tc.want)
			case tc.name == "disabled" && !strings.Contains(err.Error(), "127.0.0.1:1"):
				t.Fatalf("serve error = %v; want the unreachable database 127.0.0.1:1", err)
			}
		})
	}
}

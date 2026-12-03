package server

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"
	"github.com/nhost/nhost/services/auth/go/controller"
)

func TestServiceConfigSlicesAreNotMutated(t *testing.T) {
	t.Parallel()

	cfg := Config{
		ServerURL: "https://auth.example.test",
		ClientURL: "https://app.example.test",
		Users: UsersConfig{
			DefaultRole:         "user",
			DefaultAllowedRoles: []string{"", "me"},
			DefaultLocale:       "en",
			AllowedLocales:      []string{"", "fr"},
			AllowedEmailDomains: []string{"", "example.test"},
			BlockedEmailDomains: []string{"", "blocked.test"},
			AllowedEmails:       []string{"", "good@example.test"},
			BlockedEmails:       []string{"", "bad@blocked.test"},
		},
		WebAuthn: WebAuthnConfig{
			RPOrigins:          []string{"", "https://other.example.test"},
			AttestationTimeout: 7 * time.Second,
		},
	}
	want := dumpConfig(t, &cfg)

	first, err := getConfig(&cfg)
	if err != nil {
		t.Fatalf("build controller config: %v", err)
	}

	if first.WebauhtnAttestationTimeout != 7*time.Second {
		t.Errorf("controller attestation timeout = %s; want 7s", first.WebauhtnAttestationTimeout)
	}

	second, err := getConfig(&cfg)
	if err != nil {
		t.Fatalf("rebuild controller config: %v", err)
	}

	if diff := cmp.Diff(first, second); diff != "" {
		t.Errorf("controller config changed on reuse (-first +second):\n%s", diff)
	}

	if diff := cmp.Diff(want, dumpConfig(t, &cfg)); diff != "" {
		t.Errorf(
			"building controller config mutated the service config (-before +after):\n%s",
			diff,
		)
	}
}

func dumpConfig(t *testing.T, cfg *Config) string {
	t.Helper()

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

// TestWebAuthnAttestationTimeoutReachesController builds the controller's
// WebAuthn from the typed config and checks the timeout a registration
// challenge offers the client. Zero keeps the library default.
func TestWebAuthnAttestationTimeoutReachesController(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		timeout time.Duration
		wantMS  int
	}{
		{7 * time.Second, 7000},
		{0, 300000},
	} {
		t.Run(tc.timeout.String(), func(t *testing.T) {
			t.Parallel()

			checkAttestationTimeout(t, tc.timeout, tc.wantMS)
		})
	}
}

func checkAttestationTimeout(t *testing.T, timeout time.Duration, wantMS int) {
	t.Helper()

	cfg := Config{ServerURL: "https://auth.example.test", ClientURL: "https://app.example.test"}
	cfg.Users.DefaultRole = "user"
	cfg.Users.DefaultLocale = "en"
	cfg.WebAuthn = WebAuthnConfig{
		Enabled:            true,
		RPID:               "example.test",
		RPName:             "Example",
		RPOrigins:          []string{"https://app.example.test"},
		AttestationTimeout: timeout,
	}

	ctrlConfig, err := getConfig(&cfg)
	if err != nil {
		t.Fatal(err)
	}

	wa, err := controller.NewWebAuthn(ctrlConfig)
	if err != nil {
		t.Fatal(err)
	}

	challenge, apiErr := wa.BeginRegistration(
		t.Context(),
		controller.WebauthnUser{
			ID: uuid.New(), Name: "user", Email: "user@example.test",
			Credentials: nil, Discoverable: false,
		},
		nil,
		slog.New(slog.DiscardHandler),
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}

	if got := challenge.Response.Timeout; got != wantMS {
		t.Errorf("timeout %s: challenge offers %dms; want %dms", timeout, got, wantMS)
	}
}

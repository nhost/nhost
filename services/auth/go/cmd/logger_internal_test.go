package cmd

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/lmittmann/tint"
	"github.com/nhost/nhost/services/auth/go/middleware"
)

func TestRedactOIDCLogAttr(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		url  string
		want string
	}{
		{
			url:  "/v1/oidc/authentik/callback?code=private&state=private",
			want: "/v1/oidc/authentik/callback",
		},
		{
			url:  "/link/oidc/authentik?state=private",
			want: "/link/oidc/authentik",
		},
		{
			url:  "/signup/oidc/authentik?state=private",
			want: "/signup/oidc/authentik",
		},
		{
			url:  "/v1/%6fidc/authentik/callback?code=private",
			want: "/v1/%6fidc/authentik/callback",
		},
		{
			url:  "/signin/provider/google?state=example",
			want: "/signin/provider/google",
		},
		{
			url:  "/v1/signup/provider/apple?connect=private",
			want: "/v1/signup/provider/apple",
		},
		{
			url:  "/v1/signin/provider/google/callback?code=private&state=private",
			want: "/v1/signin/provider/google/callback",
		},
		{
			url:  "/other?state=example",
			want: "/other?state=example",
		},
	} {
		var output bytes.Buffer
		for _, handler := range []slog.Handler{
			slog.NewJSONHandler(&output, &slog.HandlerOptions{ReplaceAttr: middleware.RedactProviderRequestURL}),
			tint.NewHandler(&output, &tint.Options{ReplaceAttr: middleware.RedactProviderRequestURL}),
		} {
			output.Reset()
			slog.New(handler).
				With(slog.Group("request", slog.String("url", tc.url))).
				Info("request completed")

			if !strings.Contains(output.String(), tc.want) ||
				(tc.want != tc.url && strings.Contains(output.String(), "?")) {
				t.Errorf("wrong request URL in %s", output.String())
			}
		}
	}

	if !isSecret(flagOIDCProviders) {
		t.Error("OIDC provider configuration must be redacted from startup logs")
	}
}

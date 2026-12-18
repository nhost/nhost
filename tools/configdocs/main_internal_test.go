package main

import (
	"os"
	"strings"
	"testing"
)

func TestGenerateOIDCProvider(t *testing.T) {
	t.Parallel()

	const schemaPath = "../../vendor/github.com/nhost/be/services/mimir/schema/schema.cue"

	src, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read vendored schema: %v", err)
	}

	got, err := generate(schemaPath, src)
	if err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	_, section, ok := strings.Cut(got, "### OIDCProvider\n\n")
	if !ok {
		t.Fatal("OIDCProvider section missing")
	}

	section, _, _ = strings.Cut(section, "\n### ")

	for _, alias := range []string{"httpsURL", "oauthValue", "_openidScopePresent", "_clientSecretPresent"} {
		if strings.Contains(section, alias) {
			t.Errorf("OIDCProvider section contains internal schema identifier %q", alias)
		}
	}

	tests := []struct {
		name string
		want string
	}{
		{"section description", "OpenID Connect provider configuration."},
		{
			"issuer constraints",
			"HTTPS issuer URL configured in the identity provider. User info, query strings, and fragments are disallowed.",
		},
		{
			"discovery fallback",
			"HTTPS discovery endpoint without user info or a fragment. Omit this field or set it to an empty string " +
				"to derive the discovery endpoint from the issuer.",
		},
		{
			"OAuth characters",
			"Use non-empty printable ASCII",
		},
		{
			"required scope",
			"A non-empty list must include `openid`. Auth defaults to `openid`, `email`, and `profile` when the list is omitted or empty.",
		},
		{"non-blank secret", "The value must be non-blank and can come from a project secret."},
		{"issuer type", "| `issuer` | `string` |"},
		{"optional discovery type", "| `discoveryUrl?` | `string` \\| `\"\"` |"},
		{"client ID type", "| `clientId` | `string` |"},
		{"scope list type", "| `scopes?` | list of `string` |"},
		{"audience list type", "| `audiences?` | list of `string` |"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if !strings.Contains(section, tt.want) {
				t.Errorf("OIDCProvider section does not contain %q", tt.want)
			}
		})
	}
}

func TestGenerate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		schema  string
		want    string
		wantErr string
	}{
		{
			name:    "invalid cue",
			schema:  "#Config: {",
			wantErr: "parse cue",
		},
		{
			name:    "missing root",
			schema:  "#Other: {}",
			wantErr: errMissingConfig.Error(),
		},
		{
			name:    "non-struct root",
			schema:  "#Config: string",
			wantErr: errInvalidConfig.Error(),
		},
		{
			name: "valid root",
			schema: `#Config: { auth: #Auth }
#Auth: { enabled: bool | *true }
`,
			want: "| [`auth`](#auth) |",
		},
		{
			name: "inline code in field descriptions is literal but remains inside the table cell",
			schema: "#Config: { auth: #Auth }\n#Auth: {\n" +
				"// Use `https://<subdomain>.nhost.run` or ``a`b|{c}<d>``; not <tag> or {expr}.\n" +
				"audience?: string\n}",
			want: "Use `https://<subdomain>.nhost.run` or ``a`b\\|{c}<d>``; not &lt;tag&gt; or \\{expr\\}.",
		},
		{
			name: "escaped and unmatched backticks do not protect prose",
			schema: "#Config: { auth: #Auth }\n#Auth: {\n" +
				"// Escaped \\`<a> and unmatched `<b>.\nname: string\n}",
			want: "Escaped \\`&lt;a&gt; and unmatched `&lt;b&gt;.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := generate("schema.cue", []byte(tt.schema))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("generate() error = %v, want to contain %q", err, tt.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("generate() error = %v", err)
			}

			if !strings.Contains(got, tt.want) {
				t.Errorf("generate() output does not contain %q", tt.want)
			}
		})
	}
}

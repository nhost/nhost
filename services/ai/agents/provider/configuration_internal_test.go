package provider

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestBuildConfiguredProviders(t *testing.T) {
	t.Parallel()

	maxName := strings.Repeat("a", 63)
	tests := []struct {
		name      string
		raw       string
		wantNames []string
	}{
		{name: "unset", raw: "", wantNames: nil},
		{name: "whitespace", raw: " \n\t\r ", wantNames: nil},
		{name: "empty array", raw: "[]", wantNames: nil},
		{
			name:      "omitted headers",
			raw:       providerDeclarationJSON("openai", "https://api.openai.com/v1", ""),
			wantNames: []string{"openai"},
		},
		{
			name: "empty headers",
			raw: providerDeclarationJSON(
				"openai_compatible",
				"http://localhost:11434/v1",
				`,"headers":{}`,
			),
			wantNames: []string{"openai_compatible"},
		},
		{
			name: "historical names",
			raw: "[" + strings.Join([]string{
				providerDeclarationObject("anthropic", "https://example.com/v1", ""),
				providerDeclarationObject("google", "https://example.com/v1", ""),
				providerDeclarationObject("openai", "https://example.com/v1", ""),
				providerDeclarationObject("openai_compatible", "https://example.com/v1", ""),
			}, ",") + "]",
			wantNames: []string{"anthropic", "google", "openai", "openai_compatible"},
		},
		{
			name: "type equal name",
			raw: providerDeclarationJSON(
				providerTypeOpenAIChatCompletions,
				"https://example.com/v1",
				``,
			),
			wantNames: []string{providerTypeOpenAIChatCompletions},
		},
		{
			name: "maximum name and trusted network endpoints",
			raw: "[" + strings.Join([]string{
				providerDeclarationObject(maxName, "http://127.0.0.1:8080/v1", ""),
				providerDeclarationObject("private-network", "http://10.0.0.7/v1", ""),
				providerDeclarationObject("ipv6.loopback", "http://[::1]:8080/v1", ""),
			}, ",") + "]",
			wantNames: []string{maxName, "private-network", "ipv6.loopback"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			registry, typesByName, err := BuildConfiguredProviders(t.Context(), test.raw)
			if err != nil {
				t.Fatalf("build configured providers: %v", err)
			}

			if len(registry) != len(test.wantNames) {
				t.Fatalf("registry length = %d, want %d", len(registry), len(test.wantNames))
			}

			wantTypes := make(map[string]string, len(test.wantNames))
			for _, name := range test.wantNames {
				provider, ok := registry[name]
				if !ok {
					t.Errorf("registry is missing provider %q", name)
					continue
				}

				if _, ok := provider.(*openAIChatCompletions); !ok {
					t.Errorf("provider %q has concrete type %T", name, provider)
				}

				wantTypes[name] = providerTypeOpenAIChatCompletions
			}

			if diff := cmp.Diff(wantTypes, typesByName); diff != "" {
				t.Errorf("provider type metadata mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildConfiguredProvidersOpenAIResponses(t *testing.T) {
	t.Parallel()

	raw := "[" + providerDeclarationObjectOfType(
		"responses",
		providerTypeOpenAIResponses,
		"https://api.openai.com/v1",
		`,"headers":{"Authorization":"Bearer secret"}`,
	) + "]"

	registry, typesByName, err := BuildConfiguredProviders(t.Context(), raw)
	if err != nil {
		t.Fatalf("build configured providers: %v", err)
	}

	if _, ok := registry["responses"].(*openAIResponses); !ok {
		t.Errorf("provider has concrete type %T, want *openAIResponses", registry["responses"])
	}

	wantTypes := map[string]string{"responses": providerTypeOpenAIResponses}
	if diff := cmp.Diff(wantTypes, typesByName); diff != "" {
		t.Errorf("provider type metadata mismatch (-want +got):\n%s", diff)
	}
}

func TestBuildProviderRegistryRejectsUnsupportedProviderType(t *testing.T) {
	t.Parallel()

	registry, typesByName, err := buildProviderRegistry(t.Context(), []providerDeclaration{
		{
			name:           "configured-provider",
			typeDescriptor: nil,
			configuration: endpointConfiguration{
				baseURL: "https://example.com/v1",
				headers: nil,
			},
		},
	})
	if !errors.Is(err, errInvalidAgentProviderConfiguration) {
		t.Fatalf("error = %v, want configuration error", err)
	}

	if registry != nil || typesByName != nil {
		t.Fatalf("partial result = %#v, %#v; want nil results", registry, typesByName)
	}

	for _, want := range []string{"declaration 0", "configured-provider", "unsupported provider type"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain safe context %q", err, want)
		}
	}

	if strings.Contains(err.Error(), "secret-marker") {
		t.Errorf("error exposed unsupported provider type: %v", err)
	}
}

func TestConfiguredProviderBearerTokenFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		adapter string
		respond func(*testing.T, http.ResponseWriter)
	}{
		{providerTypeAnthropicMessages, writeAnthropicMessagesStream},
		{providerTypeGoogleGemini, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeGoogleGeminiStream(t, w, "hello")
		}},
		{providerTypeOpenAIChatCompletions, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeChatCompletionsChunks(t, w, []string{
				`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `[DONE]`,
			})
		}},
		{providerTypeOpenAIResponses, func(t *testing.T, w http.ResponseWriter) {
			t.Helper()
			writeResponsesEvents(t, w, []string{completedResponsesEvent()})
		}},
	}

	for _, tt := range tests {
		t.Run(tt.adapter, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "token")
			if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
				t.Fatal(err)
			}

			headers := make(chan http.Header, 1)

			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					headers <- r.Header.Clone()

					tt.respond(t, w)
				}),
			)
			defer server.Close()

			fields := fmt.Sprintf(`,"headers":{"X-Project":"test"},"bearer_token_file":%q`, path)
			raw := "[" + providerDeclarationObjectOfType(
				"gateway",
				tt.adapter,
				server.URL,
				fields,
			) + "]"

			registry, _, err := BuildConfiguredProviders(t.Context(), raw)
			if err != nil {
				t.Fatal(err)
			}

			request := StreamRequest{
				Model:    "model",
				Messages: []Message{{Role: RoleUser, Content: "hello"}},
			}
			for _, token := range []string{"first", "rotated"} {
				if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}

				for event := range registry["gateway"].StreamResponse(t.Context(), request) {
					if event.Error != nil {
						t.Fatal(event.Error)
					}
				}

				got := <-headers
				if diff := cmp.Diff(
					[]string{"Bearer " + token},
					got.Values("Authorization"),
				); diff != "" {
					t.Errorf("authorization (-want +got):\n%s", diff)
				}

				if got.Get("X-Project") != "test" || got.Get(googleGeminiKeyHeader) != "" {
					t.Errorf("unexpected provider headers: %v", got)
				}
			}
		})
	}
}

//nolint:paralleltest // Captures the process-wide logger.
func TestProviderBearerTokenFileErrorsAreSanitized(t *testing.T) {
	var logs bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	path := filepath.Join(t.TempDir(), "secret-path")
	if err := os.WriteFile(path, []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-rotated" {
			t.Error("request did not use the rotated token")
		}

		writeResponsesEvents(t, w, []string{
			fmt.Sprintf(`{"type":"error","message":%q}`, r.Header.Get("Authorization")),
		})
	}))
	defer server.Close()

	raw := "[" + providerDeclarationObjectOfType(
		"gateway",
		providerTypeOpenAIResponses,
		server.URL,
		fmt.Sprintf(`,"bearer_token_file":%q`, path),
	) + "]"

	registry, _, err := BuildConfiguredProviders(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("secret-rotated"), 0o600); err != nil {
		t.Fatal(err)
	}

	request := StreamRequest{
		Model:    "model",
		Messages: []Message{{Role: RoleUser, Content: "hello"}},
	}

	result := collectResponsesEvents(registry["gateway"].StreamResponse(t.Context(), request))
	if result.err == nil || strings.Contains(result.err.Error(), "secret-") {
		t.Errorf("expected sanitized provider failure, got %v", result.err)
	}

	if logs.Len() == 0 || strings.Contains(logs.String(), "secret-") {
		t.Errorf("expected sanitized logs, got %q", logs.String())
	}
}

func TestBuildConfiguredProvidersRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	invalidUTF8 := string([]byte{'[', 0xff, ']'})
	longName := strings.Repeat("a", 64)
	valid := providerDeclarationObject("first", "https://example.com/v1", "")

	path := filepath.Join(t.TempDir(), "secret-marker")
	if err := os.WriteFile(path, []byte("secret-marker"), 0o600); err != nil {
		t.Fatal(err)
	}

	withFile := func(fields string) string {
		return providerDeclarationJSON(
			"p",
			"https://example.com/v1",
			`,"bearer_token_file":`+fields,
		)
	}

	tests := []struct {
		name string
		raw  string
	}{
		{name: "null token file", raw: withFile(`null`)},
		{name: "non-string token file", raw: withFile(`123`)},
		{name: "empty token file path", raw: withFile(`""`)},
		{name: "relative token file", raw: withFile(`"secret-marker"`)},
		{name: "missing token file", raw: withFile(fmt.Sprintf(`%q`, path+"-missing"))},
		{
			name: "duplicate token file",
			raw:  withFile(fmt.Sprintf(`%q,"bearer_token_file":%q`, path, path)),
		},
		{
			name: "static authorization and token file",
			raw:  withFile(fmt.Sprintf(`%q,"headers":{"aUtHoRiZaTiOn":"secret-marker"}`, path)),
		},
		{name: "null root", raw: "null"},
		{name: "object root", raw: "{}"},
		{name: "null declaration", raw: "[null]"},
		{name: "BOM", raw: "\ufeff[]"},
		{name: "invalid UTF-8", raw: invalidUTF8},
		{name: "trailing object", raw: "[] {}"},
		{name: "trailing scalar", raw: "[] true"},
		{name: "unterminated array", raw: "["},
		{name: "unknown declaration field", raw: `[{
			"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"},"unknown":"secret-marker"
		}]`},
		{name: "duplicate declaration name", raw: `[{
			"name":"p","name":"other","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"}
		}]`},
		{name: "duplicate declaration type", raw: `[{
			"name":"p","type":"openai_chat_completions","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"}
		}]`},
		{name: "duplicate declaration configuration", raw: `[{
			"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"},"configuration":{"base_url":"https://example.com/v1"}
		}]`},
		{
			name: "missing name",
			raw:  `[{"type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"}}]`,
		},
		{
			name: "missing type",
			raw:  `[{"name":"p","configuration":{"base_url":"https://example.com/v1"}}]`,
		},
		{name: "missing configuration", raw: `[{"name":"p","type":"openai_chat_completions"}]`},
		{
			name: "null configuration",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":null}]`,
		},
		{
			name: "array configuration",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":[]}]`,
		},
		{
			name: "non-string name",
			raw:  `[{"name":1,"type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1"}}]`,
		},
		{
			name: "non-string type",
			raw:  `[{"name":"p","type":1,"configuration":{"base_url":"https://example.com/v1"}}]`,
		},
		{
			name: "unknown configuration field",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","unknown":"secret-marker"}}]`,
		},
		{
			name: "duplicate base URL",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","base_url":"https://example.com/v2"}}]`,
		},
		{
			name: "duplicate headers field",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":{},"headers":{}}}]`,
		},
		{
			name: "missing base URL",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{}}]`,
		},
		{
			name: "empty base URL",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":""}}]`,
		},
		{
			name: "non-string base URL",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":1}}]`,
		},
		{
			name: "null headers",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":null}}]`,
		},
		{
			name: "array headers",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":[]}}]`,
		},
		{
			name: "non-string header",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":{"X-Secret":1}}}]`,
		},
		{
			name: "null header",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":{"X-Secret":null}}}]`,
		},
		{
			name: "exact duplicate header",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":{"X-Test":"one","X-Test":"two"}}}]`,
		},
		{
			name: "case-fold duplicate header",
			raw:  `[{"name":"p","type":"openai_chat_completions","configuration":{"base_url":"https://example.com/v1","headers":{"X-Test":"one","x-test":"two"}}}]`,
		},
		{name: "duplicate provider names", raw: "[" + valid + "," + valid + "]"},
		{
			name: "unknown provider type",
			raw:  `[{"name":"p","type":"secret-marker","configuration":{"base_url":"https://example.com/v1"}}]`,
		},
		{
			name: "empty provider name",
			raw:  providerDeclarationJSON("", "https://example.com/v1", ""),
		},
		{
			name: "64-byte provider name",
			raw:  providerDeclarationJSON(longName, "https://example.com/v1", ""),
		},
		{
			name: "uppercase provider name",
			raw:  providerDeclarationJSON("OpenAI", "https://example.com/v1", ""),
		},
		{
			name: "leading separator",
			raw:  providerDeclarationJSON("-openai", "https://example.com/v1", ""),
		},
		{
			name: "trailing separator",
			raw:  providerDeclarationJSON("openai-", "https://example.com/v1", ""),
		},
		{
			name: "repeated separator",
			raw:  providerDeclarationJSON("openai--one", "https://example.com/v1", ""),
		},
		{
			name: "separator sequence",
			raw:  providerDeclarationJSON("openai._one", "https://example.com/v1", ""),
		},
		{
			name: "userinfo URL",
			raw:  providerDeclarationJSON("p", "https://user:secret-marker@example.com/v1", ""),
		},
		{
			name: "query URL",
			raw:  providerDeclarationJSON("p", "https://example.com/v1?token=secret-marker", ""),
		},
		{
			name: "fragment URL",
			raw:  providerDeclarationJSON("p", "https://example.com/v1#secret-marker", ""),
		},
		{
			name: "complete operation URL",
			raw:  providerDeclarationJSON("p", "https://example.com/v1/chat/completions", ""),
		},
		{
			name: "unsafe common header",
			raw: providerDeclarationJSON(
				"p",
				"https://example.com/v1",
				`,"headers":{"Host":"secret-marker"}`,
			),
		},
		{
			name: "SDK-owned header",
			raw: providerDeclarationJSON(
				"p",
				"https://example.com/v1",
				`,"headers":{"X-Stainless-Secret":"secret-marker"}`,
			),
		},
		{
			name: "invalid header value",
			raw: providerDeclarationJSON(
				"p",
				"https://example.com/v1",
				`,"headers":{"X-Test":"secret-marker\u000a"}`,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			registry, typesByName, err := BuildConfiguredProviders(t.Context(), test.raw)
			if !errors.Is(err, errInvalidAgentProviderConfiguration) {
				t.Fatalf("error = %v, want configuration error", err)
			}

			if registry != nil || typesByName != nil {
				t.Fatalf("partial result = %#v, %#v; want nil results", registry, typesByName)
			}

			if strings.Contains(err.Error(), "secret-marker") ||
				strings.Contains(err.Error(), "https://") {
				t.Errorf("error exposed rejected configuration: %v", err)
			}
		})
	}
}

func TestBuildConfiguredProvidersErrorIsAttributableAndAtomic(t *testing.T) {
	t.Parallel()

	raw := "[" +
		providerDeclarationObject("first", "https://example.com/v1", "") + "," +
		providerDeclarationObject(
			"second",
			"https://example.com/secret-url-marker",
			`,"headers":{"Host":"secret-header-marker"}`,
		) + "]"

	registry, typesByName, err := BuildConfiguredProviders(t.Context(), raw)
	if !errors.Is(err, errInvalidAgentProviderConfiguration) {
		t.Fatalf("error = %v, want configuration error", err)
	}

	if registry != nil || typesByName != nil {
		t.Fatalf("partial result = %#v, %#v; want nil results", registry, typesByName)
	}

	for _, want := range []string{"declaration 1", "second", "invalid headers"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain safe context %q", err, want)
		}
	}

	for _, marker := range []string{"secret-url-marker", "secret-header-marker"} {
		if strings.Contains(err.Error(), marker) {
			t.Errorf("error exposed marker %q: %v", marker, err)
		}
	}
}

func providerDeclarationJSON(name, baseURL, headersSuffix string) string {
	return "[" + providerDeclarationObject(name, baseURL, headersSuffix) + "]"
}

func providerDeclarationObject(name, baseURL, headersSuffix string) string {
	return providerDeclarationObjectOfType(
		name,
		providerTypeOpenAIChatCompletions,
		baseURL,
		headersSuffix,
	)
}

func providerDeclarationObjectOfType(
	name string,
	providerType string,
	baseURL string,
	headersSuffix string,
) string {
	return fmt.Sprintf(
		`{"name":%q,"type":%q,"configuration":{"base_url":%q%s}}`,
		name,
		providerType,
		baseURL,
		headersSuffix,
	)
}

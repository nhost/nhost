package provider_test

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nhost/nhost/services/ai/agents/provider"
)

//nolint:paralleltest // Captures the process-wide provider logger.
func TestWithPrivateInput(t *testing.T) {
	var logs strings.Builder

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	tests := []struct{ adapter, event string }{
		{"anthropic_messages", ""},
		{"google_gemini", ""},
		{"openai_chat_completions", `{"error":"private-payload"}`},
		{"openai_responses", `{"type":"error","code":"server_error","message":"private-payload"}`},
	}
	for _, tt := range tests {
		//nolint:paralleltest // The subtests share the logger.
		t.Run(tt.adapter, func(t *testing.T) {
			logs.Reset()

			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if tt.event == "" {
						http.Error(
							w,
							`{"error":{"code":400,"message":"private-payload"}}`,
							http.StatusBadRequest,
						)

						return
					}

					w.Header().Set("Content-Type", "text/event-stream")

					if _, err := fmt.Fprintf(w, "data: %s\n\n", tt.event); err != nil {
						t.Error(err)
					}
				}),
			)
			t.Cleanup(server.Close)

			registry, _, err := provider.BuildConfiguredProviders(t.Context(), fmt.Sprintf(
				`[{"name":"test","type":%q,"configuration":{"base_url":%q}}]`,
				tt.adapter,
				server.URL,
			))
			if err != nil {
				t.Fatal(err)
			}

			req := provider.StreamRequest{
				Model:    "model",
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "private-payload"}},
			}

			var streamErr error
			for event := range registry["test"].StreamResponse(provider.WithPrivateInput(t.Context()), req) {
				if event.Type == provider.EventError {
					streamErr = event.Error
				}
			}

			if streamErr == nil || logs.Len() == 0 ||
				strings.Contains(logs.String(), "private-payload") ||
				strings.Contains(streamErr.Error(), "private-payload") {
				t.Fatal("missing failure or exposed private provider input")
			}
		})
	}
}

func TestValidateModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		model   string
		wantErr error
	}{
		{
			name:    "valid",
			model:   "provider/model",
			wantErr: nil,
		},
		{
			name:    "empty",
			model:   "",
			wantErr: provider.ErrEmptyModel,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := provider.ValidateModel(test.model)
			if !errors.Is(err, test.wantErr) {
				t.Errorf("ValidateModel(%q) error = %v, want %v", test.model, err, test.wantErr)
			}
		})
	}
}

package provider_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/provider"
)

func TestStreamUsage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		adapter string
		chunks  []string
		want    *provider.Usage
	}{
		{
			name:    "chat usage after tool finish with no choices",
			adapter: "openai_chat_completions",
			chunks: []string{
				`{"id":"chat-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"tc","function":{"name":"search","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`,
				`{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":9,"total_tokens":21,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":4},"completion_tokens_details":{"reasoning_tokens":5,"audio_tokens":1}}}`,
				`{"choices":[],"usage":{"cost":0.000000123456789123,"secret":"not public"}}`,
				`[DONE]`,
			},
			want: &provider.Usage{
				ResponseID:       "chat-1",
				InputTokens:      new(int64(12)),
				OutputTokens:     new(int64(9)),
				TotalTokens:      new(int64(21)),
				CacheReadTokens:  new(int64(0)),
				CacheWriteTokens: new(int64(4)),
				ReasoningTokens:  new(int64(5)),
				CostUSD:          new("0.000000123456789123"),
				Details:          map[string]int64{"output_audio_tokens": 1},
			},
		},
		{
			name:    "chat missing usage",
			adapter: "openai_chat_completions",
			chunks: []string{
				`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":null}`,
				`[DONE]`,
			},
		},
		{
			name:    "responses completed",
			adapter: "openai_responses",
			chunks: []string{
				`{"type":"response.completed","response":{"id":"resp-1","usage":{"input_tokens":20,"output_tokens":8,"total_tokens":28,"input_tokens_details":{"cached_tokens":11},"output_tokens_details":{"reasoning_tokens":4},"cost_usd":"0.012"}}}`,
			},
			want: &provider.Usage{
				ResponseID:      "resp-1",
				InputTokens:     new(int64(20)),
				CacheReadTokens: new(int64(11)),
				OutputTokens:    new(int64(8)),
				ReasoningTokens: new(int64(4)),
				TotalTokens:     new(int64(28)),
				CostUSD:         new("0.012"),
			},
		},
		{
			name:    "responses incomplete and unsupported currency",
			adapter: "openai_responses",
			chunks: []string{
				`{"type":"response.incomplete","response":{"id":"resp-2","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":0,"cost":1,"currency":"EUR"}}}`,
			},
			want: &provider.Usage{ResponseID: "resp-2", InputTokens: new(int64(0))},
		},
		{
			name:    "anthropic cached input and cumulative output",
			adapter: "anthropic_messages",
			chunks: []string{
				`{"type":"message_start","message":{"id":"msg-1","usage":{"input_tokens":10,"output_tokens":1,"cache_creation_input_tokens":5,"cache_read_input_tokens":2,"cache_creation":{"ephemeral_5m_input_tokens":5}}}}`,
				`{"type":"message_delta","delta":{},"usage":{"output_tokens":4}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7,"cost_usd":0}}`,
				`{"type":"message_stop"}`,
			},
			want: &provider.Usage{
				ResponseID:       "msg-1",
				InputTokens:      new(int64(17)),
				CacheReadTokens:  new(int64(2)),
				CacheWriteTokens: new(int64(5)),
				OutputTokens:     new(int64(7)),
				CostUSD:          new("0"),
				Details:          map[string]int64{"cache_write_5m_tokens": 5},
			},
		},
		{
			name:    "gemini thinking exhausted the output budget",
			adapter: "google_gemini",
			chunks: []string{
				`{"candidates":[{"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":10,"thoughtsTokenCount":50,"totalTokenCount":60}}`,
			},
			want: &provider.Usage{
				InputTokens:     new(int64(10)),
				OutputTokens:    new(int64(50)),
				ReasoningTokens: new(int64(50)),
				TotalTokens:     new(int64(60)),
			},
		},
		{
			name:    "gemini missing output and thinking counts",
			adapter: "google_gemini",
			chunks: []string{
				`{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10}}`,
			},
			want: &provider.Usage{InputTokens: new(int64(10))},
		},
		{
			name:    "gemini cumulative candidates thoughts and tool input",
			adapter: "google_gemini",
			chunks: []string{
				`{"responseId":"gemini-1","candidates":[{"content":{"parts":[{"text":"hello"}]}}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":2,"cachedContentTokenCount":6}}`,
				`{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":4,"thoughtsTokenCount":3,"toolUsePromptTokenCount":5,"totalTokenCount":24,"promptTokensDetails":[{"modality":"TEXT","tokenCount":12}]}}`,
			},
			want: &provider.Usage{
				ResponseID:      "gemini-1",
				InputTokens:     new(int64(17)),
				OutputTokens:    new(int64(7)),
				ReasoningTokens: new(int64(3)),
				CacheReadTokens: new(int64(6)),
				TotalTokens:     new(int64(24)),
				Details:         map[string]int64{"tool_input_tokens": 5, "input_text_tokens": 12},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tt.adapter == "openai_chat_completions" {
						var req struct {
							Options struct {
								IncludeUsage bool `json:"include_usage"`
							} `json:"stream_options"`
						}
						if err := json.NewDecoder(r.Body).
							Decode(&req); err != nil ||
							!req.Options.IncludeUsage {
							t.Errorf("chat usage not requested: %+v, %v", req, err)
						}
					}

					w.Header().Set("Content-Type", "text/event-stream")

					for _, chunk := range tt.chunks {
						if tt.adapter == "anthropic_messages" {
							var event struct {
								Type string `json:"type"`
							}
							if err := json.Unmarshal([]byte(chunk), &event); err != nil {
								t.Errorf("decode event: %v", err)
							}

							if _, err := fmt.Fprintf(w, "event: %s\n", event.Type); err != nil {
								t.Errorf("write event: %v", err)
							}
						}

						if _, err := fmt.Fprintf(w, "data: %s\n\n", chunk); err != nil {
							t.Errorf("write data: %v", err)
						}
					}
				}),
			)
			t.Cleanup(srv.Close)

			registry, _, err := provider.BuildConfiguredProviders(
				t.Context(),
				fmt.Sprintf(
					`[{"name":"test","type":%q,"configuration":{"base_url":%q}}]`,
					tt.adapter,
					srv.URL,
				),
			)
			if err != nil {
				t.Fatal(err)
			}

			var got *provider.Usage

			req := provider.StreamRequest{
				Model:    "test",
				Messages: []provider.Message{{Role: provider.RoleUser, Content: "test"}},
			}
			for event := range registry["test"].StreamResponse(t.Context(), req) {
				if event.Error != nil {
					t.Errorf("stream error: %v", event.Error)
				}

				if event.Type == provider.EventUsage {
					got = event.Usage
				}
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("usage mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUsageHasMetrics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		usage *provider.Usage
		want  bool
	}{
		{name: "absent"},
		{name: "response ID only", usage: &provider.Usage{ResponseID: "internal"}},
		{name: "reported zero", usage: &provider.Usage{InputTokens: new(int64)}, want: true},
		{name: "reported cost only", usage: &provider.Usage{CostUSD: new("0.00012")}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.usage.HasMetrics(); got != tt.want {
				t.Errorf("HasMetrics() = %t, want %t", got, tt.want)
			}
		})
	}
}

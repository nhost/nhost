package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGraphQLRejectsCredentialBearingEndpoints(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, endpoint string }{
		{"userinfo", "https://service:marker@hasura/v1/graphql"},
		{"query", "https://hasura/v1/graphql?key=marker"},
		{"scheme", "file:///marker"},
		{"malformed", "http://%marker"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := newGraphQLClient(tt.endpoint); !errors.Is(err, errGraphQLURL) {
				t.Fatalf("expected sanitized configuration error, got %v", err)
			}
		})
	}
}

func TestGraphQLRequestIsolation(t *testing.T) {
	t.Parallel()

	const query = `query Caller($id: Int!) { caller(id: $id) }`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]int `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).
			Decode(&request); err != nil || request.Query != query ||
			request.Variables["id"] != 7 {
			t.Error("query or variables changed in transit")
		}

		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Cookie") != "" {
			t.Error("unexpected request method, content type or cookie")
		}

		result := `{"data":{"caller":false}}`
		if r.Header.Get("X-Hasura-Role") == "user" {
			result = `{"data":{"caller":true}}`

			if r.Header.Get("X-Hasura-Admin-Secret") != "caller" ||
				r.Header.Get("Authorization") != "Bearer caller" {
				t.Error("missing caller credentials")
			}

			http.SetCookie(w, &http.Cookie{Name: "session", Value: "marker"})
		} else if r.Header.Get("Authorization") != "" || r.Header.Get("X-Hasura-Admin-Secret") != "" {
			t.Error("credentials injected into anonymous request")
		}

		if _, err := io.WriteString(w, result); err != nil {
			t.Errorf("writing response: %v", err)
		}
	}))
	defer server.Close()

	client, err := newGraphQLClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	headers := http.Header{
		"Authorization":         {"Bearer caller"},
		"X-Hasura-Admin-Secret": {"caller"},
		"X-Hasura-Role":         {"user"},
		"Cookie":                {"ignored"},
	}

	variables := map[string]any{"id": 7}

	data, err := client.execute(t.Context(), headers, query, variables)
	if err != nil || string(data) != `{"caller":true}` {
		t.Fatalf("authenticated request = %s, %v", data, err)
	}

	data, err = client.execute(t.Context(), nil, query, variables)
	if err != nil || string(data) != `{"caller":false}` {
		t.Fatalf("anonymous request = %s, %v", data, err)
	}
}

func TestGraphQLRefusesRedirects(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Error("followed redirect with caller credentials")
			return
		}

		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	client, err := newGraphQLClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	headers := http.Header{"X-Hasura-Admin-Secret": {"caller"}}

	data, err := client.execute(t.Context(), headers, "{ok}", nil)
	if !errors.Is(err, errGraphQLUnavailable) || data != nil {
		t.Errorf("redirect: data = %s, err = %v", data, err)
	}
}

type doFunc func(*http.Request) (*http.Response, error)

func (fn doFunc) Do(req *http.Request) (*http.Response, error) { return fn(req) }

func TestGraphQLFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		status       int
		body         string
		transportErr error
		want         error
	}{
		{name: "unauthorized", status: 401, body: "marker", want: errCredentials},
		{name: "forbidden", status: 403, body: "marker", want: errCredentials},
		{name: "outage", status: 503, body: "marker", want: errGraphQLUnavailable},
		{
			name:   "partial",
			status: 200,
			body:   `{"data":{"ok":true},"errors":[{"message":"marker"}]}`,
			want:   errGraphQLUnavailable,
		},
		{
			name:   "invalid JWT",
			status: 200,
			body:   `{"errors":[{"extensions":{"code":"invalid-jwt"}}]}`,
			want:   errCredentials,
		},
		{name: "missing data", status: 200, body: `{}`, want: errGraphQLUnavailable},
		{name: "null data", status: 200, body: `{"data":null}`, want: errGraphQLUnavailable},
		{
			name:   "trailing garbage",
			status: 200,
			body:   `{"data":{}}marker`,
			want:   errGraphQLUnavailable,
		},
		{
			name:         "canceled",
			transportErr: fmt.Errorf("marker: %w", context.Canceled),
			want:         context.Canceled,
		},
		{
			name:         "timeout",
			transportErr: fmt.Errorf("marker: %w", context.DeadlineExceeded),
			want:         context.DeadlineExceeded,
		},
		{name: "network", transportErr: io.ErrUnexpectedEOF, want: errGraphQLUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := graphqlClient{
				endpoint: "http://hasura",
				http: doFunc(func(*http.Request) (*http.Response, error) {
					if tt.transportErr != nil {
						return nil, tt.transportErr
					}

					return &http.Response{
						StatusCode: tt.status,
						Body:       io.NopCloser(strings.NewReader(tt.body)),
					}, nil
				}),
			}

			data, err := client.execute(t.Context(), nil, "{ok}", nil)
			if data != nil || !errors.Is(err, tt.want) || strings.Contains(err.Error(), "marker") {
				t.Errorf("execute() = %s, %v; want no data and sanitized %v", data, err, tt.want)
			}
		})
	}
}

func TestGraphQLSizeLimits(t *testing.T) {
	t.Parallel()

	client := graphqlClient{
		endpoint: "http://hasura",
		http: doFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("oversized request reached Hasura")
			return nil, io.ErrUnexpectedEOF
		}),
	}

	query := strings.Repeat("q", graphqlRequestLimit)
	if _, err := client.execute(t.Context(), nil, query, nil); !errors.Is(err, errGraphQLLimit) {
		t.Errorf("request limit: %v", err)
	}

	const data = `{"data":{}}`

	body := data + strings.Repeat(" ", graphqlResponseLimit-len(data))
	if _, err := readGraphQLResponse(strings.NewReader(body)); err != nil {
		t.Errorf("at limit: %v", err)
	}

	_, err := readGraphQLResponse(strings.NewReader(body + " "))
	if !errors.Is(err, errGraphQLLimit) {
		t.Errorf("above limit: %v", err)
	}
}

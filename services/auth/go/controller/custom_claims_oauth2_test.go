package controller_test

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/auth/go/controller"
	"github.com/nhost/nhost/services/auth/go/oauth2"
)

func TestNewOAuth2CustomClaims(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		url       string
		wantNil   bool
		wantScope bool
		wantError string
	}{
		{name: "unset", raw: "", wantNil: true},
		{name: "empty array", raw: "[]", wantNil: true},
		{name: "null", raw: "null", wantNil: true},
		{name: "whitespace", raw: " \n [] ", wantNil: true},
		{name: "user scalar", raw: `[{"key":"name","value":"displayName"}]`, url: "http://graphql"},
		{
			name:      "grant scalar",
			raw:       `[{"key":"grant-id","grantValue":"id"}]`,
			url:       "http://graphql",
			wantScope: true,
		},
		{
			name:      "intersection",
			raw:       `[{"key":"items","value":"items[].id","grantValue":"items[*].id"}]`,
			url:       "http://graphql",
			wantScope: true,
		},
		{name: "invalid JSON", raw: "[", wantError: "parsing OAuth2"},
		{name: "object", raw: "{}", wantError: "parsing OAuth2"},
		{
			name:      "unknown grant_value field",
			raw:       `[{"key":"items","value":"items[*].id","grant_value":"items[*].id"}]`,
			url:       "http://graphql",
			wantError: `unknown field "grant_value"`,
		},
		{
			name:      "unknown grantValues field",
			raw:       `[{"key":"items","value":"items[*].id","grantValues":"items[*].id"}]`,
			url:       "http://graphql",
			wantError: `unknown field "grantValues"`,
		},
		{
			name:      "unknown default field",
			raw:       `[{"key":"item","grantValue":"id","defaut":"fallback"}]`,
			url:       "http://graphql",
			wantError: `unknown field "defaut"`,
		},
		{
			name:      "trailing JSON",
			raw:       `[{"key":"item","grantValue":"id"}] {}`,
			url:       "http://graphql",
			wantError: "unexpected trailing data",
		},
		{
			name:      "trailing invalid data",
			raw:       `[{"key":"item","grantValue":"id"}] invalid`,
			url:       "http://graphql",
			wantError: "unexpected trailing data",
		},
		{
			name:      "trailing data after empty array",
			raw:       `[] {}`,
			wantError: "unexpected trailing data",
		},
		{name: "trailing data after null", raw: `null {}`, wantError: "unexpected trailing data"},
		{
			name:      "no URL",
			raw:       `[{"key":"name","value":"displayName"}]`,
			wantError: "require a GraphQL URL",
		},
		{
			name:      "no path",
			raw:       `[{"key":"name"}]`,
			url:       "http://graphql",
			wantError: "requires value or grantValue",
		},
		{name: "null entry", raw: `[null]`, url: "http://graphql", wantError: "empty or duplicate"},
		{
			name:      "empty key",
			raw:       `[{"key":"","value":"id"}]`,
			url:       "http://graphql",
			wantError: "empty or duplicate",
		},
		{
			name:      "blank key",
			raw:       `[{"key":"  ","value":"id"}]`,
			url:       "http://graphql",
			wantError: "empty or duplicate",
		},
		{
			name:      "prefix only",
			raw:       `[{"key":"X-Hasura-","value":"id"}]`,
			url:       "http://graphql",
			wantError: "empty or duplicate",
		},
		{
			name:      "duplicate",
			raw:       `[{"key":"items","value":"id"},{"key":"items","grantValue":"id"}]`,
			url:       "http://graphql",
			wantError: "empty or duplicate",
		},
		{
			name:      "normalized duplicate",
			raw:       `[{"key":"Items","value":"id"},{"key":"X-Hasura-ITEMS","grantValue":"id"}]`,
			url:       "http://graphql",
			wantError: "empty or duplicate",
		},
		{
			name:      "allowed roles",
			raw:       `[{"key":"allowed-roles","value":"id"}]`,
			url:       "http://graphql",
			wantError: "reserved",
		},
		{
			name:      "default role",
			raw:       `[{"key":"x-hasura-default-role","value":"id"}]`,
			url:       "http://graphql",
			wantError: "reserved",
		},
		{
			name:      "user ID",
			raw:       `[{"key":"X-HASURA-USER-ID","value":"id"}]`,
			url:       "http://graphql",
			wantError: "reserved",
		},
		{
			name:      "anonymous",
			raw:       `[{"key":"user-is-anonymous","value":"id"}]`,
			url:       "http://graphql",
			wantError: "reserved",
		},
		{
			name:      "scalar user intersection",
			raw:       `[{"key":"items","value":"id","grantValue":"items[*].id"}]`,
			url:       "http://graphql",
			wantError: "two list paths",
		},
		{
			name:      "scalar grant intersection",
			raw:       `[{"key":"items","value":"items[*].id","grantValue":"id"}]`,
			url:       "http://graphql",
			wantError: "two list paths",
		},
		{
			name:      "intersection default",
			raw:       `[{"key":"items","value":"items[*].id","grantValue":"items[*].id","default":[]}]`,
			url:       "http://graphql",
			wantError: "forbids default",
		},
		{
			name:      "intersection null default",
			raw:       `[{"key":"items","value":"items[*].id","grantValue":"items[*].id","default":null}]`,
			url:       "http://graphql",
			wantError: "forbids default",
		},
		{
			name:      "invalid user path",
			raw:       `[{"key":"items","value":"items["}]`,
			url:       "http://graphql",
			wantError: "parse jsonpath",
		},
		{
			name:      "invalid grant path",
			raw:       `[{"key":"items","grantValue":"items["}]`,
			url:       "http://graphql",
			wantError: "parse jsonpath",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := controller.NewOAuth2CustomClaims(tt.raw, nil, tt.url)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("error = %v; want containing %q", err, tt.wantError)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if (got == nil) != tt.wantNil {
				t.Fatalf("claimer nil = %v; want %v", got == nil, tt.wantNil)
			}

			if got != nil && got.GrantScoped() != tt.wantScope {
				t.Errorf("grant scoped = %v; want %v", got.GrantScoped(), tt.wantScope)
			}
		})
	}
}

func TestOAuth2CustomClaimsExtractClaims(t *testing.T) {
	t.Parallel()

	user := map[string]any{
		"id":    "user-id",
		"name":  "name",
		"null":  nil,
		"items": []any{"b", "a", "b", "c"},
		"mixed": []any{float64(1), "1", true, nil, float64(1)},
		"rows": []any{
			map[string]any{"id": "b", "active": true},
			map[string]any{"id": "a", "active": false},
		},
		"empty":  []any{},
		"nil":    []any(nil),
		"object": []any{map[string]any{"id": "a"}},
	}
	grant := map[string]any{
		"id": "grant-id", "null": nil,
		"items":    []any{"a", "b", "d", "a"},
		"mixed":    []any{true, "1", nil},
		"rows":     []any{map[string]any{"id": "b"}},
		"nullRows": nil,
		"empty":    []any{}, "nil": []any(nil),
	}

	tests := []struct {
		name      string
		raw       string
		want      map[string]any
		wantError string
	}{
		{
			name: "user scalar",
			raw:  `[{"key":"X-Hasura-Name","value":"name","default":"fallback"}]`,
			want: map[string]any{"x-hasura-name": "name"},
		},
		{
			name: "user missing list default",
			raw:  `[{"key":"items","value":"missing[*].id","default":[]}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "grant null list default",
			raw:  `[{"key":"items","grantValue":"null","default":[]}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "nested prefix remains distinct",
			raw:  `[{"key":"items","value":"id"},{"key":"x-hasura-x-hasura-items","grantValue":"id"}]`,
			want: map[string]any{"items": "user-id", "x-hasura-x-hasura-items": "grant-id"},
		},

		{
			name: "user null",
			raw:  `[{"key":"name","value":"null"}]`,
			want: map[string]any{"name": nil},
		},
		{
			name: "user default",
			raw:  `[{"key":"name","value":"null","default":"fallback"}]`,
			want: map[string]any{"name": "fallback"},
		},
		{
			name: "user list",
			raw:  `[{"key":"items","value":"items[*]"}]`,
			want: map[string]any{"items": []any{"b", "a", "b", "c"}},
		},
		{
			name: "user metadata default",
			raw:  `[{"key":"name","value":"metadata.name","default":"fallback"}]`,
			want: map[string]any{"name": "fallback"},
		},
		{
			name: "grant scalar",
			raw:  `[{"key":"grant-id","grantValue":"id","default":"fallback"}]`,
			want: map[string]any{"grant-id": "grant-id"},
		},
		{
			name: "grant null",
			raw:  `[{"key":"item","grantValue":"null"}]`,
			want: map[string]any{"item": nil},
		},
		{
			name: "grant default",
			raw:  `[{"key":"item","grantValue":"null","default":"none"}]`,
			want: map[string]any{"item": "none"},
		},
		{
			name: "grant null indexed scalar without default",
			raw:  `[{"key":"item","grantValue":"nullRows[0].id"}]`,
			want: map[string]any{"item": nil},
		},
		{
			name: "grant null indexed scalar with default",
			raw:  `[{"key":"item","grantValue":"nullRows[0].id","default":"none"}]`,
			want: map[string]any{"item": "none"},
		},
		{
			name: "grant missing default",
			raw:  `[{"key":"items","grantValue":"missing[*].id","default":[]}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "grant list",
			raw:  `[{"key":"items","grantValue":"rows[*].id"}]`,
			want: map[string]any{"items": []any{"b"}},
		},
		{
			name: "grant legacy list",
			raw:  `[{"key":"items","grantValue":"rows.id[]"}]`,
			want: map[string]any{"items": []any{"b"}},
		},
		{
			name: "grant empty not default",
			raw:  `[{"key":"items","grantValue":"empty[*]","default":["fallback"]}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "grant nil list",
			raw:  `[{"key":"items","grantValue":"nil[*]"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "intersection order and uniqueness",
			raw:  `[{"key":"items","value":"items[*]","grantValue":"items[*]"}]`,
			want: map[string]any{"items": []any{"b", "a"}},
		},
		{
			name: "intersection JSON scalars",
			raw:  `[{"key":"items","value":"mixed[*]","grantValue":"mixed[*]"}]`,
			want: map[string]any{"items": []any{"1", true, nil}},
		},
		{
			name: "intersection filters",
			raw:  `[{"key":"items","value":"rows[?(@.active == true)].id","grantValue":"rows[*].id"}]`,
			want: map[string]any{"items": []any{"b"}},
		},
		{
			name: "intersection legacy lists",
			raw:  `[{"key":"items","value":"rows.id[]","grantValue":"rows.id[]"}]`,
			want: map[string]any{"items": []any{"b"}},
		},
		{
			name: "intersection empty user",
			raw:  `[{"key":"items","value":"empty[*]","grantValue":"items[*]"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "intersection empty grant",
			raw:  `[{"key":"items","value":"items[*]","grantValue":"empty[*]"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "intersection missing user",
			raw:  `[{"key":"items","value":"missing[*].id","grantValue":"rows[*].id"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "intersection missing grant",
			raw:  `[{"key":"items","value":"rows[*].id","grantValue":"missing[*].id"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name: "intersection nil",
			raw:  `[{"key":"items","value":"nil[]","grantValue":"nil[]"}]`,
			want: map[string]any{"items": []any{}},
		},
		{
			name:      "intersection objects rejected",
			raw:       `[{"key":"items","value":"object[*]","grantValue":"items[*]"}]`,
			wantError: "non-scalar",
		},
		{
			name: "all modes",
			raw:  `[{"key":"name","value":"name"},{"key":"grant-id","grantValue":"id"},{"key":"items","value":"items[*]","grantValue":"items[*]"}]`,
			want: map[string]any{"name": "name", "grant-id": "grant-id", "items": []any{"b", "a"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := controller.NewOAuth2CustomClaims(tt.raw, nil, "http://graphql")
			if err != nil {
				t.Fatal(err)
			}

			got, err := c.ExtractClaims(user, grant)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("error = %v; want %q", err, tt.wantError)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("claims (-want +got):\n%s", diff)
			}
		})
	}
}

func TestOAuth2CustomClaimsGetClaims(t *testing.T) {
	t.Parallel()

	const (
		config = `[{"key":"grant-id","grantValue":"id"}]`
		query  = "query GetOAuth2Claims($userId: uuid!, $grantId: uuid!) { user(id:$userId) {id } grant: authOauth2Grant(id:$grantId) {id } }"
	)

	tests := []struct {
		name         string
		body         string
		status       int
		gzip         bool
		wantError    string
		grantMissing bool
	}{
		{name: "success", body: `{"data":{"user":{"id":"u"},"grant":{"id":"g"}}}`, status: 200},
		{
			name:   "gzip",
			body:   `{"data":{"user":{"id":"u"},"grant":{"id":"g"}}}`,
			status: 200,
			gzip:   true,
		},
		{
			name:      "GraphQL error",
			body:      `{"errors":[{"message":"unknown field"}]}`,
			status:    200,
			wantError: `GraphQL errors: ["unknown field"]`,
		},
		{
			name:      "partial data",
			body:      `{"data":{"user":{"id":"u"},"grant":{"id":"g"}},"errors":[{"message":"failed"}]}`,
			status:    200,
			wantError: `GraphQL errors: ["failed"]`,
		},
		{
			name:      "malformed errors",
			body:      `{"data":{"user":{},"grant":{}},"errors":{}}`,
			status:    200,
			wantError: "GraphQL errors",
		},
		{
			name:      "HTTP error",
			body:      `unavailable`,
			status:    503,
			wantError: "unexpected status code (503)",
		},
		{
			name:      "trailing data",
			body:      `{"data":{"user":{"id":"u"},"grant":{"id":"g"}}}{}`,
			status:    200,
			wantError: "unexpected trailing data",
		},
		{name: "invalid JSON", body: `{`, status: 200, wantError: "decode response"},
		{name: "wrong envelope type", body: `[]`, status: 200, wantError: "decode response"},
		{name: "no data", body: `{}`, status: 200, wantError: "no data object"},
		{name: "null data", body: `{"data":null}`, status: 200, wantError: "no data object"},
		{
			name:      "null user",
			body:      `{"data":{"user":null,"grant":{"id":"g"}}}`,
			status:    200,
			wantError: "no user object",
		},
		{
			name:      "missing user",
			body:      `{"data":{"grant":{"id":"g"}}}`,
			status:    200,
			wantError: "no user object",
		},
		{
			name:         "null grant",
			body:         `{"data":{"user":{"id":"u"},"grant":null}}`,
			status:       200,
			wantError:    "grant not found",
			grantMissing: true,
		},
		{
			name:      "missing grant",
			body:      `{"data":{"user":{"id":"u"}}}`,
			status:    200,
			wantError: "no grant object",
		},
		{
			name:      "invalid grant",
			body:      `{"data":{"user":{"id":"u"},"grant":[]}}`,
			status:    200,
			wantError: "no grant object",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(
				oauth2ClaimsResponse(t, query, tt.body, tt.status, tt.gzip),
			)
			defer server.Close()

			c, err := controller.NewOAuth2CustomClaims(
				config,
				server.Client(),
				server.URL,
				controller.CustomClaimerAddAdminSecret("test-admin-secret"),
			)
			if err != nil {
				t.Fatal(err)
			}

			got, err := c.GetClaims(t.Context(), "u", "g")
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("error = %v; want %q", err, tt.wantError)
				}

				if errors.Is(err, oauth2.ErrGrantNotFound) != tt.grantMissing {
					t.Fatalf("grant missing = %v; want %v", err, tt.grantMissing)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if diff := cmp.Diff(map[string]any{"grant-id": "g"}, got); diff != "" {
				t.Fatalf("claims (-want +got): %s", diff)
			}
		})
	}
}

func TestOAuth2CustomClaimsTransportError(t *testing.T) {
	t.Parallel()

	c, err := controller.NewOAuth2CustomClaims(
		`[{"key":"id","grantValue":"id"}]`,
		http.DefaultClient,
		"://bad-url",
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.GetClaims(t.Context(), "u", "g"); err == nil {
		t.Fatal("expected request error")
	}
}

func oauth2ClaimsResponse(
	t *testing.T,
	query, body string,
	status int,
	compressed bool,
) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Query     string            `json:"query"`
			Variables map[string]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}

		if diff := cmp.Diff(query, payload.Query); diff != "" {
			t.Errorf("query (-want +got): %s", diff)
		}

		if diff := cmp.Diff(
			map[string]string{"userId": "u", "grantId": "g"},
			payload.Variables,
		); diff != "" {
			t.Errorf("variables (-want +got): %s", diff)
		}

		if r.Header.Get("X-Hasura-Admin-Secret") != "test-admin-secret" {
			t.Error("missing admin header")
		}

		if r.Method != http.MethodPost ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid request")
		}

		if compressed {
			w.Header().Set("Content-Encoding", "gzip")
		}

		w.WriteHeader(status)

		if compressed {
			writer := gzip.NewWriter(w)
			if _, err := writer.Write([]byte(body)); err != nil {
				t.Error(err)
			}

			if err := writer.Close(); err != nil {
				t.Error(err)
			}

			return
		}

		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}
}

package config_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nhost/be/services/mimir/graph"
	"github.com/nhost/be/services/mimir/model"
	"github.com/nhost/nhost/cli/clienv"
	"github.com/nhost/nhost/cli/cmd/config"
	"github.com/nhost/nhost/cli/cmd/configserver"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
)

const (
	targetID   = "3f5df27a-314d-4524-a2cd-7764ced31f39"
	controlID  = "27ca0efb-da26-4bff-b629-77755e335a54"
	remoteBase = `[hasura]
adminSecret = '{{ secrets.ADMIN_SECRET }}'
webhookSecret = 'webhookSecret'
[[hasura.jwtSecrets]]
type = 'HS256'
key = 'example'
[observability.grafana]
adminPassword = 'example'
[postgres.resources.storage]
capacity = 1
`
)

func configEndpoint(
	t *testing.T,
	resolver *graph.Resolver,
	secrets model.Secrets,
	sent *atomic.Value,
) string {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /signin/pat", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := io.WriteString(w, `{"session":{"refreshToken":"fixture"}}`)
		assert.NoError(t, err)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := io.WriteString(
			w,
			`{"accessToken":"synthetic","refreshToken":"fixture","accessTokenExpiresIn":3600}`,
		)
		assert.NoError(t, err)
	})
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer synthetic", r.Header.Get("Authorization"))

		var req struct {
			OperationName string
			Variables     struct{ AppID, RawJSON string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		id := req.Variables.AppID
		assert.Equal(t, targetID, id)

		data := map[string]any{}

		var err error
		switch req.OperationName {
		case "GetSecrets":
			data["appSecrets"] = secrets
		case "GetConfigRawJSON":
			data["configRawJSON"], err = resolver.Query().ConfigRawJSON(r.Context(), id, false)
		case "ReplaceConfigRawJSON":
			sent.Store(req.Variables.RawJSON)
			data["replaceConfigRawJSON"], err = resolver.Mutation().
				ReplaceConfigRawJSON(r.Context(), id, req.Variables.RawJSON)
		default:
			http.Error(w, "unexpected operation: "+req.OperationName, http.StatusBadRequest)
			return
		}

		resp := map[string]any{"data": data}
		if err != nil {
			resp = map[string]any{"errors": []map[string]string{{"message": err.Error()}}}
		}

		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(resp))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL
}

func TestApplyPullExperimental(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	secrets := model.Secrets{
		{Name: "ADMIN_SECRET", Value: "fixture-admin"},
		{Name: "ENGINE_VERSION", Value: "nightly"},
		{Name: "BAD_VERSION", Value: "-invalid"},
	}

	var base model.ConfigConfig
	mustSucceed(t, toml.Unmarshal([]byte(remoteBase), &base))
	store := graph.NewMapStoreFromData(graph.Data{
		{AppID: targetID, Config: base.Clone(), Secrets: secrets},
		{AppID: controlID, Config: base.Clone(), Secrets: secrets},
	})
	resolver, err := graph.NewResolver(store, nil, configserver.Querier{}, nil)
	mustSucceed(t, err)

	var sent atomic.Value

	url := configEndpoint(t, resolver, secrets, &sent)
	paths := projectPaths(t)
	ce := clienv.New(
		io.Discard,
		io.Discard,
		paths,
		url,
		url+"/graphql",
		"",
		"synthetic-pat",
		"main",
		"",
		"local",
	)
	mustSucceed(t, os.MkdirAll(paths.DotNhostFolder(), 0o700))
	mustSucceed(
		t,
		clienv.MarshalFile(
			map[string]string{"id": targetID, "subdomain": "dev"},
			paths.ProjectFile(),
			json.Marshal,
		),
	)
	ctx := t.Context()
	project, err := ce.GetAppInfo(ctx, "")
	mustSucceed(t, err)

	raw := func(id string) string {
		t.Helper()

		value, err := resolver.Query().ConfigRawJSON(ctx, id, false)
		mustSucceed(t, err)

		return value
	}
	original, control := raw(targetID), raw(controlID)

	tests := []struct{ name, block, version string }{
		{name: "no engine"},
		{name: "engine", block: engineBlock, version: "1.2.3"},
		{
			name:    "templated engine",
			block:   "\n[experimental.engine]\nversion = '{{ secrets.ENGINE_VERSION }}'\n",
			version: "nightly",
		},
		{name: "switch to constellation", block: constellationBlock},
		{name: "restore engine", block: engineBlock, version: "1.2.3"},
		{name: "restore original"},
	}
	// Each step replaces the previous configuration in the same project.
	for _, tt := range tests {
		t.Log(tt.name)
		text := remoteBase + tt.block
		mustSucceed(t, os.WriteFile(paths.NhostToml(), []byte(text), 0o600))

		unresolved, resolved, err := config.ValidateRemote(
			ctx,
			ce,
			project.Subdomain,
			project.ID,
		)
		mustSucceed(t, err)
		assert.Equal(t, "fixture-admin", resolved.Hasura.AdminSecret)
		assert.Equal(t, "{{ secrets.ADMIN_SECRET }}", unresolved.Hasura.AdminSecret)

		if tt.version != "" {
			assert.Equal(
				t,
				new(tt.version),
				resolved.GetExperimental().GetEngine().GetVersion(),
			)
		}

		expected, err := json.Marshal(unresolved)
		mustSucceed(t, err)
		sent.Store("")
		mustSucceed(t, config.Apply(ctx, ce, project.ID, unresolved, true))
		assert.Equal(t, string(expected), sent.Load())

		stored := raw(targetID)

		var input map[string]any
		mustSucceed(t, toml.Unmarshal([]byte(text), &input))
		originalJSON, err := json.Marshal(input)
		mustSucceed(t, err)
		assert.JSONEq(t, string(originalJSON), stored)

		if tt.block == "" {
			assert.JSONEq(t, original, stored)
		}

		mustSucceed(t, os.Remove(paths.NhostToml()))

		_, err = config.Pull(ctx, ce, project, false)
		mustSucceed(t, err)

		contents, err := os.ReadFile(paths.NhostToml())
		mustSucceed(t, err)
		assertSameTOML(t, text, contents)

		pulled, _, err := config.ValidateRemote(ctx, ce, project.Subdomain, project.ID)
		mustSucceed(t, err)
		mustSucceed(t, config.Apply(ctx, ce, project.ID, pulled, true))
		assert.JSONEq(t, stored, raw(targetID))
		assert.JSONEq(t, control, raw(controlID))
	}

	invalid := base.Clone()
	invalid.Experimental = &model.ConfigExperimental{
		Engine: &model.ConfigEngine{Version: new("{{ secrets.BAD_VERSION }}")},
	}
	mustSucceed(t, clienv.MarshalFile(invalid, paths.NhostToml(), toml.Marshal))

	_, _, err = config.ValidateRemote(ctx, ce, project.Subdomain, project.ID)
	if err == nil || !strings.Contains(err.Error(), "failed to validate config") {
		t.Fatalf("expected validation to reject resolved version, got %v", err)
	}

	err = config.Apply(ctx, ce, project.ID, invalid, true)
	if err == nil || !strings.Contains(err.Error(), "failed to resolve config") {
		t.Fatalf("expected resolver to reject invalid version, got %v", err)
	}

	assert.JSONEq(t, original, raw(targetID))
	assert.JSONEq(t, control, raw(controlID))
}

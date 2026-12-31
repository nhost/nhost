package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/internal/lib/serve"
	authcmd "github.com/nhost/nhost/services/auth/go/cmd"
	constellationcmd "github.com/nhost/nhost/services/constellation/cmd"
	"github.com/nhost/nhost/services/constellation/controller"
	"github.com/nhost/nhost/services/constellation/metadata"
	metadatamock "github.com/nhost/nhost/services/constellation/metadata/mock"
	storagecmd "github.com/nhost/nhost/services/storage/cmd"
	"github.com/urfave/cli/v3"
	"go.uber.org/mock/gomock"
)

func TestEngineHidesServiceSettings(t *testing.T) {
	setEngineConfigEnv(t)

	// The engine uses these names instead of the standalone flag sources.
	names := []string{
		"AUTH_DATABASE_URL", "AUTH_MIGRATIONS_DATABASE_URL", "AUTH_JWT_SECRET",
		"STORAGE_MIGRATIONS_DATABASE_URL",
	}
	start := func(context.Context, *http.Server, serve.Options, ...serve.Definition) error {
		var visible []string
		for _, name := range names {
			if _, ok := os.LookupEnv(name); ok {
				visible = append(visible, name)
			}
		}

		slices.Sort(visible)

		ignored := []string{
			"AUTH_DEBUG",
			"AUTH_LOG_FORMAT_TEXT",
			"AUTH_PORT",
			"CONSTELLATION_ADMIN_SECRET",
			"CONSTELLATION_BIND_ADDRESS",
			"CONSTELLATION_DEBUG",
			"CONSTELLATION_HTTP_IDLE_TIMEOUT",
			"CONSTELLATION_HTTP_READ_TIMEOUT",
			"CONSTELLATION_HTTP_WRITE_TIMEOUT",
			"CONSTELLATION_LOG_FORMAT_TEXT",
			"CONSTELLATION_PROFILE_ADDRESS",
			"HASURA_GRAPHQL_ADMIN_SECRET",
			"HASURA_GRAPHQL_GRAPHQL_URL",
			"HASURA_GRAPHQL_JWT_SECRET",
			"POSTGRES_CONNECTION",
			"POSTGRES_MIGRATIONS_CONNECTION",
			"STORAGE_BIND",
			"STORAGE_BIND_PPROF",
			"STORAGE_DEBUG",
			"STORAGE_HASURA_ENDPOINT",
			"STORAGE_HASURA_GRAPHQL_ADMIN_SECRET",
			"STORAGE_LOG_FORMAT_TEXT",
			"STORAGE_POSTGRES_MIGRATIONS_SOURCE",
		}
		if diff := cmp.Diff(ignored, visible); diff != "" {
			t.Errorf("settings visible to metadata at startup (-want +got):\n%s", diff)
		}

		return errStopBeforeBind
	}

	cmd := commandServe(start, newLogger)
	for _, service := range []struct {
		cmd    *cli.Command
		prefix string
	}{
		{cmd, ""},
		{sharedCommand(), ""},
		{authcmd.CommandServe(), ""},
		{storagecmd.CommandServe(), "STORAGE_"},
		{constellationcmd.CommandServe(), ""},
	} {
		for _, flag := range service.cmd.Flags {
			sourced, ok := flag.(cli.DocGenerationFlag)
			if !ok || len(sourced.GetEnvVars()) == 0 {
				t.Fatalf("--%s has no environment sources", flag.Names()[0])
			}

			name := service.prefix + sourced.GetEnvVars()[0]

			value := sourced.GetValue()
			if value == "" {
				value = "fixture"
			}

			t.Setenv(name, value)
			names = append(names, name)
		}
	}

	// GetValue returns empty or quoted defaults for strings, not valid URLs.
	t.Setenv("ENGINE_HASURA_URL", "http://hasura:8080")
	t.Setenv("CONSTELLATION_HASURA_UPSTREAM_URL", "http://upstream:8080")

	err := engineCommand(cmd).Run(t.Context(), []string{"nhost-engine", "serve"})
	if !errors.Is(err, errStopBeforeBind) {
		t.Fatalf("starting engine: %v", err)
	}
}

func TestEngineRemovesSettings(t *testing.T) {
	setEngineConfigEnv(t)
	t.Setenv("ENGINE_BIND", ":9000")
	t.Setenv("ENGINE_DEBUG", "false")
	t.Setenv("ENGINE_METRICS_ENABLED", "true")
	t.Setenv("ENGINE_SHUTDOWN_TIMEOUT", "45s")
	t.Setenv("ENGINE_SHUTDOWN_CLEANUP_RESERVE", "2s")
	t.Setenv("ENGINE_HTTP_READ_TIMEOUT", "5s")
	t.Setenv("ENGINE_HTTP_WRITE_TIMEOUT", "10s")
	t.Setenv("ENGINE_HTTP_IDLE_TIMEOUT", "")
	t.Setenv("AUTH_TOTP_ISSUER", "primary")
	t.Setenv("AUTH_MFA_TOTP_ISSUER", "unused")
	t.Setenv("CONSTELLATION_HASURA_UPSTREAM_URL", "")
	t.Setenv("HASURA_GRAPHQL_ADMIN_SECRET", "standalone")
	t.Setenv("AUTH_PROVIDER_OIDC", "ignored")

	engineDefinitions(t, "--bind", ":8000", "--debug", "--metrics=false")

	for _, name := range []string{
		"ENGINE_BIND", "ENGINE_DEBUG", "ENGINE_METRICS_ENABLED",
		"ENGINE_SHUTDOWN_TIMEOUT", "ENGINE_SHUTDOWN_CLEANUP_RESERVE",
		"ENGINE_ADMIN_SECRET", "ENGINE_HASURA_URL",
		"ENGINE_HTTP_READ_TIMEOUT", "ENGINE_HTTP_WRITE_TIMEOUT", "ENGINE_HTTP_IDLE_TIMEOUT",
		"AUTH_TOTP_ISSUER", "AUTH_ENCRYPTION_KEY", "AUTH_JWT_SECRET",
		"AUTH_DATABASE_URL", "AUTH_MIGRATIONS_DATABASE_URL", "STORAGE_MIGRATIONS_DATABASE_URL",
		"CONSTELLATION_JWT_SECRET", "CONSTELLATION_HASURA_UPSTREAM_URL",
	} {
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is still visible to metadata", name)
		}
	}

	for name, want := range map[string]string{
		"AUTH_MFA_TOTP_ISSUER":        "unused",
		"HASURA_GRAPHQL_ADMIN_SECRET": "standalone",
		"AUTH_PROVIDER_OIDC":          "ignored",
	} {
		if os.Getenv(name) != want {
			t.Errorf("engine changed unused variable %s", name)
		}
	}
}

func TestEngineMetadataEnvironment(t *testing.T) {
	var requests atomic.Int32

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Webhook") != "project" || r.Header.Get("X-Storage") != "" {
			t.Error("unexpected remote schema headers")
		}

		requests.Add(1)

		if _, err := w.Write([]byte(`{"data":{"__schema":{
			"queryType":{"name":"Query"},
			"types":[{"kind":"OBJECT","name":"Query","fields":[
				{"name":"ping","type":{"kind":"SCALAR","name":"String"}}
			]}]
		}}}`)); err != nil {
			t.Error(err)
		}
	}))
	defer remote.Close()

	setEngineConfigEnv(t)
	t.Setenv("AUTH_DATABASE_URL", ":memory:")
	t.Setenv("STORAGE_S3_SECRET_KEY", "private")
	t.Setenv("HASURA_GRAPHQL_DATABASE_URL", ":memory:")
	t.Setenv("NHOST_WEBHOOK_SECRET", "project")
	t.Setenv("PROJECT_REMOTE_URL", remote.URL)
	engineDefinitions(t)

	source := metadatamock.NewMockSource(gomock.NewController(t))
	source.EXPECT().InitialLoad(gomock.Any()).Return(metadataSnapshot(t, "initial"), nil)

	updates := make(chan metadata.Update, 1)
	updates <- metadata.Update{Metadata: metadataSnapshot(t, "reload"), Err: nil}

	close(updates)
	source.EXPECT().Watch(gomock.Any()).Return(updates)

	logger := slog.New(slog.DiscardHandler)

	ctrl, err := controller.New(t.Context(), time.Second, "", false, nil, source, logger, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ctrl.Close(t.Context())

	checkMetadataEnvironment(t, "initial", ctrl.Inconsistencies(), requests.Swap(0))
	ctrl.WatchMetadata(t.Context(), logger)
	checkMetadataEnvironment(t, "reload", ctrl.Inconsistencies(), requests.Swap(0))
}

func metadataSnapshot(t *testing.T, revision string) *metadata.Metadata {
	t.Helper()

	// Distinct names prove the controller published the new state on reload.
	snapshot, err := metadata.FromHasuraJSON(fmt.Appendf(nil, `{
		"version":3,
		"sources":[
			{"name":"project","kind":"sqlite","tables":[],"configuration":{"connection_info":{
				"database_url":{"from_env":"HASURA_GRAPHQL_DATABASE_URL"}}}},
			{"name":"auth_%[1]s","kind":"sqlite","tables":[],"configuration":{"connection_info":{
				"database_url":{"from_env":"AUTH_DATABASE_URL"}}}}
		],
		"remote_schemas":[
			{"name":"webhook","definition":{"url_from_env":"PROJECT_REMOTE_URL","headers":[
				{"name":"X-Webhook","value_from_env":"NHOST_WEBHOOK_SECRET"}]}},
			{"name":"storage_%[1]s","definition":{"url_from_env":"PROJECT_REMOTE_URL","headers":[
				{"name":"X-Storage","value_from_env":"STORAGE_S3_SECRET_KEY"}]}}
		]
	}`, revision))
	if err != nil {
		t.Fatal(err)
	}

	return snapshot
}

func checkMetadataEnvironment(
	t *testing.T,
	revision string,
	issues []metadata.Inconsistency,
	requests int32,
) {
	t.Helper()

	if requests != 1 {
		t.Errorf("%s: got %d remote schema requests, want one", revision, requests)
	}

	want := map[string]string{
		"auth_" + revision:    "AUTH_DATABASE_URL",
		"storage_" + revision: "STORAGE_S3_SECRET_KEY",
	}
	for _, issue := range issues {
		name, ok := want[issue.Name]
		if !ok || !strings.Contains(issue.Reason, metadata.ErrUnresolvedEnvVars.Error()+": "+name) {
			t.Errorf("%s: unexpected inconsistency for %s %s", revision, issue.Kind, issue.Name)
		}

		delete(want, issue.Name)
	}

	for _, name := range want {
		t.Errorf("%s: missing unresolved variable error for %s", revision, name)
	}
}

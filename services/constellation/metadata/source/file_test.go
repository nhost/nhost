package source_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nhost/nhost/services/constellation/metadata"
	"github.com/nhost/nhost/services/constellation/metadata/source"
)

func TestFileMetadataSource_InitialLoad_ReadsToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "meta.toml")

	const body = `
[[databases]]
name = "default"
kind = "postgres"

[databases.configuration.connection_info]
database_url = "postgres://localhost/db"
`

	if err := os.WriteFile(tomlPath, []byte(body), 0o600); err != nil {
		t.Fatalf("writing temp file: %v", err)
	}

	src := source.NewFileMetadataSource(tomlPath)
	defer src.Close()

	meta, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatalf("InitialLoad: %v", err)
	}

	if len(meta.Databases) != 1 || meta.Databases[0].Name != "default" {
		t.Errorf("unexpected metadata: %+v", meta)
	}
}

func TestFileMetadataSource_HasuraSnapshotJSON_PreservesPreConversionRemoteField(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "databases"), 0o700); err != nil {
		t.Fatalf("creating metadata directory: %v", err)
	}

	const body = `
- name: default
  kind: postgres
  configuration:
    connection_info:
      database_url: postgres://localhost/db
  tables:
    - table:
        name: users
        schema: public
      configuration:
        column_config:
          id:
            custom_name: userId
      remote_relationships:
        - name: profile
          definition:
            to_remote_schema:
              remote_schema: profiles
              lhs_fields:
                - id
              remote_field:
                profile:
                  arguments:
                    id: "$id"
`

	if err := os.WriteFile(
		filepath.Join(dir, "databases", "databases.yaml"),
		[]byte(body),
		0o600,
	); err != nil {
		t.Fatalf("writing databases metadata: %v", err)
	}

	src := source.NewFileMetadataSource(filepath.Join(dir, "metadata.yaml"))
	defer src.Close()

	meta, err := src.InitialLoad(t.Context())
	if err != nil {
		t.Fatalf("InitialLoad: %v", err)
	}

	gotEntry := meta.Databases[0].Tables[0].ObjectRelationships[0].Using.
		ManualConfiguration.RemoteFieldPath[0]
	if got := gotEntry.Arguments["id"]; got != "$userId" {
		t.Fatalf("native remote_field argument = %q, want %q", got, "$userId")
	}

	raw, version := src.HasuraSnapshotJSON()
	if version != 0 {
		t.Fatalf("HasuraSnapshotJSON version = %d, want 0", version)
	}

	type remoteFieldCall struct {
		Arguments map[string]string          `json:"arguments"`
		Field     map[string]remoteFieldCall `json:"field"`
	}

	var snapshot struct {
		Sources []struct {
			Tables []struct {
				RemoteRelationships []struct {
					Definition struct {
						ToRemoteSchema struct {
							LHSFields   []string                   `json:"lhs_fields"`
							RemoteField map[string]remoteFieldCall `json:"remote_field"`
						} `json:"to_remote_schema"`
					} `json:"definition"`
				} `json:"remote_relationships"`
			} `json:"tables"`
		} `json:"sources"`
	}

	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("unmarshaling snapshot: %v", err)
	}

	toRemoteSchema := snapshot.Sources[0].Tables[0].RemoteRelationships[0].
		Definition.ToRemoteSchema
	if got := toRemoteSchema.LHSFields; len(got) != 1 || got[0] != "id" {
		t.Fatalf("snapshot lhs_fields = %v, want [id]", got)
	}

	if got := toRemoteSchema.RemoteField["profile"].Arguments["id"]; got != "$id" {
		t.Fatalf("snapshot remote_field argument = %q, want %q", got, "$id")
	}
}

func TestFileMetadataSource_InitialLoad_MissingFile(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/does/not/exist.toml")
	defer src.Close()

	if _, err := src.InitialLoad(t.Context()); err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

func TestFileMetadataSource_WatchStops(t *testing.T) {
	t.Parallel()

	for _, order := range []string{"cancel", "close", "cancel then close", "close then cancel"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()

			src := source.NewFileMetadataSource("/irrelevant")
			t.Cleanup(src.Close)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			updates := src.Watch(ctx)

			if order == "cancel" || order == "cancel then close" {
				cancel()
			} else {
				src.Close()
			}

			assertWatchClosed(t, updates)

			switch order {
			case "cancel then close":
				src.Close()
			case "close then cancel":
				cancel()
			}
		})
	}
}

func TestFileMetadataSource_WatchIndependentCancellation(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/irrelevant")
	t.Cleanup(src.Close)

	first, cancelFirst := context.WithCancel(t.Context())
	defer cancelFirst()

	second, cancelSecond := context.WithCancel(t.Context())
	defer cancelSecond()

	firstWatch := src.Watch(first)
	secondWatch := src.Watch(second)
	thirdWatch := src.Watch(t.Context())

	cancelFirst()
	assertWatchClosed(t, firstWatch)
	assertWatchClosed(t, src.Watch(first))
	assertWatchOpen(t, secondWatch)
	cancelSecond()
	assertWatchClosed(t, secondWatch)
	assertWatchOpen(t, thirdWatch)
	src.Close()
	assertWatchClosed(t, thirdWatch)
}

func TestFileMetadataSource_ConcurrentClose(t *testing.T) {
	t.Parallel()

	src := source.NewFileMetadataSource("/irrelevant")
	updates := src.Watch(t.Context())

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(src.Close)
	}

	wg.Wait()
	src.Close()
	assertWatchClosed(t, updates)
	assertWatchClosed(t, src.Watch(t.Context()))
}

func assertWatchClosed(t *testing.T, updates <-chan metadata.Update) {
	t.Helper()

	select {
	case _, ok := <-updates:
		if ok {
			t.Fatal("file watch sent an update")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("file watch did not close")
	}
}

func assertWatchOpen(t *testing.T, updates <-chan metadata.Update) {
	t.Helper()

	select {
	case _, ok := <-updates:
		t.Fatalf("file watch should remain open without updates; received value: %t", ok)
	case <-time.After(10 * time.Millisecond):
	}
}

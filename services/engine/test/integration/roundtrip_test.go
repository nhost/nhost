//go:build integration

package integration_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nhost/nhost/internal/lib/pgmigrate"
	"github.com/stretchr/testify/assert"
)

func TestRoundTrip(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"AUTH_IMAGE", "STORAGE_IMAGE", "CONSTELLATION_IMAGE"} {
		if os.Getenv(name) == "" {
			if os.Getenv("ENGINE_INTEGRATION_ROUNDTRIP_REQUIRED") == "1" {
				t.Fatalf("%s is required", name)
			}

			t.Skipf("set %s for the standalone round trip", name)
		}
	}

	s := newStack(t)
	s.env = append(s.env, "COMPOSE_PROFILES=standalone")
	s.compose(t, "up", "-d", "--wait", "hasura", "minio")
	s.startStandalone(t)
	s.checkTargets(t)
	s.permissions(t)
	original := s.writeRecord(t, 1)
	other := s.writeRecord(t, 2)
	s.seedSentinels(t, original.owner.User.ID)
	before := s.snapshot(t)

	t.Log("standalone -> engine")
	s.compose(t, "stop", "constellation", "storage", "auth")
	s.compose(t, "up", "-d", "--no-deps", "--wait", "engine")
	s.direct = endpoint{addr: s.compose(t, "port", "engine", "8000")}
	s.checkTargets(t)
	assert.Equal(t, before, s.snapshot(t))
	original.verify(t, s)
	other.verify(t, s)
	added := s.writeRecord(t, 3)
	after := s.snapshot(t)
	assert.Equal(t, before.fixed, after.fixed)
	assert.Equal(t, before.metadata, after.metadata)

	t.Log("engine -> standalone")
	s.compose(t, "stop", "engine")
	s.startStandalone(t)
	s.checkTargets(t)
	assert.Equal(t, after, s.snapshot(t))
	original.verify(t, s)
	other.verify(t, s)
	added.verify(t, s)
	assert.Equal(t, after, s.snapshot(t))
}

func (s *stack) startStandalone(t *testing.T) {
	t.Helper()

	s.direct = endpoint{standalone: make(map[string]string)}
	// Serialize metadata writers, then let Constellation load their complete schema.
	for _, service := range []struct{ name, route string }{
		{"auth", "auth"}, {"storage", "storage"}, {"constellation", "graphql"},
	} {
		s.compose(t, "up", "-d", service.name)
		s.direct.standalone[service.route] = s.compose(t, "port", service.name, "8000")

		client := http.Client{Timeout: 2 * time.Second}

		req := s.direct.request(t, http.MethodGet, "/"+service.route+"/v1/version", nil)
		if !assert.Eventually(t, func() bool {
			res, err := client.Do(req.Clone(t.Context()))
			if err != nil {
				return false
			}

			return res.Body.Close() == nil && res.StatusCode == http.StatusOK
		}, 60*time.Second, 250*time.Millisecond, "%s not ready", service.name) {
			t.FailNow()
		}
	}
}

type record struct {
	owner session
	id    string
	data  []byte
}

func (s *stack) writeRecord(t *testing.T, marker byte) record {
	t.Helper()
	owner := s.direct.account(t)
	s.direct.waitForPermissions(t, owner)
	data := append(fixture(t), marker)

	return record{owner, s.direct.upload(t, owner, data, "jpeg"), data}
}

func (r *record) verify(t *testing.T, s *stack) {
	t.Helper()
	res := s.direct.query(t, "/graphql/v1", r.owner)
	assert.Empty(t, res.Errors)
	assert.Equal(t, []file{{r.id, r.owner.User.ID}}, res.Data.Files)
	r.owner = s.rotate(t, r.owner)
	path := filesPath + "/" + r.id
	download := s.direct.get(t, path, r.owner.AccessToken, 200)
	assert.True(t, bytes.Equal(r.data, download.data), "owner download mismatch")
	s.direct.signed(t, path, r.owner, r.data)
}

func (s *stack) checkTargets(t *testing.T) {
	t.Helper()

	target := func(dir string) uint {
		t.Helper()

		version, err := pgmigrate.ValidateBundle(os.DirFS(dir), "postgres")
		if err != nil {
			t.Fatalf("validating migration bundle %s: %v", dir, err)
		}

		return version
	}
	auth := target("../../../auth/go/migrations")
	storage := target("../../../storage/migrations")
	want := fmt.Sprintf("%d|f\n%d|f", auth, storage)

	got := s.sql(t, `
  SELECT version, dirty FROM auth.schema_migrations;
  SELECT version, dirty FROM storage.schema_migrations;`)
	if got != want {
		t.Fatalf("migration targets: got %q, want %q", got, want)
	}
}

func (s *stack) seedSentinels(t *testing.T, userID string) {
	t.Helper()

	const seed = `
  INSERT INTO auth.oauth2_clients (client_id) VALUES ('roundtrip');
  INSERT INTO auth.oauth2_refresh_tokens (client_id, user_id, token_hash, expires_at, metadata)
  VALUES ('roundtrip', :'owner', 'sentinel', now() + interval '1 day',
          '{"session":{"userAgent":"roundtrip"}}');
  INSERT INTO auth.user_throttles (user_id, key, resets_at)
  VALUES (:'owner', 'roundtrip', now() + interval '1 day');
  INSERT INTO storage.files_to_delete (id) VALUES ('11111111-1111-4111-8111-111111111111');`
	s.sql(t, seed, "-v", "owner="+userID)
}

type snapshot struct {
	fixed, counts string
	metadata      [sha256.Size]byte
}

func (s *stack) snapshot(t *testing.T) snapshot {
	t.Helper()
	fixed := s.sql(t, `
  SELECT row_to_json(r) FROM auth.oauth2_refresh_tokens r WHERE client_id = 'roundtrip';
  SELECT row_to_json(r) FROM auth.user_throttles r WHERE key = 'roundtrip';
  SELECT row_to_json(r) FROM storage.files_to_delete r WHERE id = '11111111-1111-4111-8111-111111111111';
  SELECT json_agg(json_build_array(version, up_sha256, down_sha256) ORDER BY version, id)
  FROM auth.schema_migration_catalog;
  SELECT json_agg(json_build_array(version, up_sha256, down_sha256) ORDER BY version, id)
  FROM storage.schema_migration_catalog;`)
	assert.Len(t, strings.Split(fixed, "\n"), 5)
	counts := s.sql(t, `
  SELECT (SELECT count(*) FROM auth.users), (SELECT count(*) FROM auth.refresh_tokens),
         (SELECT count(*) FROM storage.files), (SELECT count(*) FROM storage.buckets);`)
	t.Logf("users|sessions|files|buckets: %s", counts)

	return snapshot{fixed, counts, s.exportMetadata(t).digest(t)}
}

type metadataExport struct {
	Metadata object `json:"metadata"`
	Revision int    `json:"resource_version"`
}

func (s *stack) exportMetadata(t *testing.T) metadataExport {
	t.Helper()
	req := s.direct.post(
		t,
		"/graphql/v1/metadata",
		object{"type": "export_metadata", "version": 2, "args": object{}},
	)
	req.Header.Set("X-Hasura-Admin-Secret", s.admin)
	export := decode[metadataExport](t, send(t, req, "", 200))
	assert.NotEmpty(t, export.Metadata["sources"])

	return export
}

func (export metadataExport) digest(t *testing.T) [sha256.Size]byte {
	t.Helper()
	// Keep connection details out of assertion diffs. Marshal sorts object keys.
	canonical, err := json.Marshal(export.Metadata)
	check(t, err)

	return sha256.Sum256(canonical)
}

//go:build integration

package integration_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
)

func (s *stack) replicas(t *testing.T, count int) []endpoint {
	t.Helper()
	s.compose(
		t,
		"up",
		"-d",
		"--wait",
		"--wait-timeout",
		"150",
		"--no-recreate",
		"--scale",
		"engine="+strconv.Itoa(count),
		"engine",
	)

	engines := make([]endpoint, count)
	for i := range engines {
		engines[i].addr = s.compose(t, "port", "--index", strconv.Itoa(i+1), "engine", "8000")
		engines[i].get(t, "/healthz", "", 200)
	}

	return engines
}

func TestConcurrentBootstrap(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	engines := s.replicas(t, 2)
	s.checkTargets(t)
	s.direct = engines[0]
	s.permissions(t)
	record := s.writeRecord(t, 1)
	s.direct = engines[1]
	s.direct.waitForPermissions(t, record.owner)
	record.verify(t, s)
}

func TestPopulatedReplicas(t *testing.T) {
	t.Parallel()
	s := newStack(t)
	s.direct = s.replicas(t, 1)[0]
	s.permissions(t)
	user := s.direct.account(t)
	s.direct.waitForPermissions(t, user)
	conn := s.direct.subscribe(t, user)
	before := s.exportMetadata(t)
	engines := s.replicas(t, 3)
	after := s.exportMetadata(t)
	assert.Positive(t, before.Revision)
	assert.Equal(t, before.Revision, after.Revision)
	assert.Equal(t, before.digest(t), after.digest(t))
	id := engines[1].upload(t, user, fixture(t), "jpeg")
	assertDelivery(t, conn, user, id)
	changed := s.replaceMetadata(t, after)
	t.Logf("metadata revisions: %d -> %d -> %d", before.Revision, after.Revision, changed.Revision)

	for _, engine := range engines {
		result := engine.query(t, "/graphql/v1", user)
		assert.Empty(t, result.Errors)
		assert.Equal(t, []file{{id, user.User.ID}}, result.Data.Files)
	}
}

func (s *stack) replaceMetadata(t *testing.T, before metadataExport) metadataExport {
	t.Helper()
	digest := before.digest(t)
	before.Metadata["query_collections"] = []object{
		{
			"name": "engine_test",
			"definition": object{
				"queries": []object{
					{"name": "ListFiles", "query": "query ListFiles { files { id } }"},
				},
			},
		},
	}
	req := s.direct.post(
		t,
		"/graphql/v1/metadata",
		object{
			"type":             "replace_metadata",
			"version":          2,
			"resource_version": before.Revision,
			"args": object{
				"metadata":                    before.Metadata,
				"allow_inconsistent_metadata": false,
			},
		},
	)
	req.Header.Set("X-Hasura-Admin-Secret", s.admin)
	send(t, req, "", 200)
	after := s.exportMetadata(t)
	assert.Greater(t, after.Revision, before.Revision)
	assert.NotEqual(t, digest, after.digest(t))

	return after
}

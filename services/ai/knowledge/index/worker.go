package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
)

const (
	chunkBytes    = 2048
	overlapBytes  = 256
	leaseDuration = 30 * time.Second
)

var errEmbedding = errors.New("invalid Knowledge embedding response")

type job struct {
	source     string
	id         string
	version    int64
	generation int64
	lease      string
	start      int
	size       int
	digest     []byte
	input      []byte
}

// One claim transfers at most one chunk. The indexed tuple comparison picks
// old generations even if complete, but skips completed current-generation jobs.
// A generation change resets progress one parent at a time, never in bulk.
const claimSQL = `WITH active AS (
  SELECT generation FROM ai.knowledge_generation WHERE fingerprint = $1 FOR SHARE
), candidate AS (
  SELECT source, id, generation, (SELECT generation FROM active) AS target FROM ai.knowledge_jobs
  WHERE (generation, ready_at) <= ((SELECT generation FROM active), now())
  ORDER BY generation, ready_at, source, id LIMIT 1 FOR UPDATE SKIP LOCKED
), discard AS (
  DELETE FROM ai.knowledge_passages p USING candidate c
  WHERE c.generation <> c.target AND (p.source, p.id) = (c.source, c.id)
), leased AS (
  UPDATE ai.knowledge_jobs j SET generation = c.target, lease = gen_random_uuid(),
    ready_at = clock_timestamp() + $2 * interval '1 second',
    byte_start = CASE WHEN c.generation = c.target THEN j.byte_start ELSE 0 END,
    failures = CASE WHEN c.generation = c.target THEN j.failures ELSE 0 END
  FROM candidate c WHERE (j.source, j.id) = (c.source, c.id)
  RETURNING j.source, j.id, j.content_version, j.generation, j.lease, j.byte_start, j.digest
), parent AS MATERIALIZED (
  SELECT l.source, l.id, l.content_version, l.generation, l.lease, l.byte_start, l.digest, convert_to(CASE l.source
    WHEN 'document' THEN (SELECT content FROM ai.knowledge_documents
                          WHERE id = l.id AND content_version = l.content_version)
    WHEN 'memory' THEN (SELECT content FROM ai.knowledge_memories
                        WHERE id = l.id AND content_version = l.content_version)
  END, 'UTF8') AS bytes FROM leased l
)
SELECT source, id, content_version, generation, lease, byte_start, octet_length(bytes),
  coalesce(digest, sha256(bytes)), substring(bytes FROM byte_start + 1 FOR $3)
FROM parent`

func (i *Index) claim(ctx context.Context) (job, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	var j job

	err := i.db.QueryRowContext(ctx, claimSQL, i.fingerprint[:],
		leaseDuration.Seconds(), chunkBytes).Scan(
		&j.source, &j.id, &j.version, &j.generation, &j.lease, &j.start, &j.size, &j.digest, &j.input,
	)
	if err != nil {
		return job{}, fmt.Errorf("leasing Knowledge passage: %w", err)
	}

	return j, nil
}

// PostgreSQL supplied a byte prefix of UTF-8. Trim only the split final rune
// and round the overlap down so both adjacent windows have valid boundaries.
func (j *job) window() (string, int) {
	end := len(j.input)
	for end > 0 && !utf8.Valid(j.input[:end]) {
		end--
	}

	next := end
	if j.start+end < j.size {
		next = end - overlapBytes
		for !utf8.RuneStart(j.input[next]) {
			next++
		}
	}

	return string(j.input[:end]), j.start + next
}

func (i *Index) step(ctx context.Context) (bool, error) {
	j, err := i.claim(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	input, next := j.window()

	vector, err := i.embed(ctx, input)
	if err != nil {
		if retryErr := i.retry(ctx, j); retryErr != nil {
			return false, retryErr
		}

		return false, err
	}

	return true, i.publish(ctx, j, j.start+len(input), next, vector)
}

func (i *Index) embed(ctx context.Context, input string) (pq.Float32Array, error) {
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()

	return embed(ctx, i.provider, i.config, input)
}

func embed(
	ctx context.Context,
	provider generator,
	config Config,
	input string,
) (pq.Float32Array, error) {
	var dimensions *int64
	if config.Dimensions != 0 {
		dimensions = new(config.Dimensions)
	}

	values, err := provider.EmbeddingsGenerate(ctx, input, config.Model, dimensions)
	if err != nil {
		return nil, fmt.Errorf("embedding Knowledge passage: %w", err)
	}

	if len(values) > maxDimensions ||
		(dimensions != nil && int64(len(values)) != config.Dimensions) {
		return nil, errEmbedding
	}

	result := make(pq.Float32Array, len(values))

	nonzero := false
	for k, value := range values {
		if math.IsNaN(value) || math.Abs(value) > math.MaxFloat32 {
			return nil, errEmbedding
		}

		result[k] = float32(value)
		nonzero = nonzero || result[k] != 0
	}

	if !nonzero {
		return nil, errEmbedding
	}

	return result, nil
}

// Parent edits replace the job in the same transaction. Both outcome paths
// condition on this exact, still-live lease; stale responses affect zero rows.
const ownsLease = ` WHERE source = $1 AND id = $2 AND content_version = $3 AND lease = $4
  AND ready_at > clock_timestamp() AND generation = $5
  AND EXISTS (SELECT FROM ai.knowledge_generation WHERE generation = $5 AND fingerprint = $6 FOR SHARE)`

func (i *Index) retry(ctx context.Context, j job) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	const query = `UPDATE ai.knowledge_jobs SET lease = NULL, failures = least(failures+1, 8),
  ready_at = now() + power(2, least(failures+1, 8)) * interval '1 second'` + ownsLease
	if _, err := i.db.ExecContext(ctx, query, j.source, j.id, j.version, j.lease,
		j.generation, i.fingerprint[:]); err != nil {
		return fmt.Errorf("scheduling Knowledge retry: %w", err)
	}

	return nil
}

func (i *Index) publish(ctx context.Context, j job, end, next int, vector pq.Float32Array) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	const query = `WITH accepted AS (
  UPDATE ai.knowledge_jobs SET lease = NULL, failures = 0, byte_start = $7, digest = $8,
    ready_at = CASE WHEN $9 THEN NULL ELSE now() END` + ownsLease + `
  RETURNING source, id
)
INSERT INTO ai.knowledge_passages (source, id, byte_start, byte_end, embedding)
  SELECT source, id, $10, $11, $12 FROM accepted`
	if _, err := i.db.ExecContext(
		ctx,
		query,
		j.source,
		j.id,
		j.version,
		j.lease,
		j.generation,
		i.fingerprint[:],
		next,
		j.digest,
		end == j.size,
		j.start,
		end,
		vector,
	); err != nil {
		return fmt.Errorf("publishing Knowledge passage: %w", err)
	}

	return nil
}

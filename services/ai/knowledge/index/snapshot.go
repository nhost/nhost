package index

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/lib/pq"
)

const (
	snapshotBytes   = 16 << 20
	maxPassages     = 8192
	passageOverhead = 512
	floatBytes      = 4
	memoryDivisor   = 4
)

var errGenerationMismatch = errors.New("inactive Knowledge embedding configuration")

// Passage contains a vector and a half-open UTF-8 byte range, never the text.
type Passage struct {
	Start  int
	End    int
	Vector []float32
}

type parent struct {
	id      string
	version int64
	digest  [sha256.Size]byte
}

type partition struct {
	stamp   []byte
	entries map[parent][]Passage
}

type snapshot struct {
	generation int64
	sources    map[string]*partition
}

// Lookup returns independent copies for a caller-visible parent only on an
// exact version and SHA-256 match. The caller must authorize the text first.
func (i *Index) Lookup(source, id string, version int64, digest [sha256.Size]byte) []Passage {
	out := slices.Clone(
		i.current.Load().lookup(source, parent{id: id, version: version, digest: digest}),
	)
	for k := range out {
		out[k].Vector = slices.Clone(out[k].Vector)
	}

	return out
}

func (s *snapshot) lookup(source string, key parent) []Passage {
	if s == nil || s.sources[source] == nil {
		return nil
	}

	return s.sources[source].entries[key]
}

func (i *Index) refreshLoop(ctx context.Context, logger *slog.Logger) {
	var warned bool
	for ctx.Err() == nil {
		err := i.refresh(ctx)
		if err != nil {
			i.current.Store(nil)
		}

		switch {
		case errors.Is(err, errGenerationMismatch):
			if !warned {
				logger.WarnContext(
					ctx,
					"Knowledge embedding configuration mismatch; restart replicas with matching settings",
				)

				warned = true
			}
		case err != nil:
			logger.WarnContext(ctx, "Knowledge index refresh unavailable")
		default:
			warned = false
		}

		wait(ctx, refreshInterval)
	}
}

// Reserve a quarter for memories. Even at maximum dimensions the document
// partition must fit at least one complete 1 MiB document with overlap.
func passageLimits(dimensions int64) map[string]int64 {
	limit := min(maxPassages, snapshotBytes/(passageOverhead+floatBytes*dimensions))
	memories := limit / memoryDivisor

	return map[string]int64{"document": limit - memories, "memory": memories}
}

func (i *Index) refresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	// The change check and any vector reads must see the same committed rows.
	tx, err := i.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("starting Knowledge refresh: %w", err)
	}

	next, err := i.loadSnapshot(ctx, tx)
	if closeErr := tx.Rollback(); closeErr != nil {
		return fmt.Errorf("ending Knowledge refresh: %w", closeErr)
	}

	if err != nil {
		return err
	}

	i.current.Store(next)

	return nil
}

func (i *Index) loadSnapshot(ctx context.Context, tx *sql.Tx) (*snapshot, error) {
	const query = `SELECT generation FROM ai.knowledge_generation WHERE fingerprint = $1`

	var generation int64

	err := tx.QueryRowContext(ctx, query, i.fingerprint[:]).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errGenerationMismatch
	}

	if err != nil {
		return nil, fmt.Errorf("reading Knowledge generation: %w", err)
	}

	previous := i.current.Load()

	next := &snapshot{generation: generation, sources: make(map[string]*partition)}
	for source, limit := range passageLimits(i.config.Dimensions) {
		var cached *partition
		if previous != nil && previous.generation == generation {
			cached = previous.sources[source]
		}

		part, err := i.loadPartition(ctx, tx, generation, source, limit, cached)
		if err != nil {
			return nil, err
		}

		next.sources[source] = part
	}

	return next, nil
}

// Completed jobs have at least one passage and are immutable until replaced.
// Hash only the bounded prefix that could contribute, using the completed-jobs
// index and fixed-width keys. An unchanged partition never reads vectors.
const stampSQL = `SELECT coalesce(sha256(string_agg(
  uuid_send(id) || int8send(content_version) || digest, ''::bytea ORDER BY id)), ''::bytea)
FROM (
  SELECT id, content_version, digest FROM ai.knowledge_jobs
  WHERE generation = $1 AND source = $2 AND ready_at IS NULL
  ORDER BY id LIMIT $3
) AS parents`

// Read one extra row to detect a parent split by the cap. A cache miss is
// preferable to presenting a partially indexed document as complete.
const snapshotSQL = `SELECT j.id, j.content_version, j.digest, p.byte_start, p.byte_end, p.embedding
FROM ai.knowledge_jobs j JOIN ai.knowledge_passages p USING (source, id)
WHERE j.generation = $1 AND j.source = $2 AND j.ready_at IS NULL
ORDER BY j.id, p.byte_start LIMIT $3`

func (i *Index) loadPartition(
	ctx context.Context,
	tx *sql.Tx,
	generation int64,
	source string,
	limit int64,
	cached *partition,
) (*partition, error) {
	var stamp []byte
	if err := tx.QueryRowContext(ctx, stampSQL, generation, source, limit).
		Scan(&stamp); err != nil {
		return nil, fmt.Errorf("checking Knowledge snapshot: %w", err)
	}

	if cached != nil && bytes.Equal(cached.stamp, stamp) {
		return cached, nil
	}

	rows, err := tx.QueryContext(ctx, snapshotSQL, generation, source, limit+1)
	if err != nil {
		return nil, fmt.Errorf("loading Knowledge snapshot: %w", err)
	}
	defer rows.Close()

	part := &partition{stamp: stamp, entries: make(map[parent][]Passage)}
	for rows.Next() {
		var (
			key    parent
			digest []byte
			p      Passage
			vector pq.Float32Array
		)
		if err := rows.Scan(
			&key.id,
			&key.version,
			&digest,
			&p.Start,
			&p.End,
			&vector,
		); err != nil {
			return nil, fmt.Errorf("reading Knowledge snapshot: %w", err)
		}

		if len(digest) != sha256.Size || int64(len(vector)) != i.config.Dimensions {
			return nil, errEmbedding
		}

		key.digest = [sha256.Size]byte(digest)
		if limit == 0 {
			delete(part.entries, key)
			break
		}

		p.Vector = vector
		part.entries[key] = append(part.entries[key], p)
		limit--
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("streaming Knowledge snapshot: %w", err)
	}

	return part, nil
}

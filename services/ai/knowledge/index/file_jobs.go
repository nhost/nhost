package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	filePageSize      = 128
	maxFileMismatches = 8
)

type fileJob struct {
	id    string
	lease string
	etag  string
	mime  string
	size  int
}

func (f *Files) activate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	const query = `INSERT INTO ai.knowledge_file_generation AS g (extractor, endpoint) VALUES ($1, $2)
ON CONFLICT (singleton) DO UPDATE SET extractor = $1, endpoint = $2,
  generation = g.generation + 1, next_id = DEFAULT
WHERE g.extractor <= $1 AND (g.extractor, g.endpoint) <> ($1, $2)`
	if _, err := f.db.ExecContext(ctx, query, fileExtractor, f.fingerprint[:]); err != nil {
		return fmt.Errorf("selecting file generation: %w", err)
	}

	return nil
}

// Scan both primary keys so deleted IDs are visited too. Advance the shared
// cursor in the same statement as the jobs. No trigger or FK on Storage, which
// may start later or be absent altogether. At most one page per replica per tick.
const reconcileFilesSQL = `WITH active AS (
  SELECT generation, next_id FROM ai.knowledge_file_generation
  WHERE extractor = $1 AND endpoint = $2 FOR UPDATE SKIP LOCKED
), page AS MATERIALIZED (
  (SELECT id FROM storage.files WHERE id >= (SELECT next_id FROM active) ORDER BY id LIMIT $3)
  UNION
  (SELECT id FROM ai.knowledge_file_jobs WHERE id >= (SELECT next_id FROM active) ORDER BY id LIMIT $3)
  ORDER BY id LIMIT $3
), eligible AS MATERIALIZED (
  SELECT s.id, s.updated_at, s.etag, s.size, s.mime_type FROM page JOIN storage.files s USING (id)
  WHERE s.is_uploaded AND s.size BETWEEN 1 AND $4 AND octet_length(s.etag) = 34
    AND s.etag ~ '^"[0-9a-f]{32}"$' AND octet_length(s.mime_type) <= 64
    AND lower(s.mime_type) ~ '^text/(plain|markdown)(; *charset=utf-8)?$'
), removed AS (
  DELETE FROM ai.knowledge_file_jobs j USING page p
  WHERE j.id = p.id AND NOT EXISTS (SELECT FROM eligible e WHERE e.id = p.id)
), queued AS (
  INSERT INTO ai.knowledge_file_jobs (id, generation, updated_at, etag, size, mime_type)
  SELECT e.id, a.generation, e.updated_at, e.etag, e.size, e.mime_type FROM eligible e CROSS JOIN active a
  WHERE NOT EXISTS (SELECT FROM ai.knowledge_file_jobs j WHERE j.id = e.id
    AND (j.generation, j.updated_at, j.etag, j.size, j.mime_type) =
        (a.generation, e.updated_at, e.etag, e.size, e.mime_type))
  ON CONFLICT (id) DO UPDATE SET generation = excluded.generation, updated_at = excluded.updated_at,
    etag = excluded.etag, size = excluded.size, mime_type = excluded.mime_type,
    lease = NULL, ready_at = DEFAULT, failures = 0, mismatches = 0, content = NULL, digest = NULL
)
UPDATE ai.knowledge_file_generation SET next_id = coalesce(
  (SELECT id FROM page ORDER BY id OFFSET ($3 - 1)), '00000000-0000-0000-0000-000000000000')
WHERE generation = (SELECT generation FROM active)`

func (f *Files) reconcile(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	if _, err := f.db.ExecContext(ctx, reconcileFilesSQL,
		fileExtractor, f.fingerprint[:], filePageSize, maxFileBytes); err != nil {
		return fmt.Errorf("reconciling Storage metadata: %w", err)
	}

	return nil
}

const currentFile = `s.id = j.id AND s.is_uploaded AND s.updated_at = j.updated_at
  AND s.etag = j.etag AND s.size = j.size AND s.mime_type = j.mime_type`

const claimFileSQL = `WITH candidate AS (
  SELECT j.id FROM ai.knowledge_file_jobs j
  WHERE j.generation = (SELECT generation FROM ai.knowledge_file_generation WHERE extractor = $1 AND endpoint = $2)
    AND j.ready_at <= now()
  ORDER BY j.ready_at, j.id LIMIT 1 FOR UPDATE SKIP LOCKED
), leased AS (
  UPDATE ai.knowledge_file_jobs j SET lease = gen_random_uuid(),
    ready_at = clock_timestamp() + $3 * interval '1 second'
  FROM candidate c WHERE j.id = c.id
  RETURNING j.id, j.lease, j.updated_at, j.etag, j.mime_type, j.size
)
SELECT j.id, j.lease, j.etag, j.mime_type, j.size FROM leased j JOIN storage.files s ON ` + currentFile

// The response is accepted only while both the generation and source row are
// still current. Hold their share locks through publication, never across HTTP.
// All failures back off, but only complete downloads can exhaust the checksum
// budget. Some stores return opaque ETags that look like single-part checksums.
const finishFileSQL = `UPDATE ai.knowledge_file_jobs j SET
  lease = NULL, content = nullif($5, ''), digest = sha256(convert_to(nullif($5, ''), 'UTF8')),
  failures = CASE WHEN $6 THEN least(failures+1, 8) ELSE 0 END,
  mismatches = CASE WHEN $7 THEN mismatches+1 WHEN $6 THEN mismatches ELSE 0 END,
  ready_at = CASE WHEN $6 AND (NOT $7 OR mismatches+1 < $8)
    THEN now() + power(2, least(failures+1, 8)) * interval '1 second' END
WHERE id = $1 AND lease = $2 AND ready_at > clock_timestamp()
  AND generation = (SELECT generation FROM ai.knowledge_file_generation
    WHERE extractor = $3 AND endpoint = $4 FOR SHARE)
  AND EXISTS (SELECT FROM storage.files s WHERE ` + currentFile + ` FOR SHARE)`

func (f *Files) step(ctx context.Context) (bool, error) {
	var j fileJob

	claim, cancel := context.WithTimeout(ctx, databaseTimeout)
	err := f.db.QueryRowContext(claim, claimFileSQL, fileExtractor, f.fingerprint[:], leaseDuration.Seconds()).
		Scan(&j.id, &j.lease, &j.etag, &j.mime, &j.size)

	cancel()

	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("leasing file: %w", err)
	}

	text, downloadErr := f.download(ctx, j)

	finish, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	if _, err := f.db.ExecContext(finish, finishFileSQL,
		j.id, j.lease, fileExtractor, f.fingerprint[:], text, downloadErr != nil,
		errors.Is(downloadErr, errFileChecksum), maxFileMismatches); err != nil {
		return false, fmt.Errorf("finishing file extraction: %w", err)
	}

	return true, downloadErr
}

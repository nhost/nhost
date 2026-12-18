// Package index asynchronously embeds Knowledge documents and memories. Its
// local vector cache is not an authorization source and never stores text.
package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxDimensions   = 4096
	maxModelBytes   = 256
	pollInterval    = time.Second
	refreshInterval = 5 * time.Second
	databaseTimeout = 5 * time.Second
	providerTimeout = 15 * time.Second
)

var errConfiguration = errors.New("invalid Knowledge embedding configuration")

//go:generate mockgen -package mock -destination mock/database.go . database
type database interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

//go:generate mockgen -package mock -destination mock/generator.go . generator
type generator interface {
	EmbeddingsGenerate(
		ctx context.Context,
		input, model string,
		dimensions *int64,
	) ([]float64, error)
}

// Config selects a single embedding space from the operator's declarations.
type Config struct {
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Dimensions int64  `json:"dimensions"`
}

// Index owns one replica's background worker and read-only snapshot.
type Index struct {
	db          database
	provider    generator
	config      Config
	fingerprint [sha256.Size]byte
	current     atomic.Pointer[snapshot]
}

// New binds a declared provider to a dedicated database pool. Include the
// endpoint in the fingerprint so repointing a compatible server forces a rebuild.
func New(db database, provider generator, config Config, endpoint string) (*Index, error) {
	if db == nil || provider == nil || strings.TrimSpace(config.Provider) == "" ||
		strings.TrimSpace(config.Model) == "" || len(config.Model) > maxModelBytes ||
		config.Dimensions < 1 || config.Dimensions > maxDimensions {
		return nil, errConfiguration
	}

	encoded, err := json.Marshal([]any{config, endpoint})
	if err != nil {
		return nil, errConfiguration
	}

	return &Index{
		db: db, provider: provider, config: config,
		fingerprint: sha256.Sum256(encoded), current: atomic.Pointer[snapshot]{},
	}, nil
}

// Run starts indexing and refreshing independently. Call once after migrations;
// cancellation stops both loops before the caller closes the pool.
func (i *Index) Run(ctx context.Context, logger *slog.Logger) {
	for ctx.Err() == nil {
		if err := i.activate(ctx); err == nil {
			break
		}

		logger.WarnContext(ctx, "Knowledge index activation unavailable")
		wait(ctx, pollInterval)
	}

	var wg sync.WaitGroup
	wg.Go(func() { i.refreshLoop(ctx, logger) })

	for ctx.Err() == nil {
		worked, err := i.step(ctx)
		if err != nil {
			// Provider and database errors can contain private text.
			logger.WarnContext(ctx, "Knowledge indexing failed; will retry")
		}

		if !worked || err != nil {
			wait(ctx, pollInterval)
		}
	}

	wg.Wait()
	i.current.Store(nil)
}

func wait(ctx context.Context, interval time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(interval):
	}
}

// Only startup may select a generation. Claims and snapshot reads follow the
// active generation by fingerprint, never rolling it back during a deployment.
func (i *Index) activate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()

	const query = `INSERT INTO ai.knowledge_generation AS g (fingerprint) VALUES ($1)
ON CONFLICT (singleton) DO UPDATE SET fingerprint = EXCLUDED.fingerprint,
  generation = g.generation + (g.fingerprint <> EXCLUDED.fingerprint)::int`
	if _, err := i.db.ExecContext(ctx, query, i.fingerprint[:]); err != nil {
		return fmt.Errorf("selecting embedding generation: %w", err)
	}

	return nil
}

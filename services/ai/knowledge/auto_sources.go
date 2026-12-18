package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nhost/nhost/services/ai/autoai/embeddings"
	"github.com/nhost/nhost/services/ai/hasura"
)

const (
	inventoryTimeout = 5 * time.Second
	inventoryPeriod  = time.Minute
	maxAutoSources   = 32
)

//go:generate mockgen -package mock -destination mock/embedding_inventory.go . embeddingInventory
type embeddingInventory interface {
	AutoEmbeddingSources(ctx context.Context, source string) ([]hasura.EmbeddingSource, error)
}

type autoCatalog struct {
	current atomic.Pointer[autoSnapshot]
	changed chan struct{}
}

type autoSnapshot struct {
	ready   bool
	sources []autoSource
}

type autoSource struct {
	object, list, key, keyType string
	inputs                     []embeddings.Input
	vector                     *autoVector
}

type autoVector struct {
	column, outdated, provider, model string
	dimensions                        *int64
}

// InvalidateAutoEmbeddings retires mappings immediately on a configuration
// webhook, even if legacy function deployment fails. Never trust event order or
// payloads as a replacement for reading the current control plane.
func (s *Service) InvalidateAutoEmbeddings() {
	s.auto.current.Store(new(autoSnapshot))

	select {
	case s.auto.changed <- struct{}{}:
	default: // A full refresh is already pending.
	}
}

// WatchAutoEmbeddings reads the complete inventory on startup, configuration
// changes and periodically on every replica. The worker's due-job filter misses
// removals and metadata-only changes. Never store this admin client on Service.
func (s *Service) WatchAutoEmbeddings(
	ctx context.Context,
	admin embeddingInventory,
	logger *slog.Logger,
) {
	ticker := time.NewTicker(inventoryPeriod)
	defer ticker.Stop()
	defer s.auto.current.Store(nil)

	for ctx.Err() == nil {
		s.auto.refresh(ctx, admin, logger)

		select {
		case <-ctx.Done():
			return
		case <-s.auto.changed:
		case <-ticker.C:
		}
	}
}

func (c *autoCatalog) refresh(ctx context.Context, admin embeddingInventory, logger *slog.Logger) {
	previous := c.current.Load()

	ctx, cancel := context.WithTimeout(ctx, inventoryTimeout)
	defer cancel()

	var next autoSnapshot

	rows, err := admin.AutoEmbeddingSources(ctx, "default")
	if err != nil || ctx.Err() != nil {
		logger.WarnContext(ctx, "Knowledge auto-embedding inventory unavailable")
	} else {
		next.ready = true
		for _, row := range rows {
			inputs := embeddings.Projection(row)
			if len(inputs) == 0 {
				continue
			}

			next.sources = append(next.sources, autoSource{
				object:  row.Object,
				list:    row.List,
				key:     row.Key,
				keyType: row.Columns[row.Key],
				inputs:  inputs,
				vector: &autoVector{
					column: row.Vector, outdated: row.Outdated,
					provider: row.Provider, model: row.Model, dimensions: row.Dimensions,
				},
			})
		}
	}

	// A webhook may have invalidated this snapshot while the two admin
	// requests were in flight. Its queued refresh wins in that case.
	c.current.CompareAndSwap(previous, &next)
}

func (a autoSource) matches(roots fields) bool {
	root := roots.get(a.list)

	return root.Type.matches("[]"+a.object, "OBJECT") && root.Args.scalar("limit", "Int") &&
		root.Args.get("where").Type.matches(a.object+"_bool_exp", "INPUT_OBJECT") &&
		root.Args.get("order_by").Type.matches("[]"+a.object+"_order_by", "INPUT_OBJECT")
}

// Only introspect types already advertised by this caller's list roots. The
// second request shares the discovery deadline and contains no worker values,
// aliases, operations, filters, provider settings or configuration identifiers.
func (s *Service) discoverAuto(
	ctx context.Context,
	headers http.Header,
	sc *schema,
) ([]autoSource, error) {
	current := s.auto.current.Load()
	if current == nil || !current.ready {
		return nil, errGraphQLUnavailable
	}

	var candidates []autoSource
	for _, src := range current.sources {
		if src.matches(sc.Roots.Query.Fields) {
			candidates = append(candidates, src)
		}
	}

	if len(candidates) == 0 || sc.Direction.Values.get("asc").Name == "" {
		return nil, nil
	}

	if len(candidates) > maxAutoSources {
		return nil, errGraphQLLimit
	}

	data, err := s.client.execute(ctx, headers, columnQuery(candidates), nil)
	if err != nil {
		return nil, err
	}

	var types map[string]schemaType
	if json.Unmarshal(data, &types) != nil || ctx.Err() != nil || current != s.auto.current.Load() {
		return nil, errGraphQLUnavailable
	}

	var visible []autoSource
	for i, src := range candidates {
		id := strconv.Itoa(i)

		columns := types["c"+id].Fields
		if len(columns) == 0 {
			return nil, errGraphQLUnavailable
		}

		if p, ok := src.project(
			columns,
			types["f"+id].Inputs,
			types["o"+id].Inputs,
			types["k"+id].Inputs,
		); ok {
			visible = append(visible, p)
		}
	}

	return visible, nil
}

func columnQuery(candidates []autoSource) string {
	var query strings.Builder
	query.WriteString("query KnowledgeColumns {\n")

	for i, a := range candidates {
		fmt.Fprintf(&query, `c%d: __type(name:%q) { ...Columns }
f%d: __type(name:%q) { ...Inputs }
o%d: __type(name:%q) { ...Inputs }
k%d: __type(name:%q) { ...Inputs }
`, i, a.object, i, a.object+"_bool_exp", i, a.object+"_order_by", i, a.keyType+"_comparison_exp")
	}

	query.WriteString("}\n" + fieldFragments)

	return query.String()
}

// A hidden input still contributes to the stored vector. Retain only readable
// fields for lexical retrieval and drop the whole vector in that case. These
// are schema capabilities, not a substitute for checking each returned value.
func (a autoSource) project(columns, filter, order, comparison fields) (autoSource, bool) {
	if !columns.scalar(a.key, a.keyType) || !order.get(a.key).Type.matches("order_by", "ENUM") ||
		!filter.get(a.key).Type.matches(a.keyType+"_comparison_exp", "INPUT_OBJECT") ||
		!comparison.scalar("_eq", a.keyType) || !comparison.scalar("_gt", a.keyType) {
		var unavailable autoSource
		return unavailable, false
	}

	var visible []embeddings.Input
	for _, input := range a.inputs {
		if columns.scalar(input.Name, input.Scalar) {
			visible = append(visible, input)
		}
	}

	v := a.vector
	if len(visible) != len(a.inputs) || !columns.scalar(v.column, "vector") ||
		(v.outdated != "" && !columns.scalar(v.outdated, "Boolean")) {
		a.vector = nil
	}

	a.inputs = visible

	return a, len(visible) > 0
}

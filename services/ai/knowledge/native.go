package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/nhost/nhost/services/ai/hasura"
)

const (
	refVersion        = 1
	maxTitle          = 256
	maxTimestamp      = 64
	provenanceTimeout = time.Second
)

type reference struct {
	Version int    `json:"version"`
	Source  string `json:"source_type"`
	ID      string `json:"id"`
	Digest  string `json:"digest"`
	Root    string `json:"root,omitempty"`
	KeyType string `json:"key_type,omitempty"`
}

func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

func (r reference) valid() bool {
	digest, err := hex.DecodeString(r.Digest)

	if r.Version != refVersion || err != nil || len(digest) != sha256.Size ||
		hex.EncodeToString(digest) != r.Digest {
		return false
	}

	if r.Source == autoEmbeddings {
		_, ok := keyVariable(r.KeyType, r.ID)
		return ok && r.Root != "" && len(r.Root) <= maxAutoKeyBytes
	}

	return (r.Source == document || r.Source == memory || r.Source == storage) && r.Root == "" &&
		r.KeyType == "" &&
		validID(r.ID)
}

type citation struct {
	Ref     reference `json:"ref"`
	Source  string    `json:"source_type"`
	Start   int       `json:"byte_start"`
	End     int       `json:"byte_end"`
	Title   string    `json:"title,omitempty"`
	Created string    `json:"created_at,omitempty"`
	Updated string    `json:"updated_at,omitempty"`
}

type row struct {
	Root    string         `json:"-"`
	KeyType string         `json:"-"`
	Version *hasura.BigInt `json:"contentVersion"`
	ID      string         `json:"id"`
	Content string         `json:"content"`
	Created string         `json:"createdAt"`
	Updated string         `json:"updatedAt"`
	Title   string         `json:"title"`
}

func (r row) cite(source string, start, end int) citation {
	sum := sha256.Sum256([]byte(r.Content))

	return citation{
		Ref: reference{
			Version: refVersion,
			Source:  source,
			ID:      r.ID,
			Digest:  hex.EncodeToString(sum[:]),
			Root:    r.Root,
			KeyType: r.KeyType,
		},
		Source:  source,
		Start:   start,
		End:     end,
		Title:   "",
		Created: "",
		Updated: "",
	}
}

// Ranges are half-open UTF-8 byte ranges, not rune or UTF-16 indices.
func boundary(text string, end int) int {
	if end >= len(text) {
		return len(text)
	}

	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}

	return end
}

func (a access) provenance() string {
	fields := "id"
	if a.title {
		fields += " title"
	}

	if a.created {
		fields += " createdAt"
	}

	if a.updated {
		fields += " updatedAt"
	}

	return fields
}

func (a access) annotate(c *citation, r row) {
	if a.title {
		c.Title = r.Title[:boundary(r.Title, maxTitle)]
	}

	if a.created && len(r.Created) <= maxTimestamp {
		c.Created = r.Created
	}

	if a.updated && len(r.Updated) <= maxTimestamp {
		c.Updated = r.Updated
	}
}

type nativeSource struct {
	access

	transfer *transfer
}

// Resolve a single ID through either permitted root. Unlike an absent row,
// an absent response alias or a null list means the operation failed.
func (n nativeSource) lookup(ctx context.Context, id, projection string) (row, error) {
	var empty row

	query := fmt.Sprintf(`query KnowledgeRead($id:uuid!) {
  rows: %s(where:{id:{_eq:$id}}, limit:1) { %s }
}`, n.table.list, projection)
	if n.byPK {
		query = fmt.Sprintf(
			`query KnowledgeRead($id:uuid!) { item: %s(id:$id) { %s } }`,
			n.table.one,
			projection,
		)
	}

	data, err := n.transfer.execute(ctx, query, map[string]any{"id": id})
	if err != nil {
		return empty, err
	}

	var result struct {
		Item json.RawMessage `json:"item"`
		Rows []row           `json:"rows"`
	}
	if json.Unmarshal(data, &result) != nil {
		return empty, errGraphQLUnavailable
	}

	if n.byPK {
		var item row
		if json.Unmarshal(result.Item, &item) != nil {
			return empty, errGraphQLUnavailable
		}

		return item, nil
	}

	if result.Rows == nil || len(result.Rows) > 1 {
		return empty, errGraphQLUnavailable
	}

	if len(result.Rows) == 0 {
		return empty, nil
	}

	return result.Rows[0], nil
}

// Titles have no database size constraint. Fetch them separately and last,
// so a large or unavailable title cannot cost a caller the content itself.
func (n nativeSource) enrich(ctx context.Context, items []*citation) error {
	projection := n.provenance()
	if projection == "id" || len(items) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, provenanceTimeout)
	defer cancel()

	if len(items) == 1 {
		item, err := n.lookup(ctx, items[0].Ref.ID, projection)
		if errors.Is(err, errCredentials) {
			return err
		}

		if err == nil && items[0].Ref.ID == item.ID {
			n.annotate(items[0], item)
		}

		return nil
	}

	if !n.batch {
		return nil
	}

	byID := make(map[string]*citation, len(items))

	ids := make([]string, 0, len(items))
	for _, item := range items {
		byID[item.Ref.ID] = item
		ids = append(ids, item.Ref.ID)
	}

	query := fmt.Sprintf(`query KnowledgeProvenance($ids:[uuid!]!, $limit:Int!) {
  rows: %s(where:{id:{_in:$ids}}, limit:$limit) { %s }
}`, n.table.list, projection)

	data, err := n.transfer.execute(ctx, query, map[string]any{"ids": ids, "limit": len(ids)})
	if errors.Is(err, errCredentials) {
		return err
	}

	var result struct {
		Rows []row `json:"rows"`
	}
	if err == nil && json.Unmarshal(data, &result) == nil {
		for _, item := range result.Rows {
			if dest := byID[item.ID]; dest != nil {
				n.annotate(dest, item)
			}
		}
	}

	return nil
}

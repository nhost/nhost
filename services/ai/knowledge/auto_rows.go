package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const maxAutoKeyBytes = 512

// One application row gets one citation and one transfer budget per table,
// even if several workers populate different vector columns. Keep worker
// aliases out of caller queries, excerpts and references.
type autoTable struct {
	object, list, key, keyType string
	text, ilike                []string
	excludeKeys                bool
	vectors                    []autoSource
}

func autoTables(sources []autoSource) []autoTable {
	var tables []autoTable

	byRoot := make(map[string]int)
	for _, src := range sources {
		var text []string
		for _, input := range src.inputs {
			switch input.Scalar {
			case "String", "citext", "bpchar":
				text = append(text, input.Name)
			}
		}

		if len(text) == 0 || len(src.list) > maxAutoKeyBytes {
			continue
		}

		pos, exists := byRoot[src.list]
		if !exists {
			pos = len(tables)
			byRoot[src.list] = pos
			tables = append(
				tables,
				autoTable{
					object:      src.object,
					list:        src.list,
					key:         src.key,
					keyType:     src.keyType,
					text:        nil,
					ilike:       nil,
					excludeKeys: src.excludeKeys,
					vectors:     nil,
				},
			)
		}

		t := &tables[pos]
		for _, name := range text {
			if !slices.Contains(t.text, name) {
				t.text = append(t.text, name)
				if slices.Contains(src.ilike, name) {
					t.ilike = append(t.ilike, name)
				}
			}
		}

		if src.vector != nil {
			t.vectors = append(t.vectors, src)
		}
	}

	return tables
}

func (t autoTable) projection() string {
	fields := map[string]bool{t.key: true}
	for _, name := range t.text {
		fields[name] = true
	}

	for _, src := range t.vectors {
		for _, input := range src.inputs {
			fields[input.Name] = true
		}

		fields[src.vector.column] = true
		if src.vector.outdated != "" {
			fields[src.vector.outdated] = true
		}
	}

	return strings.Join(slices.Sorted(maps.Keys(fields)), " ")
}

// IDs travel as canonical strings in refs (including bigint, which can exceed
// JavaScript's safe integer range). Only the current descriptor selects a type.
func keyVariable(typ, id string) (any, bool) {
	if id == "" || len(id) > maxAutoKeyBytes || strings.ContainsRune(id, 0) {
		return nil, false
	}

	switch typ {
	case "uuid":
		return id, validID(id)
	case "String":
		return id, true
	case "Int", "bigint":
		const intBits = 32

		bits := 64
		if typ == "Int" {
			bits = intBits
		}

		n, err := strconv.ParseInt(id, 10, bits)

		return n, err == nil && strconv.FormatInt(n, 10) == id
	default:
		return nil, false
	}
}

type autoRow map[string]json.RawMessage

func (r autoRow) value(name string) json.RawMessage {
	raw := r[name]
	if string(raw) == "null" {
		return nil
	}

	return raw
}

func (t autoTable) item(values autoRow) (row, error) {
	var item row

	raw := values.value(t.key)
	if len(raw) == 0 {
		return item, nil
	}

	id := string(raw)
	if raw[0] == '"' {
		if json.Unmarshal(raw, &id) != nil {
			return item, errGraphQLUnavailable
		}
	} else if t.keyType != "Int" && t.keyType != "bigint" {
		return item, errGraphQLUnavailable
	}

	if _, ok := keyVariable(t.keyType, id); !ok {
		return item, errGraphQLLimit
	}

	item.ID, item.Root, item.KeyType = id, t.list, t.keyType

	var text []string
	for _, name := range t.text {
		var v string
		if json.Unmarshal(values[name], &v) == nil && strings.TrimSpace(v) != "" {
			text = append(text, v)
		}
	}

	item.Content = strings.Join(text, "\n")

	return item, nil
}

func (t autoTable) keywordFilter(pattern string) []map[string]any {
	terms := make([]map[string]any, 0, len(t.ilike))
	for _, name := range t.ilike {
		terms = append(terms, map[string]any{name: map[string]string{"_ilike": pattern}})
	}

	return terms
}

func (t autoTable) page(
	ctx context.Context,
	transfer *transfer,
	where map[string]any,
	limit int,
) ([]autoRow, error) {
	query := fmt.Sprintf(`query KnowledgeRows($where:%s_bool_exp!, $limit:Int!) {
  rows: %s(where:$where, order_by:{%s:asc}, limit:$limit) { %s }
}`, t.object, t.list, t.key, t.projection())

	data, err := transfer.execute(ctx, query, map[string]any{"where": where, "limit": limit})
	if err != nil {
		return nil, err
	}

	var page struct {
		Rows []autoRow `json:"rows"`
	}
	if json.Unmarshal(data, &page) != nil || page.Rows == nil || len(page.Rows) > limit {
		return nil, errGraphQLUnavailable
	}

	return page.Rows, nil
}

func (s *Service) readAuto(
	ctx context.Context,
	headers http.Header,
	caps *capabilities,
	q readRequest,
) (*readResponse, error) {
	if caps.autoErr != nil {
		return nil, caps.autoErr
	}

	for _, t := range autoTables(caps.auto) {
		if t.list != q.Ref.Root || t.keyType != q.Ref.KeyType {
			continue
		}

		key, ok := keyVariable(t.keyType, q.Ref.ID)
		if !ok {
			return nil, errNotFound
		}

		t.vectors = nil // No vector inputs or provider calls for a text window.
		where := map[string]any{t.key: map[string]any{"_eq": key}}

		rows, err := t.page(ctx, s.client.transfer(headers), where, 1)
		if err != nil {
			return nil, err
		}

		if caps.catalog != s.auto.current.Load() {
			return nil, errGraphQLUnavailable
		}

		if len(rows) == 0 {
			return nil, errNotFound
		}

		item, err := t.item(rows[0])
		if err != nil {
			return nil, err
		}

		return readWindow(item, q)
	}

	return nil, errNotFound
}

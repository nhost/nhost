package hasura

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// EmbeddingSource is control-plane data. The operations are only for structural
// inspection; neither they nor the metadata export belong in a caller request.
type EmbeddingSource struct {
	Object, List, UpdateByPK, Update string
	Key, Vector, Outdated            string
	Columns                          map[string]string // GraphQL fields backed by physical columns.
	Query, Mutation                  string
	Provider, Model                  string
	Dimensions                       *int64
}

// Read the configuration and the physical column identities in one snapshot.
// Joining by name keeps even quoted identifiers out of the SQL text. INCLUDE
// columns in a unique index aren't part of the key.
const embeddingInventory = `SELECT json_build_object(
  'table', json_build_object('schema', c.schema_name, 'name', c.table_name),
  'key', k.attname, 'vector', v.attname,
  'columns', (SELECT json_object_agg(a.attname, t.typname)
              FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid
              WHERE a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped),
  'provider', c.provider, 'model', c.model, 'dimensions', c.dimensions,
  'query', c.query, 'mutation', c.mutation)
FROM ai.auto_embeddings_configuration c
JOIN pg_namespace n ON n.nspname::text = c.schema_name
JOIN pg_class r ON r.relnamespace = n.oid AND r.relname::text = c.table_name
JOIN pg_index i ON i.indrelid = r.oid AND i.indisprimary AND i.indnkeyatts = 1
JOIN pg_attribute k ON k.attrelid = r.oid AND k.attnum = i.indkey[0]
JOIN pg_attribute v ON v.attrelid = r.oid AND v.attname::text = c.column_name AND NOT v.attisdropped
JOIN pg_type vt ON vt.oid = v.atttypid AND vt.typname = 'vector'
WHERE r.oid <> 'ai.auto_embeddings_configuration'::regclass
  AND (v.atttypmod < 1 OR c.dimensions IS NULL OR c.dimensions = v.atttypmod)
  AND octet_length(c.query) BETWEEN 1 AND 65536 AND octet_length(c.mutation) BETWEEN 1 AND 65536
ORDER BY c.id`

type embeddingRow struct {
	Table           QualifiedTable
	Key, Vector     string
	Columns         map[string]string
	Query, Mutation string
	Provider, Model string
	Dimensions      *int64
}

type tableNames struct {
	Object  string                                                    `json:"custom_name"`
	Roots   map[string]json.RawMessage                                `json:"custom_root_fields"`
	Columns map[string]TrackTableRequestArgsConfigurationColumnConfig `json:"column_config"`
	Legacy  map[string]string                                         `json:"custom_column_names"`
}

type trackedSource struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Customization struct {
		Convention string            `json:"naming_convention"`
		Roots      map[string]string `json:"root_fields"`
		Types      map[string]string `json:"type_names"`
	} `json:"customization"`
	Tables []struct {
		Table QualifiedTable `json:"table"`
		Names tableNames     `json:"configuration"`
	} `json:"tables"`
}

var errInventory = errors.New("auto-embedding inventory unavailable")

// AutoEmbeddingSources resolves only tables tracked on the same PostgreSQL
// source as the configurations. Never propagate admin responses (the export
// can contain unrelated secrets), including on partial or malformed results.
func (c *Client) AutoEmbeddingSources(
	ctx context.Context,
	source string,
) ([]EmbeddingSource, error) {
	rows, err := c.runSQL(ctx, source, embeddingInventory, true)
	if err != nil || rows.ResultType != "TuplesOk" || len(rows.Result) == 0 {
		return nil, errInventory
	}

	if len(rows.Result) == 1 {
		return nil, nil
	}

	var export struct {
		Sources []trackedSource `json:"sources"`
	}

	req := map[string]any{"type": "export_metadata", "args": map[string]any{}}
	if err := c.QueryMetadata(ctx, req, &export); err != nil {
		return nil, errInventory
	}

	for _, db := range export.Sources {
		if db.Name == source && db.Kind == "postgres" {
			return db.resolve(rows.Result[1:])
		}
	}

	return nil, errInventory
}

func (db trackedSource) resolve(rows [][]any) ([]EmbeddingSource, error) {
	// Don't guess roots or generated input types for namespaced schemas.
	custom := db.Customization
	if len(custom.Roots) != 0 || len(custom.Types) != 0 ||
		cmp.Or(custom.Convention, "hasura-default") != "hasura-default" {
		return nil, nil
	}

	tables := make(map[QualifiedTable]tableNames, len(db.Tables))
	for _, t := range db.Tables {
		tables[t.Table] = t.Names
	}

	var sources []EmbeddingSource
	for _, row := range rows {
		if len(row) != 1 {
			return nil, errInventory
		}

		var entry embeddingRow

		raw, ok := row[0].(string)
		if !ok || json.Unmarshal([]byte(raw), &entry) != nil {
			return nil, errInventory
		}

		if names, tracked := tables[entry.Table]; tracked {
			if src, valid := names.source(entry); valid {
				sources = append(sources, src)
			}
		}
	}

	return sources, nil
}

// Hasura can export a custom root as a string or a name/comment object.
func (n tableNames) root(name, fallback string) string {
	raw := n.Roots[name]
	if len(raw) == 0 {
		return fallback
	}

	var value string
	if json.Unmarshal(raw, &value) == nil {
		return cmp.Or(value, fallback)
	}

	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}

	return cmp.Or(obj.Name, fallback)
}

var graphName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

func (n tableNames) source(row embeddingRow) (EmbeddingSource, bool) {
	name := row.Table.Name
	if row.Table.Schema != "public" {
		name = row.Table.Schema + "_" + name
	}

	object := cmp.Or(n.Object, name)
	columns := make(map[string]string, len(row.Columns))

	field := func(column string) string {
		return cmp.Or(n.Columns[column].CustomName, n.Legacy[column], column)
	}
	for column, typ := range row.Columns {
		mapped := field(column)

		_, duplicate := columns[mapped]
		if duplicate || !graphName.MatchString(mapped) || strings.HasPrefix(mapped, "__") ||
			(n.Legacy[column] != "" && n.Legacy[column] != mapped) {
			var invalid EmbeddingSource
			return invalid, false
		}

		columns[mapped] = graphScalar(typ)
	}

	var outdated string
	if row.Columns["outdated"] == "bool" {
		outdated = field("outdated")
	}

	src := EmbeddingSource{
		Object:     object,
		List:       n.root("select", object),
		UpdateByPK: n.root("update_by_pk", "update_"+object+"_by_pk"),
		Update:     n.root("update", "update_"+object),
		Key:        field(row.Key),
		Vector:     field(row.Vector),
		Outdated:   outdated,
		Columns:    columns,
		Query:      row.Query,
		Mutation:   row.Mutation,
		Provider:   row.Provider,
		Model:      row.Model,
		Dimensions: row.Dimensions,
	}

	return src, graphName.MatchString(object) && !strings.HasPrefix(object, "__") &&
		columns[src.Vector] == "vector"
}

func graphScalar(typ string) string {
	switch typ {
	case "text", "varchar":
		return "String"
	case "int2":
		return "smallint"
	case "int4":
		return "Int"
	case "int8":
		return "bigint"
	case "bool":
		return "Boolean"
	case "float4":
		return "Float"
	case "vector",
		"uuid",
		"numeric",
		"float8",
		"bpchar",
		"citext",
		"date",
		"timestamp",
		"timestamptz":
		return typ
	default:
		return ""
	}
}

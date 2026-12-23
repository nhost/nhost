package graphqlschema

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// MaxDepth bounds the number of batched __type requests in one lookup.
const MaxDepth = 5

const (
	defaultDepth = 2
	maxNames     = 16
)

var graphQLName = regexp.MustCompile(`^[_A-Za-z][_0-9A-Za-z]*$`)

// Selection requests an SDL excerpt rather than a standalone schema.
type Selection struct {
	Queries   []string `json:"queries"`
	Mutations []string `json:"mutations"`
	Types     []string `json:"types"`
	Depth     *int     `json:"depth"`
}

// GraphQL introspection can select a type by name, but cannot select a single
// field. Fetch only the requested root lists and filter them before following
// references. Include descriptions for signatures at depth zero, but omit
// them from compact lookups because they can dwarf the signatures themselves.
const rootQuery = `
query OperationSignatures($queries: Boolean!, $mutations: Boolean!) {
  __schema {
    queryType @include(if: $queries) { ...FullType }
    mutationType @include(if: $mutations) { ...FullType }
  }
}
`

const detailsFragment = `
fragment FullType on __Type {
  kind
  name
  fields(includeDeprecated: true) {
    name
    args { ...Argument }
    type { ...TypeRef }
  }
  inputFields { ...Argument }
  interfaces { name kind }
  possibleTypes { name kind }
  enumValues(includeDeprecated: true) { name }
}
fragment Argument on __InputValue {
  name
  type { ...TypeRef }
  defaultValue
}
` + typeRefFragment

func (s Selection) validationHint() string {
	count := len(s.Queries) + len(s.Mutations) + len(s.Types)
	if count == 0 {
		return "pass at least one name in queries, mutations or types, or send {} for a summary."
	}

	if count > maxNames {
		return fmt.Sprintf(
			"pass at most %d names total across queries, mutations and types.",
			maxNames,
		)
	}

	for _, group := range [][]string{s.Queries, s.Mutations, s.Types} {
		for _, name := range group {
			if !graphQLName.MatchString(name) {
				return "use bare names like Item or users, not [Item]! or users(limit: 5)."
			}
		}
	}

	minDepth := 0
	if len(s.Types) > 0 {
		minDepth = 1
	}

	if s.Depth != nil && (*s.Depth < minDepth || *s.Depth > MaxDepth) {
		return fmt.Sprintf("set depth to a value between %d and %d.", minDepth, MaxDepth)
	}

	return ""
}

// Lookup renders root signatures first, then explicit types and their references
// breadth-first. Each fetch decodes the caller's role-scoped GraphQL data into dst.
func (s Selection) Lookup(
	fetch func(query string, variables map[string]any, dst any) error,
) (string, error) {
	// The agent loop masks tool errors. Only return local guidance as SDL comments,
	// never fetch errors, which may contain private endpoint data.
	if hint := s.validationHint(); hint != "" {
		return "# Invalid selection: " + hint + "\n", nil
	}

	var (
		out   strings.Builder
		queue typeQueue
	)

	for _, name := range s.Types {
		queue.add(name)
	}

	depth := defaultDepth
	if s.Depth != nil {
		depth = *s.Depth
	}

	if len(s.Queries)+len(s.Mutations) > 0 {
		var roots IntrospectionResponse

		fragment := detailsFragment
		if depth == 0 {
			fragment = fullTypeFragment
		}

		vars := map[string]any{"queries": len(s.Queries) > 0, "mutations": len(s.Mutations) > 0}
		if err := fetch(rootQuery+fragment, vars, &roots); err != nil {
			return "", fmt.Errorf("fetching operation signatures: %w", err)
		}

		queries := queue.selectFields(&out, "Query", &roots.Schema.QueryType, s.Queries)
		mutations := queue.selectFields(&out, "Mutation", roots.Schema.MutationType, s.Mutations)
		writeDefinition(&out, queries)
		writeDefinition(&out, mutations)
	}

	start := 0
	for level := 0; level < depth && start < len(queue.names); level++ {
		batch := queue.names[start:]
		start = len(queue.names)
		query, vars := typeQuery(batch)

		types := make(map[string]*Type, len(batch))
		if err := fetch(query, vars, &types); err != nil {
			return "", fmt.Errorf("fetching type definitions: %w", err)
		}

		queue.renderBatch(&out, batch, types, level+1 < depth)
	}

	if queue.limited && depth > 0 {
		out.WriteString("# Type limit reached. Request missing definitions by name with types.\n")
	}

	return out.String(), nil
}

func typeAlias(i int) string {
	return "t" + strconv.Itoa(i)
}

// Only generated aliases enter the document. All names, including those
// returned by the endpoint, travel as variables.
func typeQuery(names []string) (string, map[string]any) {
	params := make([]string, len(names))
	fields := make([]string, len(names))
	vars := make(map[string]any, len(names))

	for i, name := range names {
		alias := typeAlias(i)
		params[i] = "$" + alias + ": String!"
		fields[i] = alias + ": __type(name: $" + alias + ") { ...FullType }"
		vars[alias] = name
	}

	return "query TypeDetails(" + strings.Join(params, ", ") + ") { " +
		strings.Join(fields, " ") + " }\n" + detailsFragment, vars
}

type typeQueue struct {
	names   []string
	limited bool
}

func (q *typeQueue) renderBatch(
	out *strings.Builder, names []string, types map[string]*Type, expand bool,
) {
	for i, name := range names {
		t := types[typeAlias(i)]
		if t == nil || t.Name == nil || *t.Name != name {
			out.WriteString(
				"# Unknown type " + strconv.Quote(name) + ". Check the referenced type name.\n",
			)

			continue
		}

		writeDefinition(out, t)

		if expand {
			q.references(*t)
		}
	}
}

func (q *typeQueue) add(name string) {
	if slices.Contains(q.names, name) {
		return
	}

	if len(q.names) == maxNames {
		q.limited = true
		return
	}

	q.names = append(q.names, name)
}

func (q *typeQueue) reference(t Type) {
	for t.OfType != nil {
		t = *t.OfType
	}

	if t.Name != nil && t.Kind != KindScalar {
		q.add(*t.Name)
	}
}

func (q *typeQueue) field(f Field) {
	q.reference(f.Type)

	for _, arg := range f.Args {
		q.reference(arg.Type)
	}
}

func (q *typeQueue) references(t Type) {
	for _, f := range t.Fields {
		q.field(f)
	}

	for _, f := range t.InputFields {
		q.reference(f.Type)
	}

	for _, iface := range t.Interfaces {
		q.reference(iface)
	}

	for _, possible := range t.PossibleTypes {
		q.reference(possible)
	}
}

func (q *typeQueue) selectFields(
	out *strings.Builder, kind string, root *Type, names []string,
) *Type {
	selected := make(map[string]Field)
	if root != nil {
		for _, field := range root.Fields {
			if slices.Contains(names, field.Name) {
				selected[field.Name] = field
			}
		}
	}

	for _, name := range names {
		if field, ok := selected[name]; ok {
			q.field(field)
		} else {
			fmt.Fprintf(
				out,
				"# Unknown %s %q. Check the schema summary.\n",
				strings.ToLower(kind),
				name,
			)
		}
	}

	if len(selected) == 0 {
		return nil
	}

	selectedRoot := *root
	selectedRoot.Kind = KindObject

	if selectedRoot.Name == nil {
		selectedRoot.Name = &kind
	}

	selectedRoot.Fields = make([]Field, 0, len(selected))
	for _, name := range slices.Sorted(maps.Keys(selected)) {
		selectedRoot.Fields = append(selectedRoot.Fields, selected[name])
	}

	return &selectedRoot
}

func writeDefinition(out *strings.Builder, t *Type) {
	if t == nil {
		return
	}

	doc := new(ast.SchemaDocument)
	doc.Definitions = ast.DefinitionList{definition(t)}
	out.Write(Format(doc))
	out.WriteByte('\n')
}

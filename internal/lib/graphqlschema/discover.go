package graphqlschema

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Options controls progressive discovery. With no options, only names are fetched.
type Options struct {
	Summary   *bool    `json:"summary,omitempty"`
	Search    string   `json:"search,omitempty"`
	Queries   []string `json:"queries,omitempty"`
	Mutations []string `json:"mutations,omitempty"`
	Depth     *uint    `json:"depth,omitempty"`
}

var errSelection = errors.New("invalid schema selection")

// SummaryOnly reports whether the lightweight introspection query is sufficient.
func (o Options) SummaryOnly() bool {
	return o.Search == "" && o.Queries == nil && o.Mutations == nil && o.Depth == nil &&
		(o.Summary == nil || *o.Summary)
}

// Query returns the introspection document needed by these options.
func (o Options) Query() string {
	if o.SummaryOnly() {
		return SummaryIntrospectionQuery
	}

	return IntrospectionQuery
}

// Render returns names, search matches or SDL from the same authorized response.
func (o Options) Render(response ResponseIntrospection) (string, error) {
	if o.SummaryOnly() {
		return summarize(response), nil
	}

	return o.Inspect(response.Data.Schema.AST())
}

// Inspect selects operations from an already loaded schema. Explicit selection
// never includes all fields from an omitted root.
func (o Options) Inspect(schema *ast.Schema) (string, error) {
	if o.SummaryOnly() {
		return summaryJSON(rootNames(schema.Query), rootNames(schema.Mutation)), nil
	}

	all := o.Queries == nil && o.Mutations == nil
	if o.Search != "" {
		if !all || o.Depth != nil {
			return "", fmt.Errorf(
				"%w: use search separately from queries, mutations and depth",
				errSelection,
			)
		}

		return Search(schema, o.Search)
	}

	queries, mutations := o.Queries, o.Mutations

	depth := uint(1)
	if all {
		queries, mutations = rootNames(schema.Query), rootNames(schema.Mutation)
		depth = math.MaxUint
	}

	if o.Depth != nil {
		depth = *o.Depth
	}

	if len(queries)+len(mutations) == 0 {
		return "", fmt.Errorf("%w: no operations selected", errSelection)
	}

	if err := validateNames(schema.Query, queries, "query"); err != nil {
		return "", err
	}

	if err := validateNames(schema.Mutation, mutations, "mutation"); err != nil {
		return "", err
	}

	return string(Format(Select(schema, queries, mutations, depth))), nil
}

func validateNames(root *ast.Definition, names []string, kind string) error {
	for _, name := range names {
		if root == nil || strings.HasPrefix(name, "__") || root.Fields.ForName(name) == nil {
			return fmt.Errorf("%w: unknown %s %q", errSelection, kind, name)
		}
	}

	return nil
}

func rootNames(root *ast.Definition) []string {
	if root == nil {
		return nil
	}

	names := make([]string, 0, len(root.Fields))
	for _, field := range root.Fields {
		if !strings.HasPrefix(field.Name, "__") {
			names = append(names, field.Name)
		}
	}

	return names
}

func summarize(response ResponseIntrospection) string {
	schema := &response.Data.Schema

	var mutations []string
	if schema.MutationType != nil {
		mutations = fieldNames(schema.MutationType.Fields)
	}

	return summaryJSON(fieldNames(schema.QueryType.Fields), mutations)
}

func summaryJSON(queries, mutations []string) string {
	summary := map[string][]string{"query": queries}
	if mutations != nil {
		summary["mutation"] = mutations
	}

	b, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return fmt.Sprintf("failed to marshal summary: %v", err)
	}

	return string(b)
}

func fieldNames(fields []Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}

	return names
}

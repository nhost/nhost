package graphqlschema

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

const maxMatches = 20

type match struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	priority    int
}

// Search matches every whitespace-separated term, case insensitively. Prefer
// operations and output fields to the many generated filter and input types.
func Search(schema *ast.Schema, search string) (string, error) {
	search = strings.ToLower(strings.TrimSpace(search))

	terms := strings.Fields(search)
	if len(terms) == 0 {
		return "", fmt.Errorf("%w: supply search terms", errSelection)
	}

	matches := make([]match, 0)
	add := func(name, description string, priority int) {
		if !containsTerms(strings.ToLower(name+" "+description), terms) {
			return
		}

		lowerName := strings.ToLower(name)
		_, field, qualified := strings.Cut(name, ".")

		switch {
		case strings.EqualFold(name, search) || strings.EqualFold(field, search):
			priority -= 6
		case strings.Contains(lowerName, search):
			priority -= 4
		// Prefer a multi-word name match without also boosting each of its arguments.
		case !strings.Contains(name, "(") && containsTerms(lowerName, terms):
			priority -= 3
		// Rank usage examples that name the field itself ahead of passing mentions.
		case qualified && strings.Contains(description, field):
			priority -= 2
		}

		matches = append(matches, match{Name: name, Description: description, priority: priority})
	}
	// Do not search disabled roots or types reachable only through those roots.
	doc := Select(schema, rootNames(schema.Query), rootNames(schema.Mutation), math.MaxUint)
	for _, def := range doc.Definitions {
		if def.BuiltIn || strings.HasPrefix(def.Name, "__") {
			continue
		}

		searchDefinition(schema, def, add)
	}

	slices.SortFunc(
		matches,
		func(a, b match) int { return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(a.Name, b.Name)) },
	)

	data, err := json.MarshalIndent(distinctMatches(matches), "", "  ")
	if err != nil {
		return "", fmt.Errorf("encoding schema matches: %w", err)
	}

	return string(data), nil
}

func containsTerms(text string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}

	return true
}

func searchDefinition(schema *ast.Schema, def *ast.Definition, add func(string, string, int)) {
	prefix, priority := def.Name, 1
	switch {
	case schema.Query != nil && schema.Query.Name == def.Name:
		prefix, priority = "query", 0
	case schema.Mutation != nil && schema.Mutation.Name == def.Name:
		prefix, priority = "mutation", 0
	default:
		if def.Kind == ast.InputObject || def.Kind == ast.Enum {
			priority = 2
		}
	}

	add(def.Name, def.Description, priority)

	for _, field := range def.Fields {
		if strings.HasPrefix(field.Name, "__") {
			continue
		}

		name := prefix + "." + field.Name
		add(name, field.Description, priority)

		for _, arg := range field.Arguments {
			add(name+"("+arg.Name+":)", arg.Description, priority)
		}
	}

	for _, v := range def.EnumValues {
		add(prefix+"."+v.Name, v.Description, priority)
	}
}

// Engines repeat a column comment on many derived filter, sort and aggregate
// inputs. Keep its best match without collapsing unrelated undocumented names.
func distinctMatches(matches []match) []match {
	type key struct{ field, description string }

	seen := make(map[key]bool)

	results := make([]match, 0, maxMatches)
	for _, m := range matches {
		if _, field, ok := strings.Cut(m.Name, "."); ok && m.Description != "" {
			k := key{field: field, description: m.Description}
			if seen[k] {
				continue
			}

			seen[k] = true
		}

		results = append(results, m)
		if len(results) == maxMatches {
			break
		}
	}

	return results
}

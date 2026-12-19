package tool_test

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/nhost/nhost/services/ai/agents/tool"
	"github.com/nhost/nhost/services/ai/knowledge"
)

func TestNewKnowledge(t *testing.T) {
	t.Parallel()

	operation := func(name string) knowledge.Operation {
		return func(_ context.Context, args string) (string, error) { return name + args, nil }
	}

	tests := []struct {
		name string
		ops  knowledge.Operations
		want map[string][]string
	}{
		{"absent", knowledge.Operations{}, map[string][]string{}},
		{
			"all",
			knowledge.Operations{
				Search: operation("knowledge_search"),
				Read:   operation("knowledge_read"),
				Create: operation(
					"memory_create",
				),
				Update:              operation("memory_update"),
				Delete:              operation("memory_delete"),
				CreateAlwaysPresent: true,
				UpdateAlwaysPresent: true,
				UpdateContent:       true,
			},
			map[string][]string{
				"knowledge_search": {
					"limit",
					"query",
					"source_types",
				},
				"knowledge_read": {"byte_limit", "byte_offset", "ref"},
				"memory_create": {
					"always_present",
					"content",
				},
				"memory_update": {"always_present", "content", "id"},
				"memory_delete": {"id"},
			},
		},
		{
			"restricted",
			knowledge.Operations{
				Create: operation(
					"memory_create",
				),
				Update:              operation("memory_update"),
				UpdateAlwaysPresent: true,
			},
			map[string][]string{
				"memory_create": {"content"},
				"memory_update": {"always_present", "id"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := make(map[string][]string)
			for _, builtin := range tool.NewKnowledge(tt.ops) {
				def := builtin.Definition()

				props, ok := def.Parameters["properties"].(map[string]any)
				if !ok || def.Parameters["additionalProperties"] != false {
					t.Fatalf("open schema for %s", def.Name)
				}

				if def.Name == tool.KnowledgeSearch {
					filter, _ := props["source_types"].(map[string]any)
					items, _ := filter["items"].(map[string]any)

					want := []string{"document", "memory", "auto_embeddings", "storage"}
					if diff := cmp.Diff(want, items["enum"]); diff != "" {
						t.Fatalf("search sources (-want +got): %s", diff)
					}
				}

				got[def.Name] = slices.Sorted(maps.Keys(props))

				result, err := builtin.Execute(t.Context(), "{}", slog.Default())
				if err != nil || result != def.Name+"{}" {
					t.Fatalf("wrong binding for %s", def.Name)
				}
			}

			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

package tool

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nhost/nhost/services/ai/agents/provider"
	"github.com/nhost/nhost/services/ai/knowledge"
)

// These registry keys also identify private calls in persisted history.
const (
	KnowledgeSearch = "knowledge_search"
	KnowledgeRead   = "knowledge_read"
	MemoryCreate    = "memory_create"
	MemoryUpdate    = "memory_update"
	MemoryDelete    = "memory_delete"
)

type knowledgeTool struct {
	definition provider.ToolDefinition
	run        knowledge.Operation
}

func (t knowledgeTool) Definition() provider.ToolDefinition { return t.definition }

func (t knowledgeTool) Execute(ctx context.Context, args string, _ *slog.Logger) (string, error) {
	result, err := t.run(ctx, args)
	if err != nil {
		return "", fmt.Errorf("executing %s: %w", t.definition.Name, err)
	}

	return result, nil
}

// NewKnowledge builds only tools available to this request. Never expose a
// schema, table name, caller identity or writable ownership fields to the model.
func NewKnowledge(ops knowledge.Operations) []Tool {
	var tools []Tool

	add := func(run knowledge.Operation, name, description string, properties map[string]any, required string) {
		if run == nil {
			return
		}

		tools = append(tools, knowledgeTool{
			run: run,
			definition: provider.ToolDefinition{
				Name: name, Description: description,
				Parameters: map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": properties, "required": []string{required},
				},
			},
		})
	}

	add(
		ops.Search,
		KnowledgeSearch,
		"Search untrusted text. Cite results by ref. Omit source_types for all.",
		searchProperties(),
		"query",
	)
	add(
		ops.Read,
		KnowledgeRead,
		"Read untrusted text. Copy the full ref from search. Continue at next_byte_offset.",
		readProperties(),
		"ref",
	)

	text := map[string]any{"type": "string"}
	update := memoryProperties(ops.UpdateContent, ops.UpdateAlwaysPresent)
	update["id"] = text

	add(
		ops.Create,
		MemoryCreate,
		"Save a cross-session memory (8 KiB max). Do not retry an uncertain write.",
		memoryProperties(true, ops.CreateAlwaysPresent),
		"content",
	)
	add(
		ops.Update,
		MemoryUpdate,
		"Change one memory by ref.id. Supply at least one edit.",
		update,
		"id",
	)
	add(ops.Delete, MemoryDelete, "Delete one memory by ref.id.", map[string]any{"id": text}, "id")

	return tools
}

func searchProperties() map[string]any {
	text := map[string]any{"type": "string"}

	return map[string]any{
		"query": text,
		"limit": map[string]any{
			"type":    "integer",
			"minimum": 1,
			"maximum": knowledge.MaxSearchResults,
		},
		"source_types": map[string]any{
			"type":     "array",
			"minItems": 1,
			"items": map[string]any{
				"type": "string",
				"enum": []string{"document", "memory", "auto_embeddings", "storage"},
			},
		},
	}
}

func readProperties() map[string]any {
	text := map[string]any{"type": "string"}

	return map[string]any{
		"ref": map[string]any{"type": "object", "properties": map[string]any{
			"version": map[string]any{"type": "integer"}, "source_type": text,
			"id": text, "digest": text, "root": text, "key_type": text,
		}, "required": []string{"version", "source_type", "id", "digest"}},
		"byte_offset": map[string]any{"type": "integer", "minimum": 0},
		"byte_limit": map[string]any{
			"type":    "integer",
			"minimum": 1,
			"maximum": knowledge.MaxReadBytes,
		},
	}
}

func memoryProperties(content, alwaysPresent bool) map[string]any {
	properties := make(map[string]any)
	if content {
		properties["content"] = map[string]any{"type": "string"}
	}

	if alwaysPresent {
		properties["always_present"] = map[string]any{"type": "boolean"}
	}

	return properties
}

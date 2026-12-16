ALTER TABLE ai.agents ADD COLUMN context_config jsonb NOT NULL DEFAULT '{}'::jsonb
  CHECK (context_config = '{}'::jsonb OR (
    jsonb_matches_schema('{
      "type": "object",
      "required": ["context_window"],
      "additionalProperties": false,
      "properties": {
        "context_window": {"type": "integer", "minimum": 1024, "maximum": 100000000},
        "reserve_tokens": {"type": "integer", "minimum": 1},
        "tool_results": {
          "type": "object", "additionalProperties": false,
          "properties": {
            "max_tokens": {"type": "integer", "minimum": 64, "maximum": 100000000},
            "prune_after_turns": {"type": "integer", "minimum": 1, "maximum": 2147483647}
          }
        },
        "recall": {
          "type": "object", "additionalProperties": false,
          "properties": {
            "enabled": {"type": "boolean"},
            "max_results": {"type": "integer", "minimum": 1, "maximum": 20},
            "max_tokens": {"type": "integer", "minimum": 64, "maximum": 16000}
          }
        }
      }
    }'::json, context_config)
    -- JSON Schema accepts 1024.0 as an integer, but Go cannot decode it into an int.
    AND GREATEST(
      scale((context_config->>'context_window')::numeric),
      scale((context_config->>'reserve_tokens')::numeric),
      scale((context_config#>>'{tool_results,max_tokens}')::numeric),
      scale((context_config#>>'{tool_results,prune_after_turns}')::numeric),
      scale((context_config#>>'{recall,max_results}')::numeric),
      scale((context_config#>>'{recall,max_tokens}')::numeric)
    ) = 0
    AND COALESCE((context_config->>'reserve_tokens')::numeric, 0) < (context_config->>'context_window')::numeric
  ));

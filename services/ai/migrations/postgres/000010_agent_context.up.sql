ALTER TABLE ai.agents ADD COLUMN context_config jsonb NOT NULL DEFAULT '{}'::jsonb
  CHECK (context_config = '{}'::jsonb OR (
    jsonb_matches_schema('{
      "type": "object",
      "required": ["context_window"],
      "properties": {
        "context_window": {"type": "integer", "minimum": 1024, "maximum": 100000000},
        "reserve_tokens": {"type": "integer", "minimum": 1},
        "tool_results": {
          "type": "object", "additionalProperties": false,
          "properties": {
            "max_tokens": {"type": "integer", "minimum": 64},
            "prune_after_turns": {"type": "integer", "minimum": 1}
          }
        }
      }
    }'::json, context_config)
    AND COALESCE((context_config->>'reserve_tokens')::numeric, 0) < (context_config->>'context_window')::numeric
  ));

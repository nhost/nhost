-- Older readers interpret a trailing assistant batch as executable. Pair it
-- with inert results before discarding the private arguments.
INSERT INTO ai.agent_messages (session_id, turn_id, role, tool_call_id, tool_name, status, content)
SELECT session_id, turn_id, 'tool', call->>'provider_id', call->>'name',
       CASE state->(call->>'public_id')->>'status'
         WHEN 'claimed' THEN 'interrupted'
         WHEN 'completed' THEN 'completed'
         WHEN 'failed' THEN 'failed'
         WHEN 'interrupted' THEN 'interrupted'
         WHEN 'skipped' THEN 'skipped'
         ELSE 'denied'
       END, '{"result":"result omitted"}'
FROM ai.agent_pending_approvals,
     LATERAL jsonb_array_elements(calls) WITH ORDINALITY AS batch(call, position)
ORDER BY session_id, position;

DROP TABLE ai.agent_pending_approvals;

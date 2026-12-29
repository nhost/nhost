import { turnActivity } from './turnActivity';

it('adds reported usage across requests, preserving zero and not double-counting reasoning', () => {
  const first = turnActivity(
    {},
    { type: 'usage', inputTokens: 10, outputTokens: 8, reasoningTokens: 3 },
  );
  const next = turnActivity(first, {
    type: 'usage',
    inputTokens: 0,
    outputTokens: 6,
    reasoningTokens: 2,
  });
  expect(next.usage).toEqual({
    inputTokens: 10,
    outputTokens: 14,
    reasoningTokens: 5,
  });
  expect(next.usage?.cacheReadTokens).toBeUndefined();
  expect(
    turnActivity({}, { type: 'usage', reasoningTokens: 0 }).usage
      ?.reasoningTokens,
  ).toBe(0);
});

it('pairs out-of-order results with the right invocation and keeps denials distinct', () => {
  const call = {
    type: 'tool_call' as const,
    toolCallID: 'a',
    name: 'graphql_query',
    input: { count: 3 },
  };
  const first = turnActivity({}, call);
  const second = turnActivity(first, { ...call, toolCallID: 'b' });
  const denied = turnActivity(second, {
    type: 'tool_denied',
    toolCallID: 'b',
    toolName: call.name,
    content: 'Not approved',
  });
  const final = turnActivity(denied, {
    type: 'tool_result',
    toolCallID: 'a',
    toolName: call.name,
    content: 'Done',
  });
  expect(final.tools).toMatchObject([
    {
      toolCallID: 'a',
      args: '{"count":3}',
      result: { type: 'tool_result', content: 'Done' },
    },
    { toolCallID: 'b', result: { type: 'tool_denied' } },
  ]);
  expect(first.tools?.[0].result).toBeUndefined();
});

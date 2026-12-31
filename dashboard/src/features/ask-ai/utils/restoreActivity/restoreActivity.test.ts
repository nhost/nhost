import {
  pendingCalls,
  restoreActivity,
  type StoredMessage,
} from './restoreActivity';

const first: StoredMessage = {
  id: 'a',
  role: 'user',
  turnID: 'first',
  content: 'First',
};
const request: StoredMessage = {
  id: '1',
  role: 'assistant',
  content: '',
  turnID: 'first',
};

it('aggregates calls, usage-only assistant rows and timing by turn, not by timestamp', () => {
  const activity = restoreActivity([
    first,
    {
      ...request,
      inputTokens: '16',
      outputTokens: 4,
      cacheReadTokens: 0,
      totalTokens: 20,
      timeToFirstTokenMs: 100,
      durationMs: 160,
      costUSD: '0.003',
    },
    { id: 'b', role: 'user', turnID: 'second', content: 'Second' },
    {
      ...request,
      id: '2',
      turnID: 'second',
      reasoningTokens: '8',
      timeToFirstTokenMs: 0,
      outputTokens: 10,
    },
    {
      ...request,
      id: '3',
      totalTokens: '12',
      inputTokens: 10,
      outputTokens: 2,
      timeToFirstTokenMs: 80,
      durationMs: '170',
      costUSD: '0.007',
    },
    { ...request, id: '4', turnID: 'unknown', inputTokens: 5000 },
  ]);
  expect(activity.get('a')).toMatchObject({
    usage: {
      inputTokens: 26,
      outputTokens: 6,
      totalTokens: 32,
      cacheReadTokens: 0,
      costUSD: 0.01,
    },
    elapsedMs: 100,
    durationMs: 330,
  });
  expect(activity.get('b')).toMatchObject({
    elapsedMs: 0,
    usage: { reasoningTokens: 8, outputTokens: 10 },
  });
  expect(activity.get('b')?.usage?.inputTokens).toBeUndefined();
});

it('matches repeated tool IDs within each legacy question and skips empty turns', () => {
  const user = { ...first, turnID: null };
  const tool: StoredMessage = {
    id: 't',
    role: 'tool',
    content: 'first result',
    toolName: 'read',
    toolCallID: '1',
    status: 'completed',
  };
  const activity = restoreActivity([
    user,
    tool,
    { ...user, id: 'b' },
    { ...tool, id: 't2', content: 'second result', status: 'failed' },
    { ...user, id: 'c' },
    { ...request, inputTokens: null, toolCalls: null },
  ]);
  expect(activity.get('a')?.tools?.[0].result?.content).toBe('first result');
  expect(activity.get('b')?.tools?.[0].result).toMatchObject({
    status: 'failed',
    content: 'second result',
  });
  expect(activity.has('c')).toBe(false);
});

it('only offers a complete, unresolved batch at the end of replayable history', () => {
  const call = { id: 'one', name: 'graphql_mutation', arguments: '{}' };
  const pending = { ...request, toolCalls: [call] };
  const usage = { ...request, id: 'usage', inputTokens: 10, toolCalls: [] };
  const result: StoredMessage = {
    id: 't',
    role: 'tool',
    toolCallID: 'one',
    content: 'Done',
  };
  expect(pendingCalls([first, pending, usage])).toEqual([
    {
      id: 'one',
      name: 'graphql_mutation',
      input: '{}',
      rawArguments: '{}',
      requiresApproval: true,
    },
  ]);
  expect(pendingCalls([first, pending, result, usage])).toEqual([]);
  expect(
    pendingCalls([first, pending, { ...request, content: 'Done' }]),
  ).toEqual([]);
  expect(
    pendingCalls([first, { ...request, toolCalls: [call, call] }]),
  ).toEqual([]);
  expect(
    pendingCalls([first, { ...request, toolCalls: [call, { id: 'bad' }] }]),
  ).toEqual([]);
});

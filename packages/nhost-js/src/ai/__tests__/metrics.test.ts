import { beforeEach, expect, jest, test } from '@jest/globals';
import { FetchError } from '../../fetch';
import { createClient } from '../../index';

const mockFetch = jest.fn<typeof globalThis.fetch>();
globalThis.fetch = mockFetch;

beforeEach(() => {
  mockFetch.mockReset();
});

const client = createClient({
  graphqlUrl: 'https://graphql.example.com/v1/graphql',
  aiUrl: 'https://ai.example.com/v1',
});
const session = client.ai.agentSession('session-id');
const snapshot = {
  context_window: 4096,
  reserved_output_tokens: 512,
  estimated_input_tokens: 3584,
  available_tokens: 0,
};

function reply(data: unknown) {
  mockFetch.mockResolvedValueOnce(Response.json({ data }));
}

function request(index = 0) {
  return JSON.parse(String(mockFetch.mock.calls[index]?.[1]?.body)) as {
    query: string;
    variables: Record<string, unknown>;
  };
}

test('reads only the latest estimate with the caller’s GraphQL options', async () => {
  reply({ aiAgentMessages: [snapshot] });
  const signal = new AbortController().signal;
  const headers = { 'x-hasura-role': 'reader' };
  await expect(session.getContextUsage({ signal, headers })).resolves.toEqual({
    type: 'context_usage',
    contextWindow: 4096,
    reservedOutputTokens: 512,
    estimatedInputTokens: 3584,
    availableTokens: 0,
  });

  expect(mockFetch.mock.calls[0]?.[0]).toBe(client.graphql.url);
  const init = mockFetch.mock.calls[0]?.[1];
  expect(init?.signal).toBe(signal);
  expect(new Headers(init?.headers).get('x-hasura-role')).toBe('reader');
  const { query, variables } = request();
  expect(variables).toEqual({ sessionID: session.id });
  expect(query).toContain('role: { _eq: "assistant" }');
  expect(query).toContain('order_by: [{ createdAt: desc }, { seq: desc }]');
  expect(query).toContain('limit: 1');
  expect(query).not.toMatch(
    /_is_null|inputTokens|contextConfig|contextCompaction|toolCalls|content/,
  );
});

test('missing estimates stay unknown without falling back to an older request', async () => {
  reply({ aiAgentMessages: [] });
  reply({ aiAgentMessages: [{ ...snapshot, context_window: null }, snapshot] });
  await expect(session.getContextUsage()).resolves.toBeNull();
  await expect(session.getContextUsage()).resolves.toBeNull();
});

test('new and resumed sessions only request metrics on demand', async () => {
  reply({ insertAiAgentSession: { id: 'new' } });
  reply({
    aiAgentSession: { id: 'saved', agentID: 'agent', agentMessages: [] },
  });
  const created = await client.ai.newAgentSession({ agentID: 'agent' });
  const resumed = await client.ai.resumeSession({ sessionID: 'saved' });
  expect(mockFetch).toHaveBeenCalledTimes(2);
  expect(request(1).query).not.toMatch(/contextWindow|costUSD|inputTokens/);
  reply({ aiAgentMessages: [snapshot] });
  reply({ aiAgentMessages: [] });
  expect((await created.getContextUsage())?.availableTokens).toBe(0);
  expect(await resumed.getContextUsage()).toBeNull();
  expect(request(2).variables).toEqual({ sessionID: 'new' });
  expect(request(3).variables).toEqual({ sessionID: 'saved' });
  expect(resumed.history).toEqual([]);
});

const aggregate = {
  count: 3,
  inputTokens: 3,
  outputTokens: 2,
  totalTokens: 2,
  cacheReadTokens: 1,
  cacheWriteTokens: 0,
  reasoningTokens: 0,
  costReports: 1,
  sum: {
    inputTokens: '321',
    outputTokens: 12,
    totalTokens: 200,
    cacheReadTokens: '0',
    cacheWriteTokens: null,
    reasoningTokens: null,
    costUSD: '0.123456789123456789',
  },
};

test('sums saved reports only, preserving partial coverage, zeroes and exact decimal cost', async () => {
  const data = { requests: { aggregate }, tools: { aggregate: { count: 2 } } };
  const raw = JSON.stringify({ data }).replace(
    '"0.123456789123456789"',
    '0.123456789123456789',
  );
  mockFetch.mockResolvedValueOnce(new Response(raw));
  await expect(session.getUsageSummary()).resolves.toEqual({
    requests: 3,
    toolCalls: 2,
    inputTokens: { total: 321, reported: 3 },
    outputTokens: { total: 12, reported: 2 },
    totalTokens: { total: 200, reported: 2 },
    cacheReadTokens: { total: 0, reported: 1 },
    cacheWriteTokens: { total: null, reported: 0 },
    reasoningTokens: { total: null, reported: 0 },
    costUSD: { total: '0.123456789123456789', reported: 1 },
  });
  const { query, variables } = request();
  expect(variables).toEqual({ sessionID: session.id });
  expect(query.match(/aiAgentMessageAggregate/g)).toHaveLength(2);
  expect(query.match(/turnID: \{ _is_null: false \}/g)).toHaveLength(2);
  expect(query).toContain('count(columns: [costUSD])');
  expect(query).not.toMatch(
    /content|usageDetails|toolCalls|providerResponseID/,
  );
});

const step = {
  ...snapshot,
  ...aggregate.sum,
  id: 'request',
  seq: '9007199254740993',
  role: 'assistant',
  turnID: 'turn',
  createdAt: '2026-01-01T00:00:00Z',
  status: 'interrupted',
  provider: 'instance',
  model: 'model',
  toolName: null,
  stopReason: null,
  durationMs: '11',
  timeToFirstTokenMs: null,
  contextCompaction: {
    strategy: 'vcc',
    estimated_tokens_before: 4000,
    estimated_tokens_after: 3584,
    messages_compacted: 10,
    messages_retained: 2,
    duration_ms: 0,
  },
};

test('pages individual steps with a lossless tie-breaker and no private fields', async () => {
  const tool = {
    ...step,
    id: 'tool',
    role: 'tool',
    seq: '9007199254740992',
    toolName: 'lookup',
    context_window: null,
    contextCompaction: null,
    inputTokens: null,
    outputTokens: null,
    totalTokens: null,
    cacheReadTokens: null,
    costUSD: null,
    status: 'denied',
    durationMs: null,
  };
  reply({ aiAgentMessages: [step, tool] });
  reply({ aiAgentMessages: [tool] });
  const first = await session.getTurnMetrics({ limit: 1 });
  expect(first.steps).toHaveLength(1);
  expect(first.steps[0]).toMatchObject({
    turnID: 'turn',
    status: 'interrupted',
    durationMs: 11,
    usage: {
      type: 'usage',
      inputTokens: 321,
      cacheReadTokens: 0,
      costUSD: '0.123456789123456789',
    },
    context: { type: 'context_usage', availableTokens: 0 },
    compaction: { type: 'context_compacted', messagesCompacted: 10 },
  });
  expect(request().query).not.toMatch(
    /content|usageDetails|toolCalls|providerResponseID|summary/,
  );
  expect(first.nextCursor).toEqual({
    createdAt: step.createdAt,
    seq: step.seq,
  });
  const second = await session.getTurnMetrics({
    limit: 1,
    before: first.nextCursor ?? undefined,
  });
  expect(request(1).variables).toEqual({
    sessionID: session.id,
    limit: 2,
    before: {
      _or: [
        { createdAt: { _lt: step.createdAt } },
        { createdAt: { _eq: step.createdAt }, seq: { _lt: step.seq } },
      ],
    },
  });
  expect(second.nextCursor).toBeNull();
  expect(second.steps[0]).toMatchObject({
    turnID: 'turn',
    role: 'tool',
    status: 'denied',
    context: null,
    compaction: null,
    usage: null,
  });
});

test('rejects invalid limits before fetching and refuses unsafe token counts', async () => {
  for (const limit of [0, 1.5, 101]) {
    await expect(session.getTurnMetrics({ limit })).rejects.toThrow(RangeError);
  }
  expect(mockFetch).not.toHaveBeenCalled();
  reply({ aiAgentMessages: [{ ...step, inputTokens: '9007199254740993' }] });
  await expect(session.getTurnMetrics()).rejects.toThrow(RangeError);
});

test('does not turn denied or missing GraphQL data into zero usage', async () => {
  mockFetch.mockResolvedValueOnce(
    Response.json({ errors: [{ message: 'not allowed' }] }),
  );
  mockFetch.mockResolvedValueOnce(Response.json({ data: null }));
  await expect(session.getUsageSummary()).rejects.toThrow(FetchError);
  await expect(session.getContextUsage()).rejects.toThrow(FetchError);
});

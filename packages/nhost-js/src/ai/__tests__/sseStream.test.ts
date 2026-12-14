import { beforeEach, describe, expect, jest, test } from '@jest/globals';
import { createClient, withAdminSession } from '../../index';
import type { AgentEvent, ApprovalRequiredEvent } from '../index';

const mockFetch = jest.fn<typeof globalThis.fetch>();
globalThis.fetch = mockFetch;

function rawSSEResponse(body: BodyInit | null): Response {
  return new Response(body, {
    status: 200,
    headers: { 'Content-Type': 'text/event-stream' },
  });
}

function requestOptions(callIndex: number): RequestInit {
  const call = mockFetch.mock.calls[callIndex] as [string, RequestInit];
  return call[1];
}

function parseRequestBody(callIndex: number): unknown {
  const body = requestOptions(callIndex).body;
  if (typeof body !== 'string') {
    throw new Error(`Request ${callIndex} does not have a string body`);
  }

  try {
    return JSON.parse(body);
  } catch (error: unknown) {
    throw new Error(`Request ${callIndex} body is not JSON`, { cause: error });
  }
}

function approvalFrame(
  toolCalls: Array<{
    id: string;
    name: string;
    arguments?: string;
    requires_approval: boolean;
  }>,
): string {
  const calls = toolCalls.map((call) => ({ arguments: '{}', ...call }));
  return `event: tool_approval_required\ndata: ${JSON.stringify({ tool_calls: calls })}\n\n`;
}

function approvalResponse(
  toolCalls: Parameters<typeof approvalFrame>[0],
): Response {
  return rawSSEResponse(approvalFrame(toolCalls));
}

async function collectEvents(
  stream: AsyncIterable<AgentEvent>,
): Promise<AgentEvent[]> {
  const events: AgentEvent[] = [];
  for await (const event of stream) {
    events.push(event);
  }
  return events;
}

function makeSession() {
  return createClient({ aiUrl: 'https://ai.example.com/v1' }).ai.agentSession(
    'session-fixed',
    'agent-fixed',
  );
}

beforeEach(() => {
  mockFetch.mockReset();
});

describe('AI service SSE protocol', () => {
  test('does not send a message until the iterator is advanced', async () => {
    mockFetch.mockResolvedValueOnce(rawSSEResponse('event: done\ndata:\n\n'));

    const stream = makeSession().sendMessage('hi');
    const iterator = stream[Symbol.asyncIterator]();
    expect(mockFetch).not.toHaveBeenCalled();

    await expect(iterator.next()).resolves.toEqual({
      value: { type: 'done' },
      done: false,
    });
    expect(mockFetch).toHaveBeenCalledTimes(1);
    await expect(iterator.next()).resolves.toMatchObject({ done: true });
  });

  test('joins multiline data and accepts LF, CRLF, and bare CR framing', async () => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(
        rawSSEResponse(
          [
            'event: content_delta\n',
            'data: line one\n',
            'data: line two\n\n',
            'event: content_delta\r\n',
            'data: crlf\r\n\r\n',
            'event: content_delta\r',
            'data: bare-cr\r\r',
          ].join(''),
        ),
      ),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).resolves.toEqual([
      { type: 'content_delta', content: 'line one\nline two' },
      { type: 'content_delta', content: 'crlf' },
      { type: 'content_delta', content: 'bare-cr' },
    ]);
  });

  test('decodes UTF-8 and framing split across arbitrary response chunks', async () => {
    const encoded = new TextEncoder().encode(
      'event: content_delta\r\ndata: hello 🙂\r\n\r\n',
    );
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (let index = 0; index < encoded.length; index += 1) {
          controller.enqueue(encoded.slice(index, index + 1));
        }
        controller.close();
      },
    });
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(rawSSEResponse(body)),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).resolves.toEqual([{ type: 'content_delta', content: 'hello 🙂' }]);
  });

  test('preserves content chunks that happen to be valid JSON', async () => {
    const chunks = ['true', 'null', '123', '"quoted"', '{"key":"value"}'];
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(
        rawSSEResponse(
          chunks
            .map((data) => `event: content_delta\ndata: ${data}\n\n`)
            .join(''),
        ),
      ),
    );

    const events = await collectEvents(makeSession().sendMessage('hi'));
    expect(events).toEqual(
      chunks.map((content) => ({ type: 'content_delta', content })),
    );
  });

  test('reports context and provider usage for each model request around a recall call', async () => {
    mockFetch.mockResolvedValueOnce(
      rawSSEResponse(
        [
          'event: context_compacted\ndata: {"strategy":"vcc","estimated_tokens_before":103420,"estimated_tokens_after":24120,"messages_compacted":87,"messages_retained":12,"duration_ms":0}\n\n',
          'event: context_usage\ndata: {"context_window":128000,"estimated_input_tokens":24120,"reserved_output_tokens":16000,"available_tokens":87880}\n\n',
          'event: tool_call\ndata: {"id":"tc-1","name":"recall","arguments":"{\\"query\\":\\"invoice\\"}"}\n\n',
          'event: usage\ndata: {"input_tokens":24300,"output_tokens":85,"total_tokens":24385,"cache_read_tokens":800,"cache_write_tokens":0,"reasoning_tokens":5,"cost_usd":"0.0040000000000000001","usage_details":{},"response_id":"private"}\n\n',
          'event: tool_result\ndata: {"tool_call_id":"tc-1","tool_name":"recall","content":"invoice 42"}\n\n',
          'event: context_usage\ndata: {"context_window":128000,"estimated_input_tokens":24500,"reserved_output_tokens":16000,"available_tokens":87500}\n\n',
          'event: content_delta\ndata: Invoice 42\n\n',
          'event: usage\ndata: {"output_tokens":3}\n\n',
          'event: done\ndata:\n\n',
        ].join(''),
      ),
    );

    await expect(
      collectEvents(makeSession().sendMessage('Which invoice?')),
    ).resolves.toStrictEqual([
      {
        type: 'context_compacted',
        strategy: 'vcc',
        estimatedTokensBefore: 103420,
        estimatedTokensAfter: 24120,
        messagesCompacted: 87,
        messagesRetained: 12,
        durationMs: 0,
      },
      {
        type: 'context_usage',
        contextWindow: 128000,
        estimatedInputTokens: 24120,
        reservedOutputTokens: 16000,
        availableTokens: 87880,
      },
      {
        type: 'tool_call',
        toolCallID: 'tc-1',
        name: 'recall',
        input: { query: 'invoice' },
        rawArguments: '{"query":"invoice"}',
      },
      {
        type: 'usage',
        inputTokens: 24300,
        outputTokens: 85,
        totalTokens: 24385,
        cacheReadTokens: 800,
        cacheWriteTokens: 0,
        reasoningTokens: 5,
        costUSD: '0.0040000000000000001',
      },
      {
        type: 'tool_result',
        toolCallID: 'tc-1',
        toolName: 'recall',
        content: 'invoice 42',
      },
      {
        type: 'context_usage',
        contextWindow: 128000,
        estimatedInputTokens: 24500,
        reservedOutputTokens: 16000,
        availableTokens: 87500,
      },
      { type: 'content_delta', content: 'Invoice 42' },
      { type: 'usage', outputTokens: 3 },
      { type: 'done' },
    ] satisfies AgentEvent[]);
  });

  test('ignores malformed metrics without hiding stream errors', async () => {
    mockFetch.mockResolvedValueOnce(
      rawSSEResponse(
        [
          'event: context_usage\ndata: {"context_window":128000}\n\n',
          'event: context_compacted\ndata: {"strategy":"vcc","estimated_tokens_before":3000,"estimated_tokens_after":500,"messages_compacted":-1,"messages_retained":2,"duration_ms":1}\n\n',
          'event: usage\ndata: {"cost_usd":0.01,"input_tokens":"2","output_tokens":0.5,"total_tokens":9007199254740992}\n\n',
          'event: usage\ndata: {"cost_usd":"1e-6","input_tokens":null}\n\n',
          'event: error\ndata: context budget exceeded\n\n',
        ].join(''),
      ),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).resolves.toStrictEqual([
      { type: 'usage', costUSD: '1e-6' },
      { type: 'error', error: 'context budget exceeded' },
    ]);
  });

  test('maps tool, stop, error, and completion events', async () => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(
        rawSSEResponse(
          [
            'event: tool_use_start\ndata: web_search\n\n',
            'event: tool_call\ndata: {"id":"tc-1","name":"web_search","arguments":"{\\"q\\":\\"nhost\\"}"}\n\n',
            'event: tool_result\ndata: {"role":"tool","content":"found","tool_call_id":"tc-1","tool_name":"web_search"}\n\n',
            'event: tool_denied\ndata: {"role":"tool","content":"Tool call denied by user","tool_call_id":"tc-2","tool_name":"web_fetch"}\n\n',
            'event: stop_reason\ndata: {"reason":"max_tokens"}\n\n',
            'event: error\ndata: max iterations exceeded\n\n',
            'event: done\ndata: \n\n',
          ].join(''),
        ),
      ),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).resolves.toEqual([
      { type: 'tool_use_start', name: 'web_search' },
      {
        type: 'tool_call',
        toolCallID: 'tc-1',
        name: 'web_search',
        input: { q: 'nhost' },
        rawArguments: '{"q":"nhost"}',
      },
      {
        type: 'tool_result',
        toolCallID: 'tc-1',
        toolName: 'web_search',
        content: 'found',
      },
      {
        type: 'tool_denied',
        toolCallID: 'tc-2',
        toolName: 'web_fetch',
        content: 'Tool call denied by user',
      },
      { type: 'stop_reason', reason: 'max_tokens' },
      { type: 'error', error: 'max iterations exceeded' },
      { type: 'done' },
    ]);
  });

  test.each(['', 'event: done\ndata:', 'event: done\ndata: \n'])(
    'does not report completion without a complete done frame (%j)',
    async (tail) => {
      mockFetch.mockResolvedValueOnce(
        rawSSEResponse(`event: content_delta\ndata: partial\n\n${tail}`),
      );
      await expect(
        collectEvents(makeSession().sendMessage('hi')),
      ).resolves.toEqual([{ type: 'content_delta', content: 'partial' }]);
    },
  );

  test('yields done immediately but drains the response before the iterator ends', async () => {
    const { readable, writable } = new TransformStream<Uint8Array>();
    const writer = writable.getWriter();
    const encoder = new TextEncoder();
    mockFetch.mockResolvedValueOnce(rawSSEResponse(readable));
    const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();

    const writeDone = writer.write(encoder.encode('event: done\ndata:\n\n'));
    await expect(iterator.next()).resolves.toEqual({
      value: { type: 'done' },
      done: false,
    });
    await writeDone;

    const end = iterator.next();
    await expect(
      writer.write(encoder.encode('event: content_delta\ndata: late\n\n')),
    ).resolves.toBeUndefined();
    expect(readable.locked).toBe(true);
    await writer.close();

    await expect(end).resolves.toEqual({ value: undefined, done: true });
    expect(readable.locked).toBe(false);
  });

  test.each([false, true])(
    'propagates a read error only before confirmed completion (done: %s)',
    async (confirmed) => {
      const { readable, writable } = new TransformStream<Uint8Array>();
      const writer = writable.getWriter();
      mockFetch.mockResolvedValueOnce(rawSSEResponse(readable));
      const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();

      if (confirmed) {
        const writeDone = writer.write(
          new TextEncoder().encode('event: done\ndata:\n\n'),
        );
        await expect(iterator.next()).resolves.toEqual({
          value: { type: 'done' },
          done: false,
        });
        await writeDone;
      }

      const failure = new Error('connection lost');
      const end = iterator.next();
      const outcome = confirmed
        ? expect(end).resolves.toEqual({ value: undefined, done: true })
        : expect(end).rejects.toBe(failure);
      await Promise.all([outcome, writer.abort(failure)]);
      expect(readable.locked).toBe(false);
    },
  );

  test('does not expose approval methods before the service releases the session lock', async () => {
    const waitingForEOF = Promise.withResolvers<void>();
    const releaseLock = Promise.withResolvers<void>();
    const frame = approvalFrame([
      { id: 'tc-1', name: 'review', requires_approval: true },
    ]);
    const body = new ReadableStream<Uint8Array>(
      {
        start(controller) {
          controller.enqueue(new TextEncoder().encode(frame));
        },
        async pull(controller) {
          waitingForEOF.resolve();
          await releaseLock.promise;
          controller.close();
        },
      },
      { highWaterMark: 0 },
    );
    mockFetch
      .mockResolvedValueOnce(rawSSEResponse(body))
      .mockImplementationOnce(async () => {
        expect(body.locked).toBe(false);
        return rawSSEResponse('event: done\ndata:\n\n');
      });

    const stream = makeSession().sendMessage('hi');
    const approving = (async () => {
      const types: AgentEvent['type'][] = [];
      for await (const event of stream) {
        types.push(event.type);
        if (event.type === 'approval_required') {
          await event.approveAll();
        }
      }
      return types;
    })();

    await Promise.race([waitingForEOF.promise, approving]);
    expect(mockFetch).toHaveBeenCalledTimes(1);
    releaseLock.resolve();
    await expect(approving).resolves.toEqual(['approval_required', 'done']);
    expect(mockFetch).toHaveBeenCalledTimes(2);
  });

  test('ignores a truncated approval frame even when its JSON is complete', async () => {
    const frame = approvalFrame([
      { id: 'tc-1', name: 'review', requires_approval: true },
    ]);
    mockFetch.mockResolvedValueOnce(rawSSEResponse(frame.slice(0, -1)));

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).resolves.toEqual([]);
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });

  test.each([
    '{',
    '{"tool_calls":[]}',
    '{"tool_calls":[{"id":"tc-1","name":"review"}]}',
  ])('rejects malformed approval batches (%s)', async (data) => {
    mockFetch.mockResolvedValueOnce(
      rawSSEResponse(`event: tool_approval_required\ndata: ${data}\n\n`),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).rejects.toThrow('Invalid tool approval payload');
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });

  test.each(['advance', 'return'] as const)(
    'rejects late decisions after the consumer chooses to %s without approving',
    async (action) => {
      mockFetch.mockResolvedValueOnce(
        approvalResponse([
          { id: 'tc-1', name: 'review', requires_approval: true },
        ]),
      );
      const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();
      const first = await iterator.next();
      const approval = first.value as ApprovalRequiredEvent;
      if (action === 'advance') {
        await expect(iterator.next()).resolves.toMatchObject({ done: true });
      } else {
        await iterator.return?.();
      }

      await expect(approval.approveAll()).rejects.toThrow(
        'use resumeToolDecisions',
      );
      expect(mockFetch).toHaveBeenCalledTimes(1);
    },
  );

  test('preserves approval metadata and continues on the same iterator', async () => {
    mockFetch
      .mockImplementationOnce(() =>
        Promise.resolve(
          approvalResponse([
            {
              id: 'tc-1',
              name: 'web_search',
              arguments: '{"q":"nhost"}',
              requires_approval: true,
            },
            {
              id: 'tc-2',
              name: 'web_fetch',
              arguments: '{"url":"https://nhost.io"}',
              requires_approval: false,
            },
          ]),
        ),
      )
      .mockImplementationOnce(() =>
        Promise.resolve(
          rawSSEResponse(
            'event: context_usage\ndata: {"context_window":4096,"estimated_input_tokens":3584,"reserved_output_tokens":512,"available_tokens":0}\n\n' +
              'event: content_delta\ndata: continued\n\nevent: usage\ndata: {"input_tokens":3584}\n\nevent: done\ndata: \n\n',
          ),
        ),
      );

    const headers = new Headers({ Authorization: 'Bearer token' });
    const events: AgentEvent[] = [];
    for await (const event of makeSession().sendMessage('hi', { headers })) {
      events.push(event);
      if (event.type === 'approval_required') {
        expect(event.toolCalls).toEqual([
          {
            id: 'tc-1',
            name: 'web_search',
            input: { q: 'nhost' },
            rawArguments: '{"q":"nhost"}',
            requiresApproval: true,
          },
          {
            id: 'tc-2',
            name: 'web_fetch',
            input: { url: 'https://nhost.io' },
            rawArguments: '{"url":"https://nhost.io"}',
            requiresApproval: false,
          },
        ]);
        await event.approve(['tc-1']);
      }
    }

    expect(events.map(({ type }) => type)).toEqual([
      'approval_required',
      'context_usage',
      'content_delta',
      'usage',
      'done',
    ]);
    expect(parseRequestBody(1)).toEqual({
      decisions: [
        { tool_call_id: 'tc-1', approved: true },
        { tool_call_id: 'tc-2', approved: false },
      ],
    });
    for (let index = 0; index < mockFetch.mock.calls.length; index += 1) {
      expect(
        new Headers(requestOptions(index).headers).get('Authorization'),
      ).toBe('Bearer token');
    }
  });

  test.each([
    {
      name: 'plain object',
      headers: { Authorization: 'Bearer object' } as HeadersInit,
      expected: 'Bearer object',
    },
    {
      name: 'Headers instance',
      headers: new Headers({ Authorization: 'Bearer headers' }),
      expected: 'Bearer headers',
    },
    {
      name: 'tuple array',
      headers: [['Authorization', 'Bearer tuples']] as HeadersInit,
      expected: 'Bearer tuples',
    },
  ])('preserves $name request headers', async ({ headers, expected }) => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(rawSSEResponse('event: done\ndata: \n\n')),
    );

    await collectEvents(makeSession().sendMessage('hi', { headers }));

    const sentHeaders = new Headers(requestOptions(0).headers);
    expect(sentHeaders.get('Authorization')).toBe(expected);
    expect(sentHeaders.get('Content-Type')).toBe('application/json');
    expect(sentHeaders.get('Accept')).toBe('text/event-stream');
  });

  test('applies admin middleware to AI requests', async () => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(rawSSEResponse('event: done\ndata: \n\n')),
    );
    const adminSecret = crypto.randomUUID();
    const session = createClient({
      configure: [
        withAdminSession({
          adminSecret,
          role: 'user',
          sessionVariables: {
            'user-id': '2e0e9147-c1f0-4d7e-bb18-f2eb4b9c9810',
          },
        }),
      ],
    }).ai.agentSession('admin-session');

    await collectEvents(session.sendMessage('hi'));

    const sentHeaders = new Headers(requestOptions(0).headers);
    expect(sentHeaders.get('x-hasura-admin-secret')).toBe(adminSecret);
    expect(sentHeaders.get('x-hasura-role')).toBe('user');
    expect(sentHeaders.get('x-hasura-user-id')).toBe(
      '2e0e9147-c1f0-4d7e-bb18-f2eb4b9c9810',
    );
  });

  test.each(['https://ai.example.com/v1', 'https://ai.example.com/v1/'])(
    'uses the custom AI service URL %s',
    async (aiUrl) => {
      mockFetch.mockImplementationOnce(() =>
        Promise.resolve(rawSSEResponse('event: done\ndata: \n\n')),
      );
      const session = createClient({
        aiUrl,
      }).ai.agentSession('custom-session');

      await collectEvents(session.sendMessage('hi'));

      expect(mockFetch.mock.calls[0]?.[0]).toBe(
        'https://ai.example.com/v1/agents/sessions/custom-session/messages',
      );
    },
  );

  test('rejects a successful HTTP response that is not an event stream', async () => {
    const cancel = jest.fn<() => void>();
    mockFetch.mockResolvedValueOnce(
      new Response(new ReadableStream({ cancel }), {
        status: 200,
        headers: { 'Content-Type': 'text/html' },
      }),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).rejects.toMatchObject({
      status: 200,
      message: 'Expected a text/event-stream response from the AI service',
    });
    expect(cancel).toHaveBeenCalledTimes(1);
  });

  test('throws FetchError for a pre-stream JSON response', async () => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'session is busy' }), {
          status: 409,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );

    await expect(
      collectEvents(makeSession().sendMessage('hi')),
    ).rejects.toMatchObject({
      status: 409,
      body: { error: 'session is busy' },
      message: 'session is busy',
    });
  });

  test('rejects an approval HTTP error immediately and allows retry', async () => {
    mockFetch
      .mockImplementationOnce(() =>
        Promise.resolve(
          approvalResponse([
            {
              id: 'tc-1',
              name: 'web_search',
              requires_approval: true,
            },
          ]),
        ),
      )
      .mockImplementationOnce(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'session is busy' }), {
            status: 409,
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      )
      .mockImplementationOnce(() =>
        Promise.resolve(rawSSEResponse('event: done\ndata: \n\n')),
      );

    const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();
    const first = await iterator.next();
    const approval = first.value as ApprovalRequiredEvent;

    await expect(approval.approveAll()).rejects.toMatchObject({
      status: 409,
      message: 'session is busy',
    });
    await approval.approveAll();
    await expect(iterator.next()).resolves.toEqual({
      value: { type: 'done' },
      done: false,
    });
    await expect(iterator.next()).resolves.toMatchObject({ done: true });
    expect(mockFetch).toHaveBeenCalledTimes(3);
  });

  test('cancels an approval continuation when iteration closes', async () => {
    const cancel = jest.fn<() => void>();
    const continuationBody = new ReadableStream<Uint8Array>({ cancel });
    mockFetch
      .mockImplementationOnce(() =>
        Promise.resolve(
          approvalResponse([
            {
              id: 'tc-1',
              name: 'web_search',
              requires_approval: true,
            },
          ]),
        ),
      )
      .mockImplementationOnce(() =>
        Promise.resolve(rawSSEResponse(continuationBody)),
      );

    const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();
    const first = await iterator.next();
    await (first.value as ApprovalRequiredEvent).approveAll();
    await iterator.return?.();

    expect(cancel).toHaveBeenCalledTimes(1);
    expect(continuationBody.locked).toBe(false);
  });

  test('rejects unknown or duplicate selected tool call IDs', async () => {
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(
        approvalResponse([
          { id: 'tc-1', name: 'one', requires_approval: true },
          { id: 'tc-2', name: 'two', requires_approval: true },
        ]),
      ),
    );

    const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();
    const first = await iterator.next();
    const approval = first.value as ApprovalRequiredEvent;

    await expect(approval.approve(['missing'])).rejects.toThrow(
      'must be unique and belong to the approval request',
    );
    await expect(approval.deny(['missing'])).rejects.toThrow(
      'must be unique and belong to the approval request',
    );
    await expect(approval.approve(['tc-1', 'tc-1'])).rejects.toThrow(
      'must be unique and belong to the approval request',
    );
    expect(mockFetch).toHaveBeenCalledTimes(1);
    await iterator.return?.();
  });

  test('requires one decision per pending call and accepts decisions once', async () => {
    mockFetch
      .mockImplementationOnce(() =>
        Promise.resolve(
          approvalResponse([
            { id: 'tc-1', name: 'one', requires_approval: true },
            { id: 'tc-2', name: 'two', requires_approval: true },
          ]),
        ),
      )
      .mockImplementationOnce(() =>
        Promise.resolve(rawSSEResponse('event: done\ndata: \n\n')),
      );

    const iterator = makeSession().sendMessage('hi')[Symbol.asyncIterator]();
    const first = await iterator.next();
    const approval = first.value as ApprovalRequiredEvent;

    await expect(
      approval.respond([{ toolCallID: 'tc-1', approved: true }]),
    ).rejects.toThrow('every pending tool call exactly once');
    await approval.approveAll();
    await expect(approval.denyAll()).rejects.toThrow('already been submitted');
    await iterator.return?.();
  });

  test('cancels and unlocks a response when iteration stops early', async () => {
    const cancel = jest.fn<() => void>();
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          new TextEncoder().encode('event: content_delta\ndata: first\n\n'),
        );
      },
      cancel,
    });
    mockFetch.mockImplementationOnce(() =>
      Promise.resolve(rawSSEResponse(body)),
    );

    for await (const event of makeSession().sendMessage('hi')) {
      expect(event).toEqual({ type: 'content_delta', content: 'first' });
      break;
    }

    expect(cancel).toHaveBeenCalledTimes(1);
    expect(body.locked).toBe(false);
  });

  test('resumes saved approvals directly and can review a subsequent batch', async () => {
    mockFetch
      .mockResolvedValueOnce(
        approvalResponse([
          { id: 'tc-2', name: 'review', requires_approval: true },
        ]),
      )
      .mockResolvedValueOnce(rawSSEResponse('event: done\ndata:\n\n'));

    const stream = makeSession().resumeToolDecisions(
      [{ toolCallID: 'tc-1', approved: false }],
      { headers: { Authorization: 'Bearer refreshed-token' } },
    );
    expect(mockFetch).not.toHaveBeenCalled();

    const types: AgentEvent['type'][] = [];
    for await (const event of stream) {
      types.push(event.type);
      if (event.type === 'approval_required') await event.approveAll();
    }

    expect(types).toEqual(['approval_required', 'done']);
    expect(mockFetch).toHaveBeenCalledTimes(2);
    expect(parseRequestBody(0)).toEqual({
      decisions: [{ tool_call_id: 'tc-1', approved: false }],
    });
    expect(parseRequestBody(1)).toEqual({
      decisions: [{ tool_call_id: 'tc-2', approved: true }],
    });
    for (const [url, options] of mockFetch.mock.calls) {
      expect(url).toBe(
        'https://ai.example.com/v1/agents/sessions/session-fixed/approve-tools',
      );
      expect(options?.method).toBe('POST');
      expect(new Headers(options?.headers).get('Authorization')).toBe(
        'Bearer refreshed-token',
      );
    }
  });

  test('rejects duplicate saved approval decisions before making a request', () => {
    expect(() =>
      makeSession().resumeToolDecisions([
        { toolCallID: 'tc-1', approved: false },
        { toolCallID: 'tc-1', approved: true },
      ]),
    ).toThrow('every pending tool call exactly once');
    expect(mockFetch).not.toHaveBeenCalled();
  });

  test('rejects an empty saved approval batch before making a request', () => {
    expect(() => makeSession().resumeToolDecisions([])).toThrow(
      'every pending tool call exactly once',
    );
    expect(mockFetch).not.toHaveBeenCalled();
  });

  test('surfaces a stale approval as a FetchError without sending a message', async () => {
    mockFetch.mockResolvedValueOnce(
      Response.json({ error: 'no pending tool approvals' }, { status: 400 }),
    );

    await expect(
      collectEvents(
        makeSession().resumeToolDecisions([
          { toolCallID: 'old', approved: true },
        ]),
      ),
    ).rejects.toMatchObject({
      status: 400,
      message: 'no pending tool approvals',
    });
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });

  test('forwards the caller AbortSignal', async () => {
    const controller = new AbortController();
    mockFetch.mockImplementationOnce(
      (_url: Parameters<typeof fetch>[0], options?: RequestInit) => {
        expect(options?.signal?.aborted).toBe(false);
        controller.abort('cancelled');
        expect(options?.signal?.aborted).toBe(true);
        return Promise.reject(options?.signal?.reason);
      },
    );

    await expect(
      collectEvents(
        makeSession().sendMessage('hi', { signal: controller.signal }),
      ),
    ).rejects.toBe('cancelled');
  });
});

import type {
  AgentEvent,
  ContextUsageEvent,
  ToolCallEvent,
  ToolDeniedEvent,
  ToolResultEvent,
  UsageEvent,
} from '@nhost/nhost-js-ai/ai';

export type DetailEvent =
  | Exclude<
      AgentEvent,
      {
        type:
          | 'content_delta'
          | 'tool_use_start'
          | 'error'
          | 'done'
          | 'stop_reason';
      }
    >
  | { type: 'first_response'; elapsedMs: number };

export type ToolOutcome = (ToolDeniedEvent | ToolResultEvent) & {
  status?: string;
  durationMs?: number;
};

export interface ToolActivity {
  toolCallID: string;
  name: string;
  args?: string;
  result?: ToolOutcome;
}

export interface TurnActivity {
  elapsedMs?: number;
  context?: ContextUsageEvent;
  compacted?: number;
  tools?: ToolActivity[];
  durationMs?: number;
  usage?: Omit<UsageEvent, 'type' | 'costUSD'> & { costUSD?: number };
}

// A turn can span several model requests. Don't treat unreported counts as
// zero or add reasoning/cache tokens to the output/input that includes them.
function add(previous?: number, next?: number) {
  return next === undefined ? previous : (previous ?? 0) + next;
}

function recordCall(tools: ToolActivity[], call: ToolCallEvent) {
  const { toolCallID, name, input, rawArguments } = call;
  if (tools.some((tool) => tool.toolCallID === toolCallID)) {
    return tools;
  }
  return [
    ...tools,
    { toolCallID, name, args: rawArguments ?? JSON.stringify(input) },
  ];
}

function recordResult(tools: ToolActivity[], result: ToolOutcome) {
  const { toolCallID, toolName: name } = result;
  const index = tools.findIndex((tool) => tool.toolCallID === toolCallID);
  if (index < 0) {
    return [...tools, { toolCallID, name, result }];
  }
  return tools.map((tool, i) => (i === index ? { ...tool, result } : tool));
}

export function turnActivity(
  previous: TurnActivity = {},
  event: DetailEvent,
): TurnActivity {
  const { usage, tools = [] } = previous;
  switch (event.type) {
    case 'first_response':
      return { ...previous, elapsedMs: previous.elapsedMs ?? event.elapsedMs };
    case 'context_usage':
      return { ...previous, context: event };
    case 'context_compacted':
      return {
        ...previous,
        compacted: add(previous.compacted, event.messagesCompacted),
      };
    case 'usage':
      return {
        ...previous,
        usage: {
          inputTokens: add(usage?.inputTokens, event.inputTokens),
          outputTokens: add(usage?.outputTokens, event.outputTokens),
          reasoningTokens: add(usage?.reasoningTokens, event.reasoningTokens),
          cacheReadTokens: add(usage?.cacheReadTokens, event.cacheReadTokens),
          cacheWriteTokens: add(
            usage?.cacheWriteTokens,
            event.cacheWriteTokens,
          ),
          totalTokens: add(usage?.totalTokens, event.totalTokens),
          costUSD: add(
            usage?.costUSD,
            event.costUSD === undefined ? undefined : Number(event.costUSD),
          ),
        },
      };
    case 'tool_call':
      return { ...previous, tools: recordCall(tools, event) };
    case 'approval_required':
      return {
        ...previous,
        tools: event.toolCalls.reduce(
          (items, call) =>
            recordCall(items, {
              ...call,
              type: 'tool_call',
              toolCallID: call.id,
            }),
          tools,
        ),
      };
    case 'tool_result':
    case 'tool_denied':
      return { ...previous, tools: recordResult(tools, event) };
  }
}

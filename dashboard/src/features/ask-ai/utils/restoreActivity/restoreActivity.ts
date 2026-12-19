import type { ApprovalRequiredEvent, UsageEvent } from '@nhost/nhost-js-ai/ai';
import { z } from 'zod';
import {
  type ToolOutcome,
  type TurnActivity,
  turnActivity,
} from '@/features/ask-ai/utils/turnActivity';

const calls = z.array(
  z.object({
    id: z.string().min(1),
    name: z.string().min(1),
    arguments: z.string(),
  }),
);

// Match the AI service: skip usage-only records and only offer a decision
// for the last replayable message, never an older unmatched call.
export function pendingCalls(
  rows: StoredMessage[],
): ApprovalRequiredEvent['toolCalls'] {
  const last = rows.findLast(
    (row) =>
      row.role !== 'assistant' ||
      row.content ||
      (Array.isArray(row.toolCalls) && row.toolCalls.length),
  );
  if (last?.role !== 'assistant') {
    return [];
  }
  const { data: batch } = calls.safeParse(last.toolCalls);
  if (!batch || new Set(batch.map(({ id }) => id)).size !== batch.length) {
    return [];
  }
  return batch.map(({ id, name, arguments: rawArguments }) => ({
    id,
    name,
    rawArguments,
    input: rawArguments,
    requiresApproval: name === 'graphql_mutation',
  }));
}

type Metric = number | string | null;
export interface StoredMessage {
  id: string;
  role: 'user' | 'assistant' | 'tool';
  content: string | null;
  turnID?: string | null;
  toolCalls?: unknown;
  toolCallID?: string | null;
  toolName?: string | null;
  status?: string | null;
  durationMs?: Metric;
  timeToFirstTokenMs?: Metric;
  inputTokens?: Metric;
  outputTokens?: Metric;
  totalTokens?: Metric;
  reasoningTokens?: Metric;
  cacheReadTokens?: Metric;
  cacheWriteTokens?: Metric;
  costUSD?: Metric;
  contextWindow?: number | null;
  estimatedInputTokens?: number | null;
  reservedOutputTokens?: number | null;
  availableTokens?: number | null;
  contextCompaction?: { messages_compacted?: number } | null;
}

// GraphQL may serialize bigint columns as decimal strings.
function metric(value?: Metric) {
  if (value == null || value === '') {
    return undefined;
  }
  const count = Number(value);
  return Number.isSafeInteger(count) && count >= 0 ? count : undefined;
}

function savedUsage(row: StoredMessage): UsageEvent | undefined {
  const usage = {
    inputTokens: metric(row.inputTokens),
    outputTokens: metric(row.outputTokens),
    totalTokens: metric(row.totalTokens),
    reasoningTokens: metric(row.reasoningTokens),
    cacheReadTokens: metric(row.cacheReadTokens),
    cacheWriteTokens: metric(row.cacheWriteTokens),
    costUSD: row.costUSD == null ? undefined : String(row.costUSD),
  };
  return Object.values(usage).some((value) => value !== undefined)
    ? { type: 'usage', ...usage }
    : undefined;
}

function requestDetails(
  previous: TurnActivity | undefined,
  row: StoredMessage,
) {
  const usage = savedUsage(row);
  let details = usage ? turnActivity(previous, usage) : previous;
  const {
    contextWindow,
    estimatedInputTokens,
    reservedOutputTokens,
    availableTokens,
  } = row;
  if (
    contextWindow != null &&
    estimatedInputTokens != null &&
    reservedOutputTokens != null &&
    availableTokens != null
  ) {
    details = turnActivity(details, {
      type: 'context_usage',
      contextWindow,
      estimatedInputTokens,
      reservedOutputTokens,
      availableTokens,
    });
  }
  const compacted = metric(row.contextCompaction?.messages_compacted);
  const duration = metric(row.durationMs);
  const elapsedMs = metric(row.timeToFirstTokenMs);
  if (compacted !== undefined) {
    details = { ...details, compacted: (details?.compacted ?? 0) + compacted };
  }
  if (duration !== undefined) {
    details = { ...details, durationMs: (details?.durationMs ?? 0) + duration };
  }
  if (elapsedMs !== undefined) {
    details = turnActivity(details, { type: 'first_response', elapsedMs });
  }
  const parsed = calls.safeParse(row.toolCalls);
  for (const call of parsed.data ?? []) {
    details = turnActivity(details, {
      type: 'tool_call',
      toolCallID: call.id,
      name: call.name,
      input: call.arguments,
      rawArguments: call.arguments,
    });
  }
  return details;
}

function toolDetails(previous: TurnActivity | undefined, row: StoredMessage) {
  if (!row.toolCallID) {
    return previous;
  }
  const call = previous?.tools?.find(
    (item) => item.toolCallID === row.toolCallID,
  );
  const result: ToolOutcome = {
    type: row.status === 'denied' ? 'tool_denied' : 'tool_result',
    toolCallID: row.toolCallID,
    toolName: row.toolName ?? call?.name ?? 'Tool',
    content: row.content ?? '',
    status: row.status ?? undefined,
    durationMs: metric(row.durationMs),
  };
  return turnActivity(previous, result);
}

// Empty assistant rows can still carry usage or calls. Older saved messages
// have no turn ID; associate them by the service's replay order instead.
export function restoreActivity(rows: StoredMessage[]) {
  const activity = new Map<string, TurnActivity>();
  const questions = new Map<string, string>();
  let last: StoredMessage | undefined;
  for (const row of rows) {
    if (row.role === 'user') {
      last = row;
      if (row.turnID) {
        questions.set(row.turnID, row.id);
      }
      continue;
    }
    const id =
      row.turnID && last?.turnID ? questions.get(row.turnID) : last?.id;
    if (!id) {
      continue;
    }
    const previous = activity.get(id);
    const details =
      row.role === 'assistant'
        ? requestDetails(previous, row)
        : toolDetails(previous, row);
    if (details) {
      activity.set(id, details);
    }
  }
  return activity;
}

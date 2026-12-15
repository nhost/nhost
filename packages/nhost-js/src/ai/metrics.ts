import { FetchError } from '../fetch';
import type { Client as GraphQLClient } from '../graphql';
import {
  type ContextCompactedEvent,
  type ContextUsageEvent,
  mapContextCompacted,
  mapContextUsage,
  mapUsage,
  type UsageEvent,
} from './events';
import {
  getContextUsageQuery,
  getTurnMetricsQuery,
  getUsageSummaryQuery,
} from './queries';

/** A sum over just the requests that reported this field. */
export interface MetricTotal<T = number> {
  /** Null if no request reported this metric. A reported zero counts. */
  total: T | null;
  /** Compare with SessionUsageSummary.requests to identify partial sums. */
  reported: number;
}

/** Consumption across saved requests, not the current context size or a billing ledger. */
export interface SessionUsageSummary {
  requests: number;
  /** Saved tool results, including denied and skipped calls. */
  toolCalls: number;
  inputTokens: MetricTotal;
  outputTokens: MetricTotal;
  totalTokens: MetricTotal;
  cacheReadTokens: MetricTotal;
  cacheWriteTokens: MetricTotal;
  reasoningTokens: MetricTotal;
  costUSD: MetricTotal<string>;
}

/** One saved model request or tool result. Does not include message content. */
export interface TurnMetric {
  id: string;
  turnID: string;
  createdAt: string;
  role: 'assistant' | 'tool';
  provider: string | null;
  model: string | null;
  toolName: string | null;
  status: string | null;
  stopReason: string | null;
  durationMs: number | null;
  timeToFirstTokenMs: number | null;
  context: ContextUsageEvent | null;
  compaction: ContextCompactedEvent | null;
  usage: UsageEvent | null;
}

/** Position in the session's message order. Keep the sequence as a decimal string. */
export interface TurnMetricsCursor {
  createdAt: string;
  seq: string;
}

export interface TurnMetricsOptions {
  /** Maximum number of steps, not turns. Defaults to 20, at most 100. */
  limit?: number;
  /** Pass the previous page's nextCursor to load older steps. */
  before?: TurnMetricsCursor;
}

export interface TurnMetricsPage {
  steps: TurnMetric[];
  nextCursor: TurnMetricsCursor | null;
}

type TokenField = Exclude<keyof UsageEvent, 'type' | 'costUSD'>;
type Scalar = number | string | null;
type RawUsage = Record<TokenField | 'costUSD', Scalar>;
type RawSummary = {
  requests: {
    aggregate: Record<TokenField | 'count' | 'costReports', number> & {
      sum: RawUsage;
    };
  };
  tools: { aggregate: { count: number } };
};
type RawStep = Omit<
  TurnMetric,
  'context' | 'compaction' | 'usage' | 'durationMs' | 'timeToFirstTokenMs'
> &
  RawUsage & {
    seq: string | number;
    durationMs: Scalar;
    timeToFirstTokenMs: Scalar;
    contextCompaction: Record<string, unknown> | null;
  };

async function read<T>(
  client: GraphQLClient | undefined,
  query: string,
  variables: Record<string, unknown>,
  options?: RequestInit,
): Promise<T> {
  if (!client) {
    throw new Error(
      'Create the session through the AI client to read saved metrics',
    );
  }

  const response = await client.request<T>(
    {
      query,
      variables,
      // Hasura can return numeric and bigint as numbers or strings. Preserve
      // the original decimal before JavaScript rounds a cost or a sequence.
      responseReviver(key, value, context) {
        if ((key === 'costUSD' || key === 'seq') && typeof value === 'number') {
          return context?.source ?? value;
        }
        return value;
      },
    },
    options,
  );
  if (!response.body.data) {
    throw new FetchError(response.body, response.status, response.headers);
  }
  return response.body.data;
}

function count(value: Scalar): number | null {
  if (value === null) return null;
  const n = Number(value);
  if (!Number.isSafeInteger(n) || n < 0) {
    throw new RangeError('Saved metric is outside the safe integer range');
  }
  return n;
}

export async function getContextUsage(
  client: GraphQLClient | undefined,
  sessionID: string,
  options?: RequestInit,
): Promise<ContextUsageEvent | null> {
  const { aiAgentMessages } = await read<{
    aiAgentMessages: Record<string, unknown>[];
  }>(client, getContextUsageQuery, { sessionID }, options);
  const latest = aiAgentMessages[0];
  return latest ? mapContextUsage(latest) : null;
}

export async function getUsageSummary(
  client: GraphQLClient | undefined,
  sessionID: string,
  options?: RequestInit,
): Promise<SessionUsageSummary> {
  const { requests, tools } = await read<RawSummary>(
    client,
    getUsageSummaryQuery,
    { sessionID },
    options,
  );
  const { aggregate } = requests;
  const { sum } = aggregate;
  const tokens = (field: TokenField): MetricTotal => ({
    total: count(sum[field]),
    reported: aggregate[field],
  });
  return {
    requests: aggregate.count,
    toolCalls: tools.aggregate.count,
    inputTokens: tokens('inputTokens'),
    outputTokens: tokens('outputTokens'),
    totalTokens: tokens('totalTokens'),
    cacheReadTokens: tokens('cacheReadTokens'),
    cacheWriteTokens: tokens('cacheWriteTokens'),
    reasoningTokens: tokens('reasoningTokens'),
    costUSD: {
      total: sum.costUSD?.toString() ?? null,
      reported: aggregate.costReports,
    },
  };
}

function toStep(row: RawStep): TurnMetric {
  return {
    id: row.id,
    turnID: row.turnID,
    createdAt: row.createdAt,
    role: row.role,
    provider: row.provider,
    model: row.model,
    toolName: row.toolName,
    status: row.status,
    stopReason: row.stopReason,
    durationMs: count(row.durationMs),
    timeToFirstTokenMs: count(row.timeToFirstTokenMs),
    context: mapContextUsage(row),
    compaction: row.contextCompaction
      ? mapContextCompacted(row.contextCompaction)
      : null,
    usage: mapUsage({
      input_tokens: count(row.inputTokens),
      output_tokens: count(row.outputTokens),
      total_tokens: count(row.totalTokens),
      cache_read_tokens: count(row.cacheReadTokens),
      cache_write_tokens: count(row.cacheWriteTokens),
      reasoning_tokens: count(row.reasoningTokens),
      cost_usd: row.costUSD?.toString(),
    }),
  };
}

export async function getTurnMetrics(
  client: GraphQLClient | undefined,
  sessionID: string,
  { limit = 20, before }: TurnMetricsOptions,
  options?: RequestInit,
): Promise<TurnMetricsPage> {
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) {
    throw new RangeError('limit must be an integer from 1 to 100');
  }

  const { aiAgentMessages: rows } = await read<{ aiAgentMessages: RawStep[] }>(
    client,
    getTurnMetricsQuery,
    {
      sessionID,
      limit: limit + 1,
      before: before
        ? {
            _or: [
              { createdAt: { _lt: before.createdAt } },
              {
                createdAt: { _eq: before.createdAt },
                seq: { _lt: before.seq },
              },
            ],
          }
        : {},
    },
    options,
  );
  const last = rows[limit - 1];
  let nextCursor: TurnMetricsCursor | null = null;
  if (last && rows.length > limit) {
    if (typeof last.seq === 'number' && !Number.isSafeInteger(last.seq)) {
      throw new RangeError(
        'Cannot represent the saved message sequence exactly',
      );
    }
    nextCursor = { createdAt: last.createdAt, seq: String(last.seq) };
  }
  return { steps: rows.slice(0, limit).map(toStep), nextCursor };
}

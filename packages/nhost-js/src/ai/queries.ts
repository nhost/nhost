/** GraphQL query used to resume an AI agent session. */
export const getAgentSessionQuery = `
query getAgentSession($sessionID: uuid!) {
  aiAgentSession(id: $sessionID) {
    id
    agentID
    userID
    agentMessages(order_by: [{ createdAt: asc }, { seq: asc }]) {
      id
      role
      content
      toolCalls
      toolCallID
      toolName
      createdAt
    }
  }
}
`;

const contextFields = `
  context_window: contextWindow
  estimated_input_tokens: estimatedInputTokens
  reserved_output_tokens: reservedOutputTokens
  available_tokens: availableTokens
`;

const usageFields = `
  inputTokens outputTokens totalTokens
  cacheReadTokens cacheWriteTokens reasoningTokens costUSD
`;

export const getContextUsageQuery = `
query getContextUsage($sessionID: uuid!) {
  aiAgentMessages(
    where: { sessionID: { _eq: $sessionID }, role: { _eq: "assistant" } }
    order_by: [{ createdAt: desc }, { seq: desc }]
    limit: 1
  ) {
    ${contextFields}
  }
}
`;

export const getUsageSummaryQuery = `
query getUsageSummary($sessionID: uuid!) {
  requests: aiAgentMessageAggregate(where: {
    sessionID: { _eq: $sessionID }
    turnID: { _is_null: false }
    role: { _eq: "assistant" }
  }) {
    aggregate {
      count
      inputTokens: count(columns: [inputTokens])
      outputTokens: count(columns: [outputTokens])
      totalTokens: count(columns: [totalTokens])
      cacheReadTokens: count(columns: [cacheReadTokens])
      cacheWriteTokens: count(columns: [cacheWriteTokens])
      reasoningTokens: count(columns: [reasoningTokens])
      costReports: count(columns: [costUSD])
      sum { ${usageFields} }
    }
  }
  tools: aiAgentMessageAggregate(where: {
    sessionID: { _eq: $sessionID }
    turnID: { _is_null: false }
    role: { _eq: "tool" }
  }) {
    aggregate { count }
  }
}
`;

export const getTurnMetricsQuery = `
query getTurnMetrics($sessionID: uuid!, $limit: Int!, $before: aiAgentMessages_bool_exp!) {
  aiAgentMessages(
    where: {
      sessionID: { _eq: $sessionID }
      turnID: { _is_null: false }
      role: { _in: ["assistant", "tool"] }
      _and: [$before]
    }
    order_by: [{ createdAt: desc }, { seq: desc }]
    limit: $limit
  ) {
    id seq turnID createdAt role provider model toolName status stopReason
    durationMs timeToFirstTokenMs contextCompaction
    ${contextFields}
    ${usageFields}
  }
}
`;

export interface GetAgentSessionVariables {
  sessionID: string;
}

/** One row from the `aiAgentMessages` table, as returned by Hasura. */
export interface RawAgentMessage {
  id: string;
  role: string;
  content: string;
  toolCalls: unknown;
  toolCallID: string | null;
  toolName: string | null;
  createdAt: string;
}

export interface GetAgentSessionResponse {
  aiAgentSession: {
    id: string;
    agentID: string;
    userID: string | null;
    agentMessages: RawAgentMessage[];
  } | null;
}

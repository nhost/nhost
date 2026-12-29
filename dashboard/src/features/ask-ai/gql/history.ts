// Load activity only for the selected chat, never for history previews.
export const recentChats = `
  query DashboardChats($agentID: uuid!, $userID: uuid!, $limit: Int!, $offset: Int!) {
    aiAgentSessions(
      where: {
        agentID: { _eq: $agentID }
        userID: { _eq: $userID }
        agentMessages: { role: { _eq: "user" } }
      }
      order_by: [{ updatedAt: desc }, { id: desc }]
      limit: $limit
      offset: $offset
    ) {
      id
      updatedAt
      agentMessages(
        where: { role: { _eq: "user" } }
        order_by: [{ createdAt: asc }, { seq: asc }]
        limit: 1
      ) {
        content
      }
    }
  }
`;

const activityFields = `
  turnID
  toolCalls
  toolCallID
  toolName
  status
  durationMs
  timeToFirstTokenMs
  inputTokens
  outputTokens
  totalTokens
  reasoningTokens
  cacheReadTokens
  cacheWriteTokens
  costUSD
  contextWindow
  estimatedInputTokens
  reservedOutputTokens
  availableTokens
  contextCompaction
`;

export function chatHistory(withActivity: boolean) {
  return `
  query DashboardChat($sessionID: uuid!) {
    aiAgentSession(id: $sessionID) {
      id
      agentID
      userID
      agentMessages(order_by: [{ createdAt: asc }, { seq: asc }]) {
        id
        role
        content
        ${withActivity ? activityFields : ''}
      }
    }
  }
`;
}

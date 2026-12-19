// The console user role can read text, not the tool columns requested by
// the SDK's resumeSession query. Resume the verified ID with agentSession.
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

export const chatHistory = `
  query DashboardChat($sessionID: uuid!) {
    aiAgentSession(id: $sessionID) {
      id
      agentID
      userID
      agentMessages(order_by: [{ createdAt: asc }, { seq: asc }]) {
        id
        role
        content
      }
    }
  }
`;

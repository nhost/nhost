/**
 * AI client for the Nhost JavaScript SDK.
 *
 * Provides a typed interface for interacting with Nhost AI agents — creating
 * sessions and exchanging messages over the agent's SSE stream.
 */

import { type ChainFunction, createEnhancedFetch, FetchError } from '../fetch';
import type { Client as GraphQLClient } from '../graphql';
import { type AgentHistoryMessage, messagesToHistory } from './history';
import {
  type InsertAgentSessionResponse,
  type InsertAgentSessionVariables,
  insertAgentSessionMutation,
} from './mutations';
import {
  type GetAgentSessionResponse,
  type GetAgentSessionVariables,
  getAgentSessionQuery,
} from './queries';
import { AgentSession } from './session';

export type {
  AgentEvent,
  ApprovalDecision,
  ApprovalRequiredEvent,
  ContentDeltaEvent,
  ContextCompactedEvent,
  ContextUsageEvent,
  DoneEvent,
  ErrorEvent,
  StopReasonEvent,
  ToolCallEvent,
  ToolDeniedEvent,
  ToolResultEvent,
  ToolUseStartEvent,
  UsageEvent,
} from './events';
export type {
  AgentHistoryMessage,
  AssistantHistoryMessage,
  ToolCallHistoryMessage,
  ToolResultHistoryMessage,
  UserHistoryMessage,
} from './history';
export type { AgentResponseStream } from './session';
export { AgentSession } from './session';

/** Input for {@link Client.newAgentSession}. */
export interface NewAgentSessionInput {
  /** The agent to create a session for. */
  agentID: string;
}

/** Input for {@link Client.resumeSession}. */
export interface ResumeSessionInput {
  /** The existing session to resume. */
  sessionID: string;
}

/** AI client interface. */
export interface Client {
  /** Public API base URL for the AI service, such as `https://ai.example.com/v1`. */
  baseURL: string;

  /**
   * Create a new agent session via GraphQL and return a handle for sending
   * messages to it.
   *
   * `options` is forwarded to the underlying GraphQL request — e.g. pass
   * `{ headers: { 'x-hasura-role': 'user' } }` to impersonate a role for
   * this single call without installing role middleware globally.
   */
  newAgentSession(
    input: NewAgentSessionInput,
    options?: RequestInit,
  ): Promise<AgentSession>;

  /**
   * Resume an existing agent session: fetch its stored messages via GraphQL
   * and return an {@link AgentSession} whose `history` field is populated
   * with the past exchange. The returned session's `sendMessage` continues
   * the same conversation. If the last history entry is a `tool_call`, all
   * tool calls with the same `id` are the pending batch. Review them and use
   * `resumeToolDecisions` before sending a new message.
   *
   * The role needs `select` on the [message history columns](/products/ai/agents#aiagent_messages),
   * including `seq` for ordering, plus `ai.agent_messages.tool_calls` for tool calls
   * and pending approvals. Only grant access to `tool_calls` to trusted clients:
   * it can contain private provider data. Otherwise, use `agentSession(sessionID)`
   * and query only the history fields you need.
   *
   * `options` is forwarded to the GraphQL query — useful for per-call role
   * impersonation or an `AbortSignal`. Pass request options separately to
   * `sendMessage` or `resumeToolDecisions` for streaming requests.
   */
  resumeSession(
    input: ResumeSessionInput,
    options?: RequestInit,
  ): Promise<AgentSession>;

  /**
   * Get a handle when you already know the session ID and don't need its
   * stored history. To load the history, use {@link Client.resumeSession}.
   */
  agentSession(sessionID: string, agentID?: string): AgentSession;

  /**
   * Add a middleware function to the AI client's fetch chain. The main Nhost
   * client uses this to attach authentication and admin-session middleware.
   */
  pushChainFunction(chainFunction: ChainFunction): void;
}

/**
 * Create an AI API client.
 *
 * The client uses GraphQL to create sessions and load conversation history.
 * It uses the AI service to stream agent responses and submit tool decisions.
 *
 * @param baseURL - Public API base URL for the AI service, including its API prefix (`/v1` by default).
 * @param graphqlClient - The GraphQL client used to create and load sessions.
 * @param chainFunctions - Initial middleware chain for the AI HTTP fetcher.
 */
export const createAPIClient = (
  baseURL: string,
  graphqlClient: GraphQLClient,
  chainFunctions: ChainFunction[] = [],
): Client => {
  let enhancedFetch = createEnhancedFetch(chainFunctions);

  const pushChainFunction = (chainFunction: ChainFunction): void => {
    chainFunctions.push(chainFunction);
    enhancedFetch = createEnhancedFetch(chainFunctions);
  };

  const newAgentSession = async (
    input: NewAgentSessionInput,
    options?: RequestInit,
  ): Promise<AgentSession> => {
    const response = await graphqlClient.request<
      InsertAgentSessionResponse,
      InsertAgentSessionVariables
    >(
      {
        query: insertAgentSessionMutation,
        variables: { object: { agentID: input.agentID } },
        operationName: 'insertAgentSession',
      },
      options,
    );

    const id = response.body.data?.insertAiAgentSession?.id;
    if (!id) {
      throw new FetchError(response.body, response.status, response.headers);
    }

    return new AgentSession({
      id,
      agentID: input.agentID,
      graphqlClient,
      baseURL,
      enhancedFetch: (url, opts) => enhancedFetch(url, opts),
    });
  };

  const resumeSession = async (
    input: ResumeSessionInput,
    options?: RequestInit,
  ): Promise<AgentSession> => {
    const response = await graphqlClient.request<
      GetAgentSessionResponse,
      GetAgentSessionVariables
    >(
      {
        query: getAgentSessionQuery,
        variables: { sessionID: input.sessionID },
        operationName: 'getAgentSession',
      },
      options,
    );

    const raw = response.body.data?.aiAgentSession;
    if (!raw) {
      throw new FetchError(response.body, response.status, response.headers);
    }

    const history: AgentHistoryMessage[] = messagesToHistory(raw.agentMessages);

    return new AgentSession({
      id: raw.id,
      agentID: raw.agentID,
      userID: raw.userID ?? undefined,
      graphqlClient,
      baseURL,
      enhancedFetch: (url, opts) => enhancedFetch(url, opts),
      history,
    });
  };

  const agentSession = (sessionID: string, agentID?: string): AgentSession =>
    new AgentSession({
      id: sessionID,
      agentID,
      graphqlClient,
      baseURL,
      enhancedFetch: (url, options) => enhancedFetch(url, options),
    });

  return {
    baseURL,
    newAgentSession,
    resumeSession,
    agentSession,
    pushChainFunction,
  };
};

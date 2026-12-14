import { asString, extractToolInput } from './events';
import type { RawAgentMessage } from './queries';

/** A user message already persisted in an agent session. */
export interface UserHistoryMessage {
  type: 'user';
  id: string;
  content: string;
  createdAt: string;
}

/** A persisted assistant message, which may have no text. */
export interface AssistantHistoryMessage {
  type: 'assistant';
  id: string;
  content: string;
  createdAt: string;
}

/** A tool call stored on a persisted assistant message. */
export interface ToolCallHistoryMessage {
  type: 'tool_call';
  /** Database id of the assistant message that carried this tool call. */
  id: string;
  toolCallID?: string;
  name: string;
  input: unknown;
  /** Original argument string, if it was stored with the tool call. */
  rawArguments?: string;
  createdAt: string;
}

/** A persisted tool result. */
export interface ToolResultHistoryMessage {
  type: 'tool_result';
  id: string;
  toolCallID?: string;
  toolName: string;
  content: string;
  createdAt: string;
}

export type AgentHistoryMessage =
  | UserHistoryMessage
  | AssistantHistoryMessage
  | ToolCallHistoryMessage
  | ToolResultHistoryMessage;

/**
 * Flattens `aiAgentMessages` rows into a typed history. Assistant rows that
 * contain text and tool calls expand into one assistant entry followed by one
 * `tool_call` entry per invocation.
 */
export function messagesToHistory(
  messages: readonly RawAgentMessage[],
): AgentHistoryMessage[] {
  const history: AgentHistoryMessage[] = [];

  for (const message of messages) {
    const { createdAt, id } = message;

    if (message.role === 'user') {
      history.push({
        type: 'user',
        id,
        content: message.content,
        createdAt,
      });
      continue;
    }

    if (message.role === 'assistant') {
      const calls = Array.isArray(message.toolCalls)
        ? message.toolCalls.filter(
            (call): call is Record<string, unknown> =>
              call !== null && typeof call === 'object' && !Array.isArray(call),
          )
        : [];

      if (message.content || calls.length === 0) {
        history.push({
          type: 'assistant',
          id,
          content: message.content,
          createdAt,
        });
      }

      for (const call of calls) {
        history.push({
          type: 'tool_call',
          id,
          toolCallID: asString(call['id']),
          name: asString(call['name']) ?? 'unknown',
          input: extractToolInput(call['arguments']),
          rawArguments: asString(call['arguments']),
          createdAt,
        });
      }
      continue;
    }

    if (message.role === 'tool') {
      history.push({
        type: 'tool_result',
        id,
        toolCallID: message.toolCallID ?? undefined,
        toolName: message.toolName ?? 'unknown',
        content: message.content,
        createdAt,
      });
    }
  }

  return history;
}

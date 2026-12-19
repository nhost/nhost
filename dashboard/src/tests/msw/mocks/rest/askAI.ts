import { HttpResponse, http } from 'msw';
import { mockApplication, mockOrganization, mockSession } from '@/tests/mocks';
import nhostGraphQLLink from '@/tests/msw/mocks/graphql/nhostGraphQLLink';

export const AI_URL = 'https://companion.example.com/v1';
export const SESSION_URL = `${AI_URL}/agents/sessions/:sessionId`;

export function stream(...events: [string, string][]) {
  return new HttpResponse(
    events.map(([type, data]) => `event: ${type}\ndata: ${data}\n\n`).join(''),
    { headers: { 'Content-Type': 'text/event-stream' } },
  );
}

export function savedChatHandlers(
  first: string,
  onRead: (request: Request, variables: unknown) => void,
  last = first,
  userID = mockSession.user?.id,
) {
  const id = 'chat-1';
  const updatedAt = '2026-01-15T12:00:00Z';
  return [
    nhostGraphQLLink.query('DashboardChats', ({ request, variables }) => {
      onRead(request, variables);
      return HttpResponse.json({
        data: {
          aiAgentSessions: [
            { id, updatedAt, agentMessages: [{ content: first }] },
            {
              id: 'foreign',
              updatedAt,
              agentMessages: [
                {
                  content: first
                    .replace('"projectId":"1"', '"projectId":"other"')
                    .replace('Past question', 'Other project'),
                },
              ],
            },
          ],
        },
      });
    }),
    nhostGraphQLLink.query('DashboardChat', ({ request, variables }) => {
      onRead(request, variables);
      return HttpResponse.json({
        data: {
          aiAgentSession: {
            id,
            agentID: 'e412de63-afb8-45bc-80dd-bdbc30189d5d',
            userID,
            agentMessages: [
              { id: 'one', role: 'user', content: last },
              { id: 'two', role: 'assistant', content: '**Saved answer**' },
            ],
          },
        },
      });
    }),
  ];
}

export function chatHandlers(
  onCreate: (headers: Headers, variables: unknown) => void,
  onMessage: (request: Request) => Promise<Response>,
) {
  let session = 0;
  return [
    nhostGraphQLLink.query('getOrganizations', () =>
      HttpResponse.json({
        data: {
          organizations: [
            {
              ...mockOrganization,
              plan: { ...mockOrganization.plan, slaLevel: 'none' },
              apps: [{ ...mockApplication, __typename: 'apps', creator: null }],
            },
          ],
        },
      }),
    ),
    nhostGraphQLLink.mutation(
      'insertAgentSession',
      ({ request, variables }) => {
        onCreate(request.headers, variables);
        session += 1;
        return HttpResponse.json({
          data: { insertAiAgentSession: { id: `chat-${session}` } },
        });
      },
    ),
    http.post(`${SESSION_URL}/messages`, ({ request }) => onMessage(request)),
  ];
}

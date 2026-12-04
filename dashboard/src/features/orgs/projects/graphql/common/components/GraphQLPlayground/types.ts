import type { GraphQLPlaygroundSelection } from '@/features/orgs/projects/graphql/common/utils/composeRequestHeaders';

/**
 * What each run sends, besides the Headers tab: used by the copy menu, which
 * reads that tab from its editor.
 */
export interface PlaygroundRequest {
  endpoint: string;
  adminSecret: string;
  selection: GraphQLPlaygroundSelection;
}

/** The tabs of the response pane. */
export type PlaygroundPanelTab = 'response' | 'history' | 'docs';

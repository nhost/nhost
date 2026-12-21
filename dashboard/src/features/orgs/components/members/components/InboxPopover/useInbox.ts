import { usePendingOrganizationRequest } from '@/features/orgs/components/members/hooks/usePendingOrganizationRequest';
import {
  type GetAnnouncementsQuery,
  type OrganizationMemberInvitesQuery,
  type PostOrganizationRequestResponse,
  useGetAnnouncementsQuery,
  useOrganizationMemberInvitesQuery,
} from '@/generated/graphql';
import { useUserData } from '@/hooks/useUserData';
import { isNotEmptyValue } from '@/lib/utils';
import { useAuthentication } from '@/providers/Authentication';

export interface InboxState {
  invites: OrganizationMemberInvitesQuery['organizationMemberInvites'];
  invitesLoading: boolean;
  announcements: GetAnnouncementsQuery['announcements'];
  announcementsLoading: boolean;
  pendingOrganizationRequest: PostOrganizationRequestResponse | null;
  hasUnread: boolean;
}

/**
 * Called once, by `Header`, which hands the state to whichever inbox it shows:
 * `usePendingOrganizationRequest` posts the pending request from an effect, so
 * a second caller, or a remount when the header switches layouts, would post
 * it again.
 */
export default function useInbox(): InboxState {
  const userData = useUserData();
  const { isAuthenticated } = useAuthentication();
  const hasUserId = isNotEmptyValue(userData?.id);

  const { data: invitesData, loading: invitesLoading } =
    useOrganizationMemberInvitesQuery({
      variables: {
        userId: userData?.id ?? '',
      },
      skip: !hasUserId,
    });

  const { data: announcementsData, loading: announcementsLoading } =
    useGetAnnouncementsQuery({
      skip: !isAuthenticated,
    });

  const pendingOrganizationRequest = usePendingOrganizationRequest();
  const invites = invitesData?.organizationMemberInvites ?? [];
  const announcements = announcementsData?.announcements ?? [];
  const hasUnread =
    invites.length > 0 ||
    announcements.some((announcement) => announcement.read.length === 0) ||
    isNotEmptyValue(pendingOrganizationRequest);

  return {
    invites,
    invitesLoading,
    announcements,
    announcementsLoading,
    pendingOrganizationRequest,
    hasUnread,
  };
}

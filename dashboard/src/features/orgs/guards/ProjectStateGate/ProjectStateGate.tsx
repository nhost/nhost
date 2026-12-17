import { useRouter } from 'next/router';
import {
  type PropsWithChildren,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { Alert } from '@/components/ui/v3/alert';
import { ApplicationProvisioning } from '@/features/orgs/projects/common/components/ApplicationProvisioning';
import { ApplicationUnknown } from '@/features/orgs/projects/common/components/ApplicationUnknown';
import { useAppState } from '@/features/orgs/projects/common/hooks/useAppState';
import { usePollWhileTransitioning } from '@/features/orgs/projects/common/hooks/usePollWhileTransitioning';
import { isNotEmptyValue } from '@/lib/utils';
import { ApplicationStatus } from '@/types/application';
import ProjectStateScreen from './ProjectStateScreen';
import { requiresRunningProject } from './projectStatePages';

function ProjectStateGate({ children }: PropsWithChildren) {
  const {
    query: { appSubdomain },
    route,
  } = useRouter();

  const { state } = useAppState();

  usePollWhileTransitioning();

  useEffect(() => {
    // The first status poll can already be Live, skipping Provisioning.
    if (
      (state === ApplicationStatus.Provisioning ||
        state === ApplicationStatus.Live) &&
      appSubdomain &&
      sessionStorage.getItem('newProjectSubdomain') === appSubdomain
    ) {
      sessionStorage.removeItem('newProjectSubdomain');
    }
  }, [appSubdomain, state]);

  const isOnOverviewPage = route === '/orgs/[orgSlug]/projects/[appSubdomain]';

<<<<<<< HEAD
  // Once provisioning was on screen, it stays a moment after the project goes
  // live so the terminal can print its last line before the project opens.
  const showedProvisioning = useRef(false);
  const [provisioningFinished, setProvisioningFinished] = useState(false);

=======
  // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
>>>>>>> origin/main
  const projectPageContent = useMemo(() => {
    if (!appSubdomain || state === undefined) {
      return children;
    }

    switch (state) {
      case ApplicationStatus.Empty: {
        if (typeof window !== 'undefined') {
          const newProjectSubdomain = sessionStorage.getItem(
            'newProjectSubdomain',
          );
          if (
            isNotEmptyValue(newProjectSubdomain) &&
            newProjectSubdomain === appSubdomain
          ) {
            showedProvisioning.current = true;
            return <ApplicationProvisioning />;
          }
        }

        return null;
      }
      case ApplicationStatus.Provisioning: {
        showedProvisioning.current = true;
        return <ApplicationProvisioning />;
      }
      case ApplicationStatus.Errored:
        if (isOnOverviewPage) {
          return (
            <>
              <div className="w-full p-4">
                <Alert variant="destructive" className="mx-auto max-w-7xl">
                  Error deploying the project most likely due to invalid
                  configuration. Please review your project&apos;s configuration
                  and logs for more information.
                </Alert>
              </div>
              {children}
            </>
          );
        }
        return children;
      case ApplicationStatus.Pausing:
      case ApplicationStatus.Paused:
      case ApplicationStatus.Unpausing:
      case ApplicationStatus.Restoring:
        return requiresRunningProject(route) ? (
          <ProjectStateScreen />
        ) : (
          children
        );
      case ApplicationStatus.Live:
        if (showedProvisioning.current && !provisioningFinished) {
          return (
            <ApplicationProvisioning
              ready
              onFinished={() => setProvisioningFinished(true)}
            />
          );
        }
        return children;
      case ApplicationStatus.Updating:
      case ApplicationStatus.Migrating:
        return children;
      default:
        return <ApplicationUnknown />;
    }
  }, [
    state,
    children,
    appSubdomain,
    isOnOverviewPage,
    route,
    provisioningFinished,
  ]);

  return projectPageContent;
}

export default ProjectStateGate;

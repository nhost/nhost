import Image from 'next/image';
import { useRouter } from 'next/router';
import { type PropsWithChildren, useEffect } from 'react';
import { Container } from '@/components/layout/Container';
import { HighlightedText } from '@/components/presentational/HighlightedText';
import { Spinner } from '@/components/ui/v3/spinner';
import { TextLink } from '@/components/ui/v3/text-link';
import useLocalBackendConnectivity from './useLocalBackendConnectivity';

export default function LocalDashboardGuard({ children }: PropsWithChildren) {
  const router = useRouter();
  const isLocalProject =
    router.query.orgSlug === 'local' && router.query.appSubdomain === 'local';
  const { isSuccess, failureCount } = useLocalBackendConnectivity();

  useEffect(() => {
    if (router.isReady && !isLocalProject) {
      router.push('/orgs/local/projects/local');
    }
  }, [router, isLocalProject, router.isReady]);

  // A retrying query stays in the loading state after the first failure.
  if (failureCount > 0) {
    return (
      <Container
        rootClassName="h-full"
        className="my-12 grid max-w-md grid-flow-row justify-center gap-2 text-center"
      >
        <div className="mx-auto">
          <Image
            src="/terminal-text.svg"
            alt="Terminal with a green dot"
            width={72}
            height={72}
          />
        </div>

        <h1 className="font-semibold text-2xl">Error Connecting</h1>

        <p>
          Did you forget to start{' '}
          <HighlightedText className="font-mono">nhost up</HighlightedText>?
          Please refer to the{' '}
          <TextLink
            href="https://docs.nhost.io/platform/cli/local-development"
            target="_blank"
            rel="noopener noreferrer"
          >
            CLI documentation
          </TextLink>{' '}
          if you are having trouble starting your project.
        </p>

        <Spinner size="medium" wrapperClassName="gap-2">
          Checking status...
        </Spinner>
      </Container>
    );
  }

  if (!router.isReady || !isLocalProject || !isSuccess) {
    return <Spinner />;
  }

  return children;
}

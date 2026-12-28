import type { ReactNode } from 'react';
import { ProTag } from '@/features/orgs/components/ProTag';

interface ProLabelProps {
  children: ReactNode;
}

/**
 * The label of a navigation item for a Pro feature, followed by its Pro tag.
 * The label truncates, so the tag stays visible in a narrow sidebar.
 */
export default function ProLabel({ children }: ProLabelProps) {
  return (
    <>
      <span className="min-w-0 truncate">{children}</span>
      <ProTag />
    </>
  );
}

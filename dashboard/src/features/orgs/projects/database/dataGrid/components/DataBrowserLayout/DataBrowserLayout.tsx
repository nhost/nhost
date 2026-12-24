import type { ReactNode } from 'react';
import { DataBrowserSidebar } from '@/features/orgs/projects/database/dataGrid/components/DataBrowserSidebar';

interface DataBrowserLayoutProps {
  children: ReactNode;
}

// A table has a toolbar for the object picker. On the index, functions and
// empty states the picker gets its own row so it can't cover page content.
export default function DataBrowserLayout({
  children,
}: DataBrowserLayoutProps) {
  return (
    <div className="group/browser relative flex h-full min-h-0 has-[[data-object-picker]]:flex-col">
      <DataBrowserSidebar />
      <div className="box flex min-h-0 w-full flex-auto flex-col overflow-x-hidden">
        {children}
      </div>
    </div>
  );
}

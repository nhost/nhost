import Image from 'next/image';
import { type CSSProperties, type ReactNode, useEffect, useState } from 'react';
import {
  PanelResizeHandle,
  type PanelWidth,
} from '@/components/layout/PanelResizeHandle';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import { Button } from '@/components/ui/v3/button';
import { cn } from '@/lib/utils';

interface FeatureSidebarProps {
  children: ReactNode | ((collapse: VoidFunction) => ReactNode);
  className?: string;
  toggleIcon?: ReactNode;
  mobileBreakpoint?: 'sm' | 'md';
  toggleOffset?: 'left-4' | 'left-8';
  withErrorBoundary?: boolean;
  panel?: PanelWidth;
}

interface SidebarBodyProps extends Omit<FeatureSidebarProps, 'children'> {
  children: ReactNode;
  expanded: boolean;
}

function SidebarBody({
  children,
  expanded,
  mobileBreakpoint,
  panel,
  className,
  withErrorBoundary,
}: SidebarBodyProps) {
  return (
    <aside
      className={cn(
        'absolute top-0 left-0 z-[35] h-full w-full max-w-sidebar overflow-auto border-r-1 bg-background pt-2 pb-17 motion-safe:transition-transform',
        mobileBreakpoint === 'sm' &&
          'sm:relative sm:z-0 sm:h-full sm:translate-x-0 sm:pt-2.5 sm:pb-0 sm:transition-none',
        mobileBreakpoint === 'md' &&
          'md:relative md:z-0 md:h-full md:translate-x-0 md:py-2.5 md:transition-none',
        panel &&
          mobileBreakpoint === 'sm' &&
          'sm:w-[var(--feature-sidebar-width)] sm:max-w-none sm:shrink-0 sm:pr-1.5',
        panel &&
          mobileBreakpoint === 'md' &&
          'md:w-[var(--feature-sidebar-width)] md:max-w-none md:shrink-0 md:pr-1.5',
        expanded ? 'translate-x-0' : '-translate-x-full',
        className,
      )}
      style={
        panel
          ? ({ '--feature-sidebar-width': `${panel.width}px` } as CSSProperties)
          : undefined
      }
    >
      {withErrorBoundary ? (
        <RetryableErrorBoundary>{children}</RetryableErrorBoundary>
      ) : (
        children
      )}
      {panel && (
        <PanelResizeHandle
          label="Resize sidebar"
          edge="right"
          panel={panel}
          className={cn(
            'hidden',
            mobileBreakpoint === 'sm' ? 'sm:block' : 'md:block',
          )}
        />
      )}
    </aside>
  );
}

export default function FeatureSidebar({
  children,
  toggleIcon,
  mobileBreakpoint = 'sm',
  toggleOffset = 'left-4',
  withErrorBoundary = true,
  ...props
}: FeatureSidebarProps) {
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    function closeOnEscape(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setExpanded(false);
      }
    }
    document.addEventListener('keydown', closeOnEscape);
    return () => document.removeEventListener('keydown', closeOnEscape);
  }, []);

  const collapse = () => setExpanded(false);
  const hideOnDesktop = mobileBreakpoint === 'sm' ? 'sm:hidden' : 'md:hidden';
  return (
    <>
      <button
        type="button"
        className={cn(
          'absolute inset-0 z-[34] bg-black/50',
          !expanded && 'hidden',
          hideOnDesktop,
        )}
        tabIndex={-1}
        onClick={collapse}
        aria-label="Close sidebar overlay"
      />
      <SidebarBody
        {...props}
        expanded={expanded}
        mobileBreakpoint={mobileBreakpoint}
        withErrorBoundary={withErrorBoundary}
      >
        {typeof children === 'function' ? children(collapse) : children}
      </SidebarBody>
      <Button
        variant="ghost"
        size="icon"
        className={cn(
          'absolute bottom-4 z-[38] rounded-full border bg-primary',
          toggleOffset,
          hideOnDesktop,
        )}
        onClick={() => setExpanded(!expanded)}
        aria-label="Toggle sidebar"
      >
        {toggleIcon ?? (
          <Image
            width={16}
            height={16}
            src="/assets/table.svg"
            alt="A monochrome table"
          />
        )}
      </Button>
    </>
  );
}

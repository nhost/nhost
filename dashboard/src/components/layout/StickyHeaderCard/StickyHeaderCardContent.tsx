import type * as React from 'react';
import { cn } from '@/lib/utils';

function StickyHeaderCardContent({
  className,
  ref,
  ...props
}: React.HTMLAttributes<HTMLDivElement> & {
  ref?: React.Ref<HTMLDivElement>;
}) {
  return (
    // Clips the corners without becoming a scroll container, so the page
    // scrolls under the sticky header and a CodeMirror search panel (Cmd+F) can
    // stick to the bottom of the window.
    <div
      ref={ref}
      className={cn('overflow-clip rounded-b-lg', className)}
      {...props}
    />
  );
}
StickyHeaderCardContent.displayName = 'StickyHeaderCardContent';

export default StickyHeaderCardContent;

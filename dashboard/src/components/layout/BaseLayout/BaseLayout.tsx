import type { NextSeoProps } from 'next-seo';
import { NextSeo } from 'next-seo';
import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/utils';

export interface BaseLayoutProps extends ComponentPropsWithoutRef<'div'> {
  /**
   * Title of the page.
   */
  title?: string;
  /**
   * Props to be passed to the internal `NextSeo` component.
   */
  seoProps?: NextSeoProps;
}

// TODO: Refactor modal management to utilize `DialogProvider` instead.
export default function BaseLayout({
  children,
  title,
  seoProps,
  className,
  ...props
}: BaseLayoutProps) {
  return (
    <div className={cn('box', className)} {...props}>
      <NextSeo title={title} {...seoProps} />

      {children}
    </div>
  );
}

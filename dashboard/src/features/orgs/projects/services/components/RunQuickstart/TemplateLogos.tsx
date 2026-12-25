import Image from 'next/image';
import { cn } from '@/lib/utils';

interface TemplateLogoProps {
  className?: string;
}

export function ValkeyLogo({ className }: TemplateLogoProps) {
  return (
    <Image
      alt=""
      src="/logos/valkey.svg"
      width={21}
      height={24}
      className={className}
    />
  );
}

export function MetabaseLogo({ className }: TemplateLogoProps) {
  return (
    <>
      <Image
        alt=""
        src="/logos/metabase.svg"
        width={20}
        height={24}
        className={cn(className, 'dark:hidden')}
      />
      <Image
        alt=""
        src="/logos/metabase-dark.svg"
        width={20}
        height={24}
        className={cn(className, 'hidden dark:block')}
      />
    </>
  );
}

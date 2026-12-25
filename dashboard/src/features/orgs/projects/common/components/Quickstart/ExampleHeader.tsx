import { Download } from 'lucide-react';
import type { ReactNode } from 'react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';

interface ExampleHeaderProps {
  filename: string;
  prefix?: string;
  code: string;
  icon: ReactNode;
  copyTitle: string;
  children: ReactNode;
}

export default function ExampleHeader({
  filename,
  prefix,
  code,
  icon,
  copyTitle,
  children,
}: ExampleHeaderProps) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-1 border-b bg-muted/40 px-2 py-2 sm:pr-2.5 sm:pl-4">
      <a
        download={filename}
        href={`data:text/plain;charset=utf-8,${encodeURIComponent(code)}`}
        aria-label={`Download ${filename}`}
        className="group flex items-center gap-2 rounded-sm hover:text-primary focus-visible:ring-2 focus-visible:ring-ring"
      >
        {icon}
        <code className="font-medium text-sm-">
          {prefix && <span className="hidden xs:inline">{prefix}</span>}
          {filename}
        </code>
        <Download
          className="size-3.5 text-muted-foreground group-hover:text-primary"
          aria-hidden
        />
      </a>
      <div className="flex items-center gap-1 sm:gap-2">
        {children}
        <CopyToClipboardButton textToCopy={code} title={copyTitle} />
      </div>
    </div>
  );
}

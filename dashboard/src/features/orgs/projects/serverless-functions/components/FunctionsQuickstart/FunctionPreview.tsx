import { StreamLanguage } from '@codemirror/language';
import {
  javascript,
  typescript,
} from '@codemirror/legacy-modes/mode/javascript';
import { SiJavascript, SiTypescript } from '@icons-pack/react-simple-icons';
import { CornerDownRight } from 'lucide-react';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/v3/toggle-group';
import {
  ExampleCode,
  ExampleHeader,
} from '@/features/orgs/projects/common/components/Quickstart';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { HTTP_METHOD_TEXT_CLASSES } from '@/features/orgs/projects/serverless-functions/constants';

import { cn } from '@/lib/utils';

import { getFunctionsServiceUrl } from '@/utils/env';
import type { FunctionExample } from './examples';

const Languages = {
  ts: StreamLanguage.define(typescript),
  js: StreamLanguage.define(javascript),
};

export type Language = keyof typeof Languages;

interface LanguagePickerProps {
  language: Language;
  onLanguageChange: (language: Language) => void;
}

interface FunctionPreviewProps extends LanguagePickerProps {
  example: FunctionExample;
  filename: string;
}

function ExampleRequest({ example }: Pick<FunctionPreviewProps, 'example'>) {
  const isPlatform = useIsPlatform();
  const localUrl = isPlatform
    ? 'https://local.functions.local.nhost.run/v1'
    : getFunctionsServiceUrl();
  const url = `${localUrl.replace(/\/$/, '')}/${example.slug}${example.query ?? ''}`;
  const curl = `curl '${url}'${example.payload ? ` --json '${example.payload}'` : ''}`;
  const method = example.payload ? 'POST' : 'GET';

  return (
    <div className="space-y-2 border-t bg-muted/40 px-4 py-4 sm:px-5">
      <div className="flex items-center justify-between gap-2">
        <p className="font-medium text-muted-foreground text-sm-">
          Example request
        </p>
        <CopyToClipboardButton
          title="local cURL command"
          textToCopy={curl}
          className="-my-1 h-7 px-2 text-xs md:h-7 [&_svg]:size-3.5"
        >
          Copy cURL
        </CopyToClipboardButton>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-sm-">
        <span className={cn('font-medium', HTTP_METHOD_TEXT_CLASSES[method])}>
          {method}
        </span>
        <code>
          /v1/{example.slug}
          {example.query}
        </code>
        {example.payload && <code>{example.payload}</code>}
      </div>
      <div className="flex flex-wrap items-center gap-2 font-mono text-sm-">
        <CornerDownRight
          className="size-3.5 text-muted-foreground"
          aria-hidden
        />
        <span className="font-medium text-success">200 OK</span>
        <code>{example.response}</code>
      </div>
    </div>
  );
}

function LanguagePicker({ language, onLanguageChange }: LanguagePickerProps) {
  return (
    <ToggleGroup
      type="single"
      aria-label="Language"
      value={language}
      onValueChange={(value) => {
        if (value === 'ts' || value === 'js') {
          onLanguageChange(value);
        }
      }}
      className="gap-0 rounded-md bg-foreground/5 p-0.5"
    >
      {(['ts', 'js'] as const).map((lang) => (
        <ToggleGroupItem
          key={lang}
          value={lang}
          aria-label={lang === 'ts' ? 'TypeScript' : 'JavaScript'}
          className="h-7 min-w-8 rounded px-2 text-muted-foreground text-xs data-[state=on]:bg-background data-[state=on]:shadow-raised"
        >
          <span className="hidden sm:inline">
            {lang === 'ts' ? 'TypeScript' : 'JavaScript'}
          </span>
          <span className="uppercase sm:hidden">{lang}</span>
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}

export default function FunctionPreview({
  example,
  ...props
}: FunctionPreviewProps) {
  const isTypeScript = props.language === 'ts';
  const imports = isTypeScript
    ? "import type { Request, Response } from 'express'\n\n"
    : '';
  const params = isTypeScript ? 'req: Request, res: Response' : 'req, res';
  const code = `${imports}export default ${example.async ? 'async ' : ''}(${params}) => {
${example.body}
}`;

  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-xl border shadow-sm">
      <ExampleHeader
        filename={props.filename}
        prefix="functions/"
        code={code}
        copyTitle="code"
        icon={
          props.language === 'ts' ? (
            <SiTypescript
              aria-hidden
              className="size-4 text-blue-600 dark:text-blue-400"
            />
          ) : (
            <SiJavascript
              aria-hidden
              className="size-4 bg-black text-yellow-400"
            />
          )
        }
      >
        <LanguagePicker {...props} />
      </ExampleHeader>
      <ExampleCode
        filename={`functions/${props.filename}`}
        code={code}
        language={Languages[props.language]}
      />
      <ExampleRequest example={example} />
    </div>
  );
}

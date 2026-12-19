import { Activity, ChevronRight, FileText, Wrench } from 'lucide-react';
import { memo, type ReactNode } from 'react';
import { Button } from '@/components/ui/v3/button';
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/v3/collapsible';
import type { PageContext } from '@/features/ask-ai/utils/buildChatMessage';
import type {
  ToolActivity,
  TurnActivity,
} from '@/features/ask-ai/utils/turnActivity';

interface DisclosureProps {
  icon: ReactNode;
  label: string;
  children: ReactNode;
}

function Disclosure({ icon, label, children }: DisclosureProps) {
  return (
    <Collapsible>
      <CollapsibleTrigger asChild>
        <Button
          variant="ghost"
          size="xs"
          className="group h-auto max-w-full justify-start gap-1.5 whitespace-normal px-1 py-1 text-left text-muted-foreground text-xs"
        >
          {icon}
          <span className="min-w-0 [overflow-wrap:anywhere]">{label}</span>
          <ChevronRight className="size-3 group-data-[state=open]:rotate-90" />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent className="mt-1 mb-2 space-y-2 rounded-lg border p-3 text-left text-xs">
        {children}
      </CollapsibleContent>
    </Collapsible>
  );
}

interface FieldsProps {
  rows: [string, string | number | undefined][];
}

function Fields({ rows }: FieldsProps) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
      {rows.map(
        ([label, value]) =>
          value !== undefined &&
          value !== '' && (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="whitespace-pre-wrap tabular-nums [overflow-wrap:anywhere]">
                {value.toLocaleString()}
              </dd>
            </div>
          ),
      )}
    </dl>
  );
}

interface ContextProps {
  context: PageContext;
}

function PageDetails({ context }: ContextProps) {
  return (
    <Disclosure icon={<FileText />} label="Page context">
      <Fields
        rows={[
          ['Page', context.title],
          ['URL', context.url],
          ['Organization', context.organizationSlug],
          ['Organization ID', context.organizationId],
          ['Project', context.projectSubdomain],
          ['Project ID', context.projectId],
          ['Region', context.region],
          ['Time zone', context.timeZone],
          ['Sent', context.timestamp],
        ]}
      />
    </Disclosure>
  );
}

interface PayloadProps {
  label: string;
  text: string;
}

function Payload({ label, text }: PayloadProps) {
  return (
    <div>
      <p className="mb-1 font-medium">{label}</p>
      <pre className="max-h-56 overflow-y-auto overscroll-contain whitespace-pre-wrap rounded-md bg-muted p-2 [overflow-wrap:anywhere]">
        {text}
      </pre>
    </div>
  );
}

function ToolDetails({ name, args, result }: ToolActivity) {
  const denied = result?.type === 'tool_denied';
  const status = denied ? 'Denied' : result ? 'Result received' : 'Requested';
  return (
    <Disclosure icon={<Wrench />} label={`${name} · ${status}`}>
      <Payload label="Arguments" text={args || 'Arguments unavailable'} />
      {result && (
        <Payload
          label={denied ? 'Reason' : 'Result'}
          text={result.content || 'Empty result'}
        />
      )}
    </Disclosure>
  );
}

function ActivityDetails({
  elapsedMs,
  usage,
  context,
  compacted,
  tools,
}: TurnActivity) {
  const label = [
    'Activity',
    !!tools?.length &&
      `${tools.length} tool ${tools.length === 1 ? 'call' : 'calls'}`,
    usage?.reasoningTokens !== undefined &&
      `${usage.reasoningTokens.toLocaleString()} reasoning tokens`,
  ]
    .filter(Boolean)
    .join(' · ');
  return (
    <Disclosure icon={<Activity />} label={label}>
      <Fields
        rows={[
          [
            'First response',
            elapsedMs !== undefined
              ? `${(elapsedMs / 1000).toFixed(1)} s`
              : undefined,
          ],
          ['Input tokens', usage?.inputTokens],
          ['Cached input', usage?.cacheReadTokens],
          ['Output tokens', usage?.outputTokens],
          ['Reasoning tokens', usage?.reasoningTokens],
          ['Messages compacted', compacted],
        ]}
      />
      {context && (
        <>
          <p className="font-medium">Latest context window (tokens)</p>
          <Fields
            rows={[
              ['Window', context.contextWindow],
              ['Estimated input', context.estimatedInputTokens],
              ['Reserved for output', context.reservedOutputTokens],
              ['Available', context.availableTokens],
            ]}
          />
        </>
      )}
      {tools?.map((tool) => (
        <ToolDetails key={tool.toolCallID} {...tool} />
      ))}
    </Disclosure>
  );
}

interface QuestionProps {
  content: string;
  context?: PageContext;
  details?: TurnActivity;
}

function Question({ content, context, details }: QuestionProps) {
  return (
    <div>
      <p className="ml-auto w-fit max-w-[90%] whitespace-pre-wrap rounded-xl bg-muted px-4 py-2 [overflow-wrap:anywhere]">
        {content}
      </p>
      {context && (
        <div className="mt-1 text-right">
          <PageDetails context={context} />
        </div>
      )}
      {details && <ActivityDetails {...details} />}
    </div>
  );
}

export default memo(Question);

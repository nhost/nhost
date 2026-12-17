import Link from 'next/link';
import { useEffect, useRef, useState } from 'react';
import { toast } from 'react-hot-toast';
import { Progress } from '@/components/ui/v3/progress';
import { InfoCard } from '@/features/orgs/projects/common/components/InfoCard';
import { useCheckProvisioning } from '@/features/orgs/projects/common/hooks/useCheckProvisioning';
import { useProject } from '@/features/orgs/projects/hooks/useProject';
import { useInterval } from '@/hooks/useInterval';
import { cn } from '@/lib/utils';
import { getFlagEmoji } from '@/utils/getFlagEmoji';
import { getToastStyleProps } from '@/utils/toast';

// Something to read while the project is set up. They follow the rough order
// of the real work but are written to entertain, not to report progress.
const PHRASES = [
  "Waking up your Postgres database (it's not a morning person)",
  'Teaching Postgres to say hello in GraphQL',
  'Standing up the Hasura GraphQL engine, it stretches first',
  'Wiring GraphQL to your tables, no cables required',
  'Setting up auth so only the right people get in',
  'Hiding the spare key under a very secure doormat',
  'Allocating compute resources and a little optimism',
  'Giving your project some elbow room on the server',
  'Preparing file storage (folders not included)',
  'Making sure files stay exactly where you put them',
  'Warming up serverless functions (they run cold by default)',
  'Convincing the functions to stay warm, against their will',
  'Issuing your SSL certificate (handcrafted by tiny cryptographers)',
  'Counting to ten in binary: 1, 10, 11, 100…',
  'Brewing coffee for the background workers',
  'Politely but firmly asking the servers to hurry',
  'Double checking nobody left the oven on',
  'Running final health checks, fingers crossed',
  'Almost there, good things take a minute',
];

const READY_PHRASE = 'All set, your project is ready (that was fast, right?)';

const SECONDS_PER_PHRASE = 5;

// How long the finished terminal stays on screen before the project opens.
const FINISHED_DELAY_MS = 1500;

// Old school spinner, one frame every 80 ms.
const SPINNER_FRAMES = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'];

function TerminalSpinner() {
  const [frame, setFrame] = useState(0);

  useInterval(
    () => setFrame((value) => (value + 1) % SPINNER_FRAMES.length),
    80,
  );

  return <>{SPINNER_FRAMES[frame]}</>;
}

function formatTime(date: Date) {
  return date.toLocaleTimeString([], { hour12: false });
}

/** Types the text out one character at a time, like a real terminal. */
function TypedText({ text }: { text: string }) {
  const [length, setLength] = useState(0);

  useInterval(
    () => setLength((value) => value + 1),
    length < text.length ? 20 : null,
  );

  return (
    <>
      {text.slice(0, length)}
      <span
        aria-hidden="true"
        className="ml-0.5 inline-block h-[1.1em] w-2 translate-y-[0.2em] animate-cursor-blink bg-emerald-400 shadow-[0_0_6px_rgb(52_211_153/0.6)] motion-reduce:animate-none"
      />
    </>
  );
}

function TerminalLine({
  time,
  status,
  text,
}: {
  time: Date;
  status: 'done' | 'running' | 'ready';
  text: string;
}) {
  return (
    <li
      className={cn(
        'flex gap-3',
        status === 'ready' && 'font-semibold text-emerald-400',
      )}
    >
      <span className="shrink-0 text-zinc-500">[{formatTime(time)}]</span>
      <span
        aria-hidden="true"
        className={cn(
          'w-3 shrink-0 text-center',
          status === 'running' ? 'text-zinc-400' : 'text-emerald-400',
        )}
      >
        {status === 'running' ? <TerminalSpinner /> : '✓'}
      </span>
      <span className="sr-only">{text}</span>
      <span aria-hidden="true" className="min-w-0">
        {status === 'running' ? <TypedText text={text} /> : text}
      </span>
    </li>
  );
}

export interface ApplicationProvisioningProps {
  /**
   * The project is live. The terminal prints its last line and calls
   * `onFinished` a moment later.
   */
  ready?: boolean;
  onFinished?: () => void;
}

function useProgress(
  project: ReturnType<typeof useProject>['project'],
  ready: boolean,
) {
  const [mountedAt] = useState(() => Date.now());
  const [now, setNow] = useState(() => Date.now());
  useInterval(() => setNow(Date.now()), ready ? null : 1000);

  // Counting from when the project was created keeps the terminal in the same
  // place after a page reload. The start only ever moves back in time, so the
  // terminal never clears and starts over.
  const earliestStart = useRef(mountedAt);
  if (project?.createdAt) {
    earliestStart.current = Math.min(
      earliestStart.current,
      new Date(project.createdAt).getTime(),
    );
  }
  const startedAt = earliestStart.current;
  const elapsedSeconds = (now - startedAt) / 1000;

  const visiblePhrases = PHRASES.slice(
    0,
    Math.min(
      PHRASES.length,
      Math.floor(elapsedSeconds / SECONDS_PER_PHRASE) + 1,
    ),
  );
  // A guess: most projects are ready within a minute, so it climbs fast and
  // waits at 95% for the real thing.
  const estimatedProgress = Math.min(
    95,
    Math.round(100 * (1 - Math.exp(-elapsedSeconds / 25))),
  );

  // Once the project is live the bar fills up from wherever it was instead of
  // jumping, and only then the terminal prints its last line.
  const [finalProgress, setFinalProgress] = useState<number | null>(null);

  useEffect(() => {
    if (ready && finalProgress === null) {
      setFinalProgress(estimatedProgress);
    }
  }, [ready, finalProgress, estimatedProgress]);

  useInterval(
    () => setFinalProgress((value) => Math.min(100, (value ?? 0) + 1)),
    finalProgress !== null && finalProgress < 100 ? 12 : null,
  );

  const done = finalProgress === 100;
  const progress = finalProgress ?? estimatedProgress;
  return { now, startedAt, elapsedSeconds, visiblePhrases, done, progress };
}
function useScrollLog() {
  const scrollRef = useRef<HTMLDivElement>(null);
  const logRef = useRef<HTMLOListElement>(null);
  // Like a real terminal: once the window is full, every new line (and every
  // typed character that wraps) pushes the oldest ones up.
  useEffect(() => {
    const scroller = scrollRef.current;
    const log = logRef.current;

    if (!scroller || !log) {
      return undefined;
    }

    const observer = new ResizeObserver(() => {
      scroller.scrollTop = scroller.scrollHeight;
    });
    observer.observe(log);

    return () => observer.disconnect();
  }, []);

  return { scrollRef, logRef };
}
function useFinish(
  done: boolean,
  onFinished: ApplicationProvisioningProps['onFinished'],
) {
  useEffect(() => {
    if (!done || !onFinished) {
      return undefined;
    }

    const timeout = window.setTimeout(() => {
      const toastStyle = getToastStyleProps();
      toast.success('Your project is ready.', {
        style: toastStyle.style,
        ...toastStyle.success,
      });
      onFinished();
    }, FINISHED_DELAY_MS);

    return () => window.clearTimeout(timeout);
  }, [done, onFinished]);
}
function ProjectDetails({
  project,
}: {
  project: ReturnType<typeof useProject>['project'];
}) {
  const region = project?.region;
  return (
    <>
      {project && (
        <div className="grid gap-3 sm:grid-cols-2">
          <InfoCard
            title="Subdomain"
            value={project.subdomain}
            layout="stacked"
          />
          <InfoCard
            title="Region"
            value={region?.name ?? ''}
            layout="stacked"
            disableCopy={!region?.name}
            customValue={
              region?.city && (
                <span className="flex items-center gap-1.5 truncate font-medium text-sm">
                  <span aria-hidden="true">
                    {getFlagEmoji(region.countryCode)}
                  </span>
                  {region.city}
                  <span className="text-muted-foreground">· {region.name}</span>
                </span>
              )
            }
          />
        </div>
      )}
    </>
  );
}
function Terminal({
  state,
  subdomain,
}: {
  state: ReturnType<typeof useProgress>;
  subdomain?: string;
}) {
  const { now, startedAt, done, visiblePhrases } = state;
  const { scrollRef, logRef } = useScrollLog();
  return (
    <div className="overflow-hidden rounded-lg border border-zinc-800 bg-zinc-950 text-zinc-200 shadow-lg">
      <div className="relative flex items-center border-zinc-800 border-b bg-zinc-900 px-4 py-2.5">
        <div aria-hidden="true" className="flex gap-1.5">
          <span className="h-3 w-3 rounded-full bg-[#ff5f57]" />
          <span className="h-3 w-3 rounded-full bg-[#febc2e]" />
          <span className="h-3 w-3 rounded-full bg-[#28c840]" />
        </div>
        <span className="absolute inset-x-0 text-center font-mono text-xs text-zinc-500">
          nhost-provisioner
        </span>
      </div>

      <div className="relative">
        {/* A faint glow on the text, like an old CRT screen. */}
        <div
          ref={scrollRef}
          role="log"
          aria-label="Provisioning progress"
          aria-relevant="additions"
          className="h-96 overflow-y-auto p-4 [text-shadow:0_0_2px_currentColor]"
        >
          <p className="mb-3 font-mono text-sm text-zinc-400">
            <span className="text-emerald-400">$</span> nhost provision{' '}
            {subdomain}
          </p>
          <ol ref={logRef} className="flex flex-col gap-2 font-mono text-sm">
            {visiblePhrases.map((phrase, index) => (
              <TerminalLine
                key={phrase}
                time={new Date(startedAt + index * SECONDS_PER_PHRASE * 1000)}
                status={
                  !done && index === visiblePhrases.length - 1
                    ? 'running'
                    : 'done'
                }
                text={phrase}
              />
            ))}
            {done && (
              <TerminalLine
                time={new Date(now)}
                status="ready"
                text={READY_PHRASE}
              />
            )}
          </ol>
        </div>
        {/* CRT scanlines: a clear line, then a faint black one, all the way
              down. Sits over the text and stays put while it scrolls. */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 bg-[repeating-linear-gradient(to_bottom,transparent_0,transparent_2px,rgb(0_0_0/0.12)_2px,rgb(0_0_0/0.12)_4px)]"
        />
      </div>
    </div>
  );
}
export default function ApplicationProvisioning({
  ready = false,
  onFinished,
}: ApplicationProvisioningProps) {
  const { project } = useProject();
  // Polls the state and refreshes the organization once the project is live.
  useCheckProvisioning();
  const state = useProgress(project, ready);
  const { done, progress, elapsedSeconds } = state;
  useFinish(done, onFinished);
  return (
    <div className="h-full overflow-auto">
      <div className="mx-auto flex w-full max-w-page flex-col gap-6 px-5 py-8">
        <div className="flex flex-col gap-1">
          <h1 className="truncate font-normal text-3xl">{project?.name}</h1>
          <p className="text-muted-foreground">
            {done
              ? 'Your project is ready, opening it now.'
              : 'Setting things up, this takes a minute or two.'}
          </p>
        </div>

        <ProjectDetails project={project} />
        <Terminal state={state} subdomain={project?.subdomain} />
        <div className="flex flex-col gap-2">
          <div className="flex justify-between text-sm">
            <span className="text-muted-foreground">
              {done ? 'Ready' : 'Provisioning'}
            </span>
            <span className="font-medium tabular-nums">{progress}%</span>
          </div>
          <Progress
            value={progress}
            aria-label="Provisioning progress"
            className="h-1.5"
          />
        </div>

        {elapsedSeconds > 180 && !ready && (
          <p className="text-muted-foreground text-sm">
            Taking longer than usual?{' '}
            <Link
              className="font-medium text-primary underline underline-offset-2"
              href="/support"
              target="_blank"
              rel="noopener noreferrer"
            >
              Contact support
            </Link>
          </p>
        )}
      </div>
    </div>
  );
}

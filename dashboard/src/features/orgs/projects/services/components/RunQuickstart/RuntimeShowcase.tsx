import {
  SiDeno,
  SiDocker,
  SiDotnet,
  SiElixir,
  SiGo,
  SiKotlin,
  SiNodedotjs,
  SiOpenjdk,
  SiPhp,
  SiPython,
  SiRuby,
  SiRust,
  SiTypescript,
} from '@icons-pack/react-simple-icons';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { cn } from '@/lib/utils';

const Runtimes = [
  [
    {
      name: 'Python',
      icon: SiPython,
      color: 'text-[#3776AB] dark:text-sky-400',
    },
    { name: 'Rust', icon: SiRust, color: 'text-foreground' },
    {
      name: 'Node.js',
      icon: SiNodedotjs,
      color: 'text-[#539E43] dark:text-green-400',
    },
    { name: 'Ruby', icon: SiRuby, color: 'text-[#CC342D] dark:text-red-400' },
  ],
  [
    { name: 'Go', icon: SiGo, color: 'text-[#00ADD8] scale-125' },
    {
      name: '.NET',
      icon: SiDotnet,
      color: 'text-[#512BD4] dark:text-violet-400',
    },
    { name: 'Docker', icon: SiDocker, color: 'scale-125' },
    {
      name: 'Java',
      icon: SiOpenjdk,
      color: 'text-[#E76F00] dark:text-orange-400',
    },
    {
      name: 'PHP',
      icon: SiPhp,
      color: 'text-[#777BB4] scale-110 dark:text-indigo-300',
    },
  ],
  [
    {
      name: 'Elixir',
      icon: SiElixir,
      color: 'text-[#8847B9] dark:text-purple-400',
    },
    {
      name: 'TypeScript',
      icon: SiTypescript,
      color: 'text-[#3178C6] dark:text-blue-400',
    },
    { name: 'Deno', icon: SiDeno, color: 'text-foreground' },
    {
      name: 'Kotlin',
      icon: SiKotlin,
      color: 'text-[#7F52FF] dark:text-violet-400',
    },
  ],
];

export default function RuntimeShowcase() {
  return (
    <figure
      aria-label="Languages and runtimes"
      className="relative flex w-full flex-col items-center gap-2.5 py-3 lg:gap-3"
    >
      <div
        aria-hidden
        className="pointer-events-none absolute -inset-y-4 inset-x-0 bg-[radial-gradient(hsl(var(--primary)/0.28)_1px,transparent_1px)] [background-size:12px_12px] [mask-image:radial-gradient(ellipse,black_32%,transparent_73%)]"
      />
      {Runtimes.map((row) => (
        <div key={row[0].name} className="relative flex gap-2.5 lg:gap-3.5">
          {row.map(({ name, icon: Icon, color }) => (
            <Tooltip key={name}>
              <TooltipTrigger asChild>
                <span
                  className={cn(
                    'flex size-11 items-center justify-center rounded-xl border bg-background shadow-sm lg:size-[52px] xl:size-14',
                    name === 'Docker' &&
                      'btn-emboss btn-emboss-primary scale-110 border-transparent shadow-md',
                  )}
                >
                  <Icon
                    role="img"
                    aria-label={name}
                    title=""
                    className={cn('size-6 lg:size-7', color)}
                  />
                </span>
              </TooltipTrigger>
              <TooltipContent sideOffset={6}>{name}</TooltipContent>
            </Tooltip>
          ))}
        </div>
      ))}
    </figure>
  );
}

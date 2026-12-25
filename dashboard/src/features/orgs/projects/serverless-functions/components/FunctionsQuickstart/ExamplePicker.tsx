import { ArrowUpRight, BookOpen, ChevronRight } from 'lucide-react';
import type { ReactNode } from 'react';
import { RadioGroup, RadioGroupCard } from '@/components/ui/v3/radio-group';

import { FunctionExamples } from './examples';

interface ExamplePickerProps {
  children: ReactNode;
  value: string;
  onValueChange: (value: string) => void;
}

export default function ExamplePicker({
  value,
  onValueChange,
  children,
}: ExamplePickerProps) {
  return (
    <div className="grid gap-4 lg:grid-cols-[17rem_minmax(0,1fr)] lg:gap-8">
      <div className="contents lg:block">
        <RadioGroup
          aria-label="Function examples"
          value={value}
          onValueChange={onValueChange}
          className="grid-cols-3 gap-1 lg:grid-cols-1 lg:gap-2"
        >
          {FunctionExamples.map(({ name, description, slug, icon: Icon }) => (
            <RadioGroupCard
              key={slug}
              value={slug}
              className="flex-col items-center justify-center gap-1.5 border-transparent bg-transparent px-1 py-3 text-center hover:bg-muted lg:flex-row lg:items-start lg:justify-start lg:gap-3 lg:px-4 lg:py-3 lg:text-left"
            >
              <Icon
                aria-hidden
                className="size-5 shrink-0 text-muted-foreground group-data-[state=checked]:text-primary"
              />
              <span className="flex-1 space-y-1">
                <span className="block font-semibold text-xs group-data-[state=checked]:text-primary xs:text-sm- sm:text-sm lg:text-sm+">
                  {name}
                </span>
                <span className="hidden text-muted-foreground text-sm leading-5 lg:block">
                  {description}
                </span>
              </span>
              <ChevronRight
                aria-hidden
                className="hidden size-4 shrink-0 self-center text-primary opacity-0 group-data-[state=checked]:opacity-100 lg:block"
              />
            </RadioGroupCard>
          ))}
        </RadioGroup>
        <a
          className="order-last ml-1 inline-flex w-fit items-center gap-2 font-medium text-muted-foreground text-sm hover:text-primary lg:mt-4 lg:ml-4"
          href="https://docs.nhost.io/products/functions"
          target="_blank"
          rel="noopener noreferrer"
        >
          <BookOpen className="size-4" aria-hidden />
          Functions docs
          <ArrowUpRight className="size-3.5" aria-hidden />
        </a>
      </div>
      {children}
    </div>
  );
}

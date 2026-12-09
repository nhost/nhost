// biome-ignore lint/style/noExcessiveLinesPerFile: existing violation; split this file when you change it. Never add new suppressions for this rule.
import { CheckIcon, ChevronsUpDownIcon, XIcon } from 'lucide-react';
import {
  type ComponentPropsWithoutRef,
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { Badge } from '@/components/ui/v3/badge';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/v3/command';
import { controlMinHeight, controlText } from '@/components/ui/v3/control';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/v3/popover';
import { cn, isNotEmptyValue } from '@/lib/utils';

interface MultiSelectContextType {
  open: boolean;
  setOpen: (open: boolean) => void;
  selectedValues: Set<string>;
  toggleValue: (value: string) => void;
  items: Map<string, ReactNode>;
  onItemAdded: (value: string, label: ReactNode) => void;
}
const MultiSelectContext = createContext<MultiSelectContextType | null>(null);

function useMultiSelectContext() {
  const context = useContext(MultiSelectContext);
  if (context == null) {
    throw new Error(
      'useMultiSelectContext must be used within a MultiSelectContext',
    );
  }
  return context;
}

export function MultiSelect({
  children,
  values,
  defaultValues,
  onValuesChange,
}: {
  children: ReactNode;
  values?: string[];
  defaultValues?: string[];
  onValuesChange?: (values: string[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const [internalValues, setInternalValues] = useState(
    new Set<string>(defaultValues),
  );
  const [items, setItems] = useState<Map<string, ReactNode>>(new Map());

  const selectedValues = useMemo(
    () => (values ? new Set(values) : internalValues),
    [values, internalValues],
  );

  const toggleValue = useCallback(
    (toggledValue: string) => {
      const newSet = new Set(selectedValues);
      if (newSet.has(toggledValue)) {
        newSet.delete(toggledValue);
      } else {
        newSet.add(toggledValue);
      }
      setInternalValues(newSet);
      onValuesChange?.([...newSet]);
    },
    [onValuesChange, selectedValues],
  );

  const onItemAdded = useCallback((newValue: string, label: ReactNode) => {
    setItems((prev) => {
      if (prev.get(newValue) === label) {
        return prev;
      }
      return new Map(prev).set(newValue, label);
    });
  }, []);

  const value = useMemo(
    () => ({
      open,
      setOpen,
      selectedValues,
      toggleValue,
      items,
      onItemAdded,
    }),
    [open, selectedValues, items, toggleValue, onItemAdded],
  );

  return (
    <MultiSelectContext.Provider value={value}>
      <Popover open={open} onOpenChange={setOpen}>
        {children}
      </Popover>
    </MultiSelectContext.Provider>
  );
}

export function MultiSelectTrigger({
  className,
  children,
  ...props
}: {
  className?: string;
  children?: ReactNode;
} & ComponentPropsWithoutRef<'button'>) {
  const { open } = useMultiSelectContext();

  return (
    <PopoverTrigger asChild>
      <button
        type="button"
        {...props}
        role={props.role ?? 'combobox'}
        aria-expanded={props['aria-expanded'] ?? open}
        className={cn(
          controlMinHeight,
          controlText,
          "flex w-fit items-center justify-between gap-2 overflow-hidden whitespace-nowrap rounded-md border border-input bg-transparent px-3 py-1.5 shadow-xs outline-none transition-[color,box-shadow] focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 data-[placeholder]:text-muted-foreground dark:bg-input/30 dark:aria-invalid:ring-destructive/40 dark:hover:bg-input/50 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='text-'])]:text-muted-foreground [&_svg]:pointer-events-none [&_svg]:shrink-0",
          className,
        )}
      >
        {children}
        <ChevronsUpDownIcon className="size-4 shrink-0 opacity-50" />
      </button>
    </PopoverTrigger>
  );
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export function MultiSelectValue({
  placeholder,
  clickToRemove = true,
  className,
  placeHolderClassName,
  overflowBehavior = 'wrap-when-open',
  ...props
}: {
  placeholder?: string;
  clickToRemove?: boolean;
  overflowBehavior?: 'wrap' | 'wrap-when-open' | 'cutoff';
  placeHolderClassName?: string;
} & Omit<ComponentPropsWithoutRef<'div'>, 'children'>) {
  const { selectedValues, toggleValue, items, open } = useMultiSelectContext();
  const [overflowAmount, setOverflowAmount] = useState(0);
  const valueRef = useRef<HTMLDivElement | null>(null);
  const overflowRef = useRef<HTMLDivElement | null>(null);
  const resizeObserverRef = useRef<ResizeObserver | null>(null);

  const shouldWrap =
    overflowBehavior === 'wrap' ||
    (overflowBehavior === 'wrap-when-open' && open);

  const checkOverflow = useCallback(() => {
    if (valueRef.current == null) {
      return;
    }

    const containerElement = valueRef.current;
    const overflowElement = overflowRef.current;
    const selectedItems = containerElement.querySelectorAll<HTMLElement>(
      '[data-selected-item]',
    );

    if (overflowElement != null) {
      overflowElement.style.display = 'none';
    }
    selectedItems.forEach((child) => {
      child.style.removeProperty('display');
    });
    let amount = 0;
    for (let i = selectedItems.length - 1; i >= 0; i--) {
      const child = selectedItems[i];
      if (containerElement.scrollWidth <= containerElement.clientWidth) {
        break;
      }
      amount = selectedItems.length - i;
      child.style.display = 'none';
      overflowElement?.style.removeProperty('display');
    }
    setOverflowAmount(amount);
  }, []);

  // biome-ignore lint/correctness/useExhaustiveDependencies: Shadcn component
  useLayoutEffect(() => {
    checkOverflow();
  }, [selectedValues, checkOverflow, shouldWrap]);

  const handleResize = useCallback(
    (node: HTMLDivElement) => {
      if (isNotEmptyValue(node)) {
        valueRef.current = node;

        resizeObserverRef.current = new ResizeObserver(checkOverflow);
        resizeObserverRef.current.observe(node);
      } else {
        resizeObserverRef.current?.disconnect();
        resizeObserverRef.current = null;
        valueRef.current = null;
      }
    },
    [checkOverflow],
  );

  if (selectedValues.size === 0 && placeholder) {
    return (
      <span
        className={cn(
          'min-w-0 overflow-hidden font-normal text-muted-foreground',
          placeHolderClassName,
        )}
      >
        {placeholder}
      </span>
    );
  }

  return (
    <div
      {...props}
      ref={handleResize}
      className={cn(
        'flex w-full gap-1.5 overflow-hidden',
        shouldWrap && 'h-full flex-wrap',
        className,
      )}
    >
      {[...selectedValues]
        .filter((value) => items.has(value))
        .map((value) => (
          <Badge
            variant="outline"
            data-selected-item
            className="group flex items-center gap-1"
            data-testid={items.get(value)}
            key={value}
            onClick={
              clickToRemove
                ? (e) => {
                    e.stopPropagation();
                    toggleValue(value);
                  }
                : undefined
            }
          >
            {items.get(value)}
            {clickToRemove && (
              <XIcon
                className="size-2 text-muted-foreground group-hover:text-destructive"
                data-testid={`${items.get(value)}-remove`}
              />
            )}
          </Badge>
        ))}
      <Badge
        style={{
          display: overflowAmount > 0 && !shouldWrap ? 'block' : 'none',
        }}
        variant="outline"
        ref={overflowRef}
      >
        +{overflowAmount}
      </Badge>
    </div>
  );
}

export function MultiSelectContent({
  search = true,
  children,
  contentClassName,
  ...props
}: {
  search?: boolean | { placeholder?: string; emptyMessage?: string };
  children: ReactNode;
  contentClassName?: string;
} & Omit<ComponentPropsWithoutRef<typeof Command>, 'children'>) {
  const canSearch = typeof search === 'object' ? true : search;

  return (
    <>
      <div style={{ display: 'none' }}>
        <Command>
          <CommandList>{children}</CommandList>
        </Command>
      </div>
      <PopoverContent
        className={cn(
          'min-w-[var(--radix-popover-trigger-width)] p-0',
          contentClassName,
        )}
      >
        <Command {...props}>
          {canSearch ? (
            <CommandInput
              placeholder={
                typeof search === 'object' ? search.placeholder : undefined
              }
            />
          ) : (
            // biome-ignore lint/a11y/noAutofocus: shadcn component
            <button type="button" autoFocus className="sr-only" />
          )}
          <CommandList>
            {canSearch && (
              <CommandEmpty>
                {typeof search === 'object' ? search.emptyMessage : undefined}
              </CommandEmpty>
            )}
            {children}
          </CommandList>
        </Command>
      </PopoverContent>
    </>
  );
}

export function MultiSelectItem({
  value,
  children,
  badgeLabel,
  onSelect,
  ...props
}: {
  badgeLabel?: ReactNode;
  value: string;
} & Omit<ComponentPropsWithoutRef<typeof CommandItem>, 'value'>) {
  const { toggleValue, selectedValues, onItemAdded } = useMultiSelectContext();
  const isSelected = selectedValues.has(value);

  useEffect(() => {
    onItemAdded(value, badgeLabel ?? children);
  }, [value, children, onItemAdded, badgeLabel]);

  return (
    <CommandItem
      {...props}
      value={value}
      onSelect={(v) => {
        toggleValue(v);
        onSelect?.(v);
      }}
    >
      <CheckIcon
        className={cn('mr-2 size-4', isSelected ? 'opacity-100' : 'opacity-0')}
      />
      {children}
    </CommandItem>
  );
}

export function MultiSelectGroup(
  props: ComponentPropsWithoutRef<typeof CommandGroup>,
) {
  return <CommandGroup {...props} />;
}

export function MultiSelectSeparator(
  props: ComponentPropsWithoutRef<typeof CommandSeparator>,
) {
  return <CommandSeparator {...props} />;
}

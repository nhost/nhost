import React from 'react';
import { Input } from '@/components/ui/v3/input';
import { cn } from '@/lib/utils';
import {
  copyDate,
  getArrowByType,
  getDateByType,
  type Period,
  setDateByType,
  type TimePickerType,
} from './time-picker-utils';

export interface TimePickerInputProps
  extends React.InputHTMLAttributes<HTMLInputElement> {
  picker: TimePickerType;
  date: Date | undefined;
  setDate: (date: Date) => void;
  period?: Period;
  onRightFocus?: () => void;
  onLeftFocus?: () => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
function TimePickerInput({
  className,
  type = 'tel',
  value,
  id,
  name,
  date: dateProp,
  setDate,
  onChange,
  onKeyDown,
  picker,
  period,
  onLeftFocus,
  onRightFocus,
  ref,
  ...props
}: TimePickerInputProps & { ref?: React.Ref<HTMLInputElement> }) {
  // Without a date, start from midnight today, fixed for this instance so
  // the memoized value below doesn't recompute on every render.
  const date = React.useMemo(
    () => dateProp ?? new Date(new Date().setHours(0, 0, 0, 0)),
    [dateProp],
  );
  const [flag, setFlag] = React.useState<boolean>(false);
  const [prevIntKey, setPrevIntKey] = React.useState<string>('0');

  /**
   * allow the user to enter the second digit within 2 seconds
   * otherwise start again with entering first digit
   */
  React.useEffect(() => {
    if (flag) {
      const timer = setTimeout(() => {
        setFlag(false);
      }, 2000);

      return () => clearTimeout(timer);
    }
  }, [flag]);

  const calculatedValue = React.useMemo(
    () => getDateByType(date, picker),
    [date, picker],
  );

  const calculateNewValue = (key: string) => {
    /*
     * If picker is '12hours' and the first digit is 0, then the second digit is automatically set to 1.
     * The second entered digit will break the condition and the value will be set to 10-12.
     */
    if (picker === '12hours') {
      if (flag && calculatedValue.slice(1, 2) === '1' && prevIntKey === '0') {
        return `0${key}`;
      }
    }

    return !flag ? `0${key}` : calculatedValue.slice(1, 2) + key;
  };

  // biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Tab') {
      return;
    }
    e.preventDefault();
    if (e.key === 'ArrowRight') {
      onRightFocus?.();
    }
    if (e.key === 'ArrowLeft') {
      onLeftFocus?.();
    }
    if (['ArrowUp', 'ArrowDown'].includes(e.key)) {
      const step = e.key === 'ArrowUp' ? 1 : -1;
      const newValue = getArrowByType(calculatedValue, step, picker);
      if (flag) {
        setFlag(false);
      }

      const tempDate = copyDate(date);
      setDate(setDateByType(tempDate, newValue, picker, period));
    }
    if (e.key >= '0' && e.key <= '9') {
      if (picker === '12hours') {
        setPrevIntKey(e.key);
      }

      const newValue = calculateNewValue(e.key);
      if (flag) {
        onRightFocus?.();
      }
      setFlag((prev) => !prev);
      const tempDate = copyDate(date);
      setDate(setDateByType(tempDate, newValue, picker, period));
    }
  };

  return (
    <Input
      ref={ref}
      id={id || picker}
      name={name || picker}
      className={cn(
        'w-12 text-center font-mono text-base tabular-nums focus:bg-accent focus:text-accent-foreground md:text-base [&::-webkit-inner-spin-button]:appearance-none',
        className,
      )}
      value={value || calculatedValue}
      onChange={(e) => {
        e.preventDefault();
        onChange?.(e);
      }}
      type={type}
      inputMode="decimal"
      onKeyDown={(e) => {
        onKeyDown?.(e);
        handleKeyDown(e);
      }}
      {...props}
    />
  );
}

export { TimePickerInput };

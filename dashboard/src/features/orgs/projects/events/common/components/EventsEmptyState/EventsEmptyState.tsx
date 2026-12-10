import { CalendarDays } from 'lucide-react';
import type { ComponentProps } from 'react';
import { EmptyState } from '@/components/common/EmptyState';

export type EventsEmptyStateProps = ComponentProps<typeof EmptyState>;

export default function EventsEmptyState(props: EventsEmptyStateProps) {
  return <EmptyState icon={CalendarDays} {...props} />;
}

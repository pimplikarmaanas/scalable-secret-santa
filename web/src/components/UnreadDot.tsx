import { cn } from '../lib/cn';

/**
 * The red dot for unread messages. `label` is read out by screen readers in
 * place of the dot, e.g. "new messages".
 */
export function UnreadDot({ label = 'new messages', className }: { label?: string; className?: string }) {
  return (
    <span className={cn('inline-block size-2.5 shrink-0 rounded-full bg-primary ring-2 ring-surface', className)}>
      <span className="sr-only">{`, ${label}`}</span>
    </span>
  );
}

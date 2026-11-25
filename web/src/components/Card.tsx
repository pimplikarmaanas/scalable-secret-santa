import type { ElementType, HTMLAttributes, ReactNode } from 'react';
import { cn } from '../lib/cn';

/**
 * The hand-drawn card. `night` is the snowy-sky card used for the draw and
 * party (cream text in both themes). `lifted` adds the offset ink shadow.
 */
export function Card({ as: Tag = 'div', night, lifted, className, children, ...rest }: HTMLAttributes<HTMLElement> & {
  as?: ElementType;
  night?: boolean;
  lifted?: boolean;
  children?: ReactNode;
}) {
  return (
    <Tag
      className={cn(
        'flex flex-col gap-[18px] rounded-card border-2 p-6',
        night ? 'border-night-border bg-night text-night-ink' : 'border-card-border bg-surface',
        lifted && 'shadow-card',
        className,
      )}
      {...rest}
    >
      {children}
    </Tag>
  );
}

/** "1 The event": a numbered section heading, as on Create event. */
export function StepHeading({ n, id, children }: { n: number; id?: string; children: ReactNode }) {
  return (
    <h2 id={id} className="m-0 flex items-center gap-2.5 font-head text-[24px] font-semibold">
      <span className="flex size-[34px] items-center justify-center rounded-full border-2 border-ink bg-primary text-[17px] text-white">{n}</span>
      {children}
    </h2>
  );
}

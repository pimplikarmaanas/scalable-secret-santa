import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { Icon, type IconName } from './Icon';

export type Tone = 'pine' | 'gold' | 'red' | 'plain';

const chipTones: Record<Tone | 'dashed', string> = {
  pine: 'bg-pine-soft text-pine',
  gold: 'bg-gold-soft text-gold-text',
  red: 'bg-primary-soft text-primary-text',
  plain: 'bg-surface2 text-muted',
  dashed: 'bg-transparent text-muted border-2 border-dashed border-line py-[3px] px-[9px]',
};

/** A small rounded status label: "Opened link", "Ready · 1:12", "Not invited". */
export function Chip({ tone = 'plain', icon, className, children }: {
  tone?: Tone | 'dashed';
  icon?: IconName;
  className?: string;
  children: ReactNode;
}) {
  return (
    <span className={cn('inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-[5px] text-[13px] font-extrabold', chipTones[tone], className)}>
      {icon && <Icon name={icon} size={14} strokeWidth={2.2} />}
      {children}
    </span>
  );
}

const noticeTones: Record<Tone, string> = {
  pine: 'bg-pine-soft text-pine font-extrabold items-center',
  gold: 'bg-gold-soft text-gold-ink',
  red: 'bg-primary-soft text-primary-text',
  plain: 'bg-surface2 text-ink',
};

const noticeIcons: Record<Tone, IconName> = { pine: 'check', gold: 'info', red: 'alert', plain: 'lock' };

/**
 * A rounded note in the flow of the page: success after an action (pine,
 * role=status), a heads-up (gold), a problem (red, role=alert), privacy (plain).
 */
export function Notice({ tone = 'gold', icon, className, children }: {
  tone?: Tone;
  icon?: IconName | null;
  className?: string;
  children: ReactNode;
}) {
  const role = tone === 'pine' ? 'status' : tone === 'red' ? 'alert' : undefined;
  const ic = icon === null ? null : icon ?? noticeIcons[tone];
  return (
    <p role={role} className={cn('m-0 flex items-start gap-2.5 rounded-2xl px-4 py-3 text-[15px] leading-[1.45]', noticeTones[tone], className)}>
      {ic && <Icon name={ic} size={18} className="mt-0.5" strokeWidth={tone === 'pine' ? 2.4 : 2} />}
      <span>{children}</span>
    </p>
  );
}

/** A spinning ring for "working on it". */
export function Spinner({ size = 18, className, label }: { size?: number; className?: string; label?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2.5} strokeLinecap="round"
      className={cn('animate-spin', className)} role={label ? 'status' : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
      <path d="M21 12a9 9 0 1 1-9-9" />
    </svg>
  );
}

/** A pulsing placeholder block while something loads. */
export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden="true" className={cn('animate-shimmer rounded-input bg-skeleton', className)} />;
}

/** A whole-area loading state with a spoken label. */
export function Loading({ label = 'Loading…', className }: { label?: string; className?: string }) {
  return (
    <div role="status" className={cn('flex items-center justify-center gap-3 py-16 font-extrabold text-muted', className)}>
      <Spinner size={22} />
      {label}
    </div>
  );
}

/** The dashed "nothing here yet" box, with optional art and an action. */
export function EmptyState({ art, title, children, action, className, level }: {
  art?: ReactNode;
  title: string;
  /** When it's the whole page, its title is the page's heading. */
  level?: 1 | 2;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn('flex flex-col items-center gap-2 rounded-card border-2 border-dashed border-line px-3 py-5 text-center', className)}>
      {art}
      {level === 1 ? <h1 className="m-0 font-head text-[22px] font-semibold">{title}</h1>
        : level === 2 ? <h2 className="m-0 font-head text-[18px] font-semibold">{title}</h2>
          : <strong className="font-head text-[18px] font-semibold">{title}</strong>}
      {children && <span className="max-w-[340px] text-[14px] leading-[1.45] text-muted">{children}</span>}
      {action}
    </div>
  );
}


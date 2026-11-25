import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { Icon, type IconName } from './Icon';

interface Option<T extends string> {
  value: T;
  label: ReactNode;
  icon?: IconName;
}

const track = 'grid grid-cols-2 rounded-full bg-surface2 p-1';
const pill = (on: boolean) =>
  cn('flex min-h-11 items-center justify-center gap-2 rounded-full border-2 px-3 text-[15px] font-extrabold text-ink',
    on ? 'border-ink bg-surface' : 'border-transparent bg-transparent');

/** A two-way choice inside a form: "In person / Virtual". Buttons with aria-pressed. */
export function Segmented<T extends string>({ value, options, onChange, label, className }: {
  value: T;
  options: [Option<T>, Option<T>];
  onChange: (v: T) => void;
  label: string;
  className?: string;
}) {
  return (
    <div role="group" aria-label={label} className={cn(track, 'max-w-[360px]', className)}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={value === o.value} onClick={() => onChange(o.value)} className={cn(pill(value === o.value), 'min-h-[46px]')}>
          {o.icon && <Icon name={o.icon} size={18} />}
          {o.label}
        </button>
      ))}
    </div>
  );
}

/** Switches between two views: "To Jordan / From my Santa". Real tabs (arrow keys move). */
export function Tabs<T extends string>({ value, options, onChange, label, idPrefix, className }: {
  value: T;
  options: [Option<T>, Option<T>];
  onChange: (v: T) => void;
  label: string;
  /** Tab i controls the element with id `${idPrefix}-panel-${value}`. */
  idPrefix: string;
  className?: string;
}) {
  const move = (dir: 1 | -1) => {
    const i = options.findIndex((o) => o.value === value);
    const next = options[(i + dir + options.length) % options.length];
    onChange(next.value);
    document.getElementById(`${idPrefix}-tab-${next.value}`)?.focus();
  };
  return (
    <div role="tablist" aria-label={label} className={cn(track, className)}
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight') { e.preventDefault(); move(1); }
        if (e.key === 'ArrowLeft') { e.preventDefault(); move(-1); }
      }}>
      {options.map((o) => (
        <button key={o.value} type="button" role="tab" id={`${idPrefix}-tab-${o.value}`} aria-selected={value === o.value}
          aria-controls={`${idPrefix}-panel-${o.value}`} tabIndex={value === o.value ? 0 : -1}
          onClick={() => onChange(o.value)} className={pill(value === o.value)}>
          {o.icon && <Icon name={o.icon} size={18} />}
          {o.label}
        </button>
      ))}
    </div>
  );
}

/** An on/off switch (Additions B: "Ask everyone for a video"). */
export function Switch({ checked, onChange, labelledBy, describedBy, label }: {
  checked: boolean;
  onChange: (v: boolean) => void;
  labelledBy?: string;
  describedBy?: string;
  label?: string;
}) {
  return (
    <button type="button" role="switch" aria-checked={checked} aria-labelledby={labelledBy} aria-describedby={describedBy} aria-label={label}
      onClick={() => onChange(!checked)}
      className={cn('relative h-[34px] w-[58px] shrink-0 rounded-full border-2 border-ink p-0 transition-colors', checked ? 'bg-pine' : 'bg-surface2')}>
      <span aria-hidden="true" className={cn('absolute top-[3px] size-6 rounded-full border-2 border-ink bg-surface transition-[left]', checked ? 'left-[27px]' : 'left-[3px]')} />
    </button>
  );
}

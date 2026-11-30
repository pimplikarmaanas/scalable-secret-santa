import { useEffect, useId, useRef, useState } from 'react';
import { cn } from '../lib/cn';
import { useThemeChoice, type ThemeChoice } from '../lib/theme';
import { Icon, type IconName } from './Icon';

const options: Array<{ value: ThemeChoice; label: string; icon: IconName }> = [
  { value: 'system', label: 'System', icon: 'monitor' },
  { value: 'light', label: 'Light', icon: 'sun' },
  { value: 'dark', label: 'Dark', icon: 'moon' },
];

const MENU_WIDTH = 160; // w-40
const EDGE_GAP = 8;

/**
 * The sun/moon button in every header. Opens a small menu: System (follow
 * the device, the default), Light, Dark.
 */
export function ThemeToggle({ className }: { className?: string }) {
  const [choice, setChoice] = useThemeChoice();
  const [open, setOpen] = useState(false);
  // Which edge the menu lines up with. It opens leftwards from the button's
  // right edge, unless that would run off the screen (the button sits at the
  // left when a phone-width header wraps), then rightwards instead.
  const [alignLeft, setAlignLeft] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const items = useRef<Array<HTMLButtonElement | null>>([]);
  const menuId = useId();
  const current = options.find((o) => o.value === choice) ?? options[0];

  // Close on a click elsewhere.
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!wrap.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener('pointerdown', away);
    return () => document.removeEventListener('pointerdown', away);
  }, [open]);

  // Focus the chosen option when the menu opens.
  useEffect(() => {
    if (open) items.current[options.findIndex((o) => o.value === choice)]?.focus();
  }, [open, choice]);

  const close = () => {
    setOpen(false);
    wrap.current?.querySelector<HTMLButtonElement>('button')?.focus();
  };

  return (
    <div ref={wrap} className={cn('relative', className)}
      onKeyDown={(e) => {
        if (!open) return;
        const i = items.current.findIndex((el) => el === document.activeElement);
        if (e.key === 'Escape') { e.preventDefault(); close(); }
        if (e.key === 'ArrowDown') { e.preventDefault(); items.current[(i + 1) % options.length]?.focus(); }
        if (e.key === 'ArrowUp') { e.preventDefault(); items.current[(i - 1 + options.length) % options.length]?.focus(); }
        if (e.key === 'Tab') setOpen(false);
      }}>
      <button type="button" aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined}
        aria-label={`Theme: ${current.label}`} onClick={(e) => {
          if (!open) setAlignLeft(e.currentTarget.getBoundingClientRect().right < MENU_WIDTH + EDGE_GAP);
          setOpen((o) => !o);
        }}
        className="flex size-11 items-center justify-center rounded-full text-ink hover:bg-surface2">
        <Icon name={current.icon} size={20} />
      </button>
      {open && (
        <div id={menuId} role="menu" aria-label="Theme"
          className={cn('absolute top-full z-30 mt-1.5 flex w-40', alignLeft ? 'left-0' : 'right-0',
            'animate-pop flex-col gap-0.5 rounded-card border-2 border-ink bg-surface p-1.5 shadow-card')}>
          {options.map((o, i) => {
            const on = o.value === choice;
            return (
              <button key={o.value} ref={(el) => { items.current[i] = el; }} type="button" role="menuitemradio" aria-checked={on}
                onClick={() => { setChoice(o.value); close(); }}
                className={cn('flex min-h-11 items-center gap-2.5 rounded-input px-3 text-left text-[15px] font-extrabold text-ink',
                  on ? 'bg-surface2' : 'hover:bg-surface2')}>
                <Icon name={o.icon} size={18} />
                <span className="flex-1">{o.label}</span>
                {on && <Icon name="check" size={16} strokeWidth={2.4} className="text-pine" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

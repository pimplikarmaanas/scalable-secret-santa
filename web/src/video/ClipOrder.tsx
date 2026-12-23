import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import type { RevealSantee } from '../api/types';
import { Icon } from '../components/Icon';
import { cn } from '../lib/cn';
import { duration } from '../lib/format';

const storeKey = (eventId: string) => `flockmas.supercutOrder.${eventId}`;

function saved(eventId: string): string[] {
  try {
    const ids = JSON.parse(localStorage.getItem(storeKey(eventId)) ?? '[]');
    return Array.isArray(ids) ? ids.filter((id) => typeof id === 'string') : [];
  } catch {
    return [];
  }
}

/**
 * The host's play order for the supercut, kept on this device until they start it. Starts as the reveal page's order
 * (by santee name); clips missing from a saved order go at the end in that order.
 */
export function useClipOrder(eventId: string, clips: RevealSantee[]): {
  order: RevealSantee[]; plain: boolean; setOrder: (c: RevealSantee[]) => void; resetOrder: () => void;
} {
  const [ids, setIds] = useState(() => saved(eventId));
  const byId = new Map(clips.map((c) => [c.santeeId, c]));
  const ordered = ids.flatMap((id) => byId.get(id) ?? []);
  const placed = new Set(ordered.map((c) => c.santeeId));
  ordered.push(...clips.filter((c) => !placed.has(c.santeeId)));

  const set = (next: RevealSantee[]) => {
    const nextIds = next.map((c) => c.santeeId);
    setIds(nextIds);
    localStorage.setItem(storeKey(eventId), JSON.stringify(nextIds));
  };
  const reset = () => {
    setIds([]);
    localStorage.removeItem(storeKey(eventId));
  };
  return { order: ordered, plain: ordered.every((c, i) => c === clips[i]), setOrder: set, resetOrder: reset };
}

function Grip() {
  return (
    <svg width="14" height="20" viewBox="0 0 14 20" fill="currentColor" aria-hidden="true">
      {[3, 10, 17].flatMap((y) => [<circle key={`a${y}`} cx="4" cy={y} r="1.8" />, <circle key={`b${y}`} cx="10" cy={y} r="1.8" />])}
    </svg>
  );
}

export function ClipOrder({ clips, plain, onChange, onReset, disabled }: {
  clips: RevealSantee[];
  plain: boolean;
  onChange: (c: RevealSantee[]) => void;
  onReset: () => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [dragId, setDragId] = useState<string | null>(null);
  const [said, setSaid] = useState('');
  const list = useRef<HTMLOListElement>(null);

  const move = (from: number, to: number, announce = true) => {
    if (to < 0 || to >= clips.length || to === from) return;
    const next = clips.slice();
    const [c] = next.splice(from, 1);
    next.splice(to, 0, c);
    onChange(next);
    if (announce) setSaid(`${c.santeeName}'s video moved to ${to + 1} of ${clips.length}.`);
  };

  const down = (e: PointerEvent<HTMLButtonElement>, id: string) => {
    if (disabled || e.button !== 0) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragId(id);
  };
  const drag = (e: PointerEvent<HTMLButtonElement>) => {
    if (!dragId || !list.current) return;
    const rows = [...list.current.children] as HTMLElement[];
    const from = clips.findIndex((c) => c.santeeId === dragId);
    let to = rows.findIndex((r) => { const b = r.getBoundingClientRect(); return e.clientY < b.top + b.height / 2; });
    if (to === -1) to = rows.length - 1;
    else if (to > from) to -= 1;
    move(from, to, false);
  };
  const drop = () => {
    if (!dragId) return;
    const i = clips.findIndex((c) => c.santeeId === dragId);
    if (i >= 0) setSaid(`${clips[i].santeeName}'s video moved to ${i + 1} of ${clips.length}.`);
    setDragId(null);
  };
  const key = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      e.preventDefault();
      move(i, e.key === 'ArrowUp' ? i - 1 : i + 1);
    }
  };

  const first = clips.slice(0, 3).map((c) => c.santeeName).join(', ');
  return (
    <div className="flex flex-col gap-2.5 rounded-2xl bg-surface px-3.5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <div className="flex min-w-0 flex-col">
          <span className="text-[15px] font-extrabold">Play order{plain ? ': A–Z by santee' : ': your order'}</span>
          {!open && <span className="truncate text-[13px] text-muted">{first}{clips.length > 3 && `, and ${clips.length - 3} more`}</span>}
        </div>
        <div className="flex items-center gap-1">
          {open && !plain && (
            <button type="button" onClick={() => { onReset(); setSaid('Back to A–Z by santee.'); }} disabled={disabled}
              className="min-h-11 px-2 text-[14px] font-extrabold text-muted underline">Reset to A–Z</button>
          )}
          <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} aria-controls="clip-order"
            className="inline-flex min-h-11 items-center gap-1.5 px-2 text-[14px] font-extrabold text-primary-text">
            {open ? 'Done' : 'Change order'}<Icon name={open ? 'chevronUp' : 'chevronDown'} size={16} />
          </button>
        </div>
      </div>
      {open && (
        <>
          <span className="text-[13px] text-muted">Drag a video by its handle, or use the arrows.</span>
          <ol id="clip-order" ref={list} aria-label="Supercut play order" className="m-0 flex list-none flex-col gap-1.5 p-0">
            {clips.map((c, i) => (
              <li key={c.santeeId}
                className={cn('flex items-center gap-2 rounded-[12px] border-2 bg-paper py-1 pr-1 pl-0.5',
                  dragId === c.santeeId ? 'border-primary shadow-card' : 'border-card-border')}>
                <button type="button" aria-label={`Move ${c.santeeName}'s video, ${i + 1} of ${clips.length}. Use the arrow keys.`}
                  onPointerDown={(e) => down(e, c.santeeId)} onPointerMove={drag} onPointerUp={drop} onPointerCancel={drop}
                  onKeyDown={(e) => key(e, i)} disabled={disabled}
                  className={cn('flex size-11 shrink-0 touch-none items-center justify-center text-muted', dragId === c.santeeId ? 'cursor-grabbing' : 'cursor-grab')}>
                  <Grip />
                </button>
                <span className="w-6 shrink-0 text-center text-[14px] font-extrabold text-muted">{i + 1}</span>
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-[15px] font-extrabold">{c.santeeName}</span>
                  <span className="truncate text-[13px] text-muted">{c.santaName ? `from ${c.santaName} · ` : ''}{duration(c.video?.durationSec ?? 0)}</span>
                </span>
                <button type="button" aria-label={`Move ${c.santeeName}'s video up`} disabled={disabled || i === 0} onClick={() => move(i, i - 1)}
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-ink disabled:opacity-30">
                  <Icon name="chevronUp" size={20} />
                </button>
                <button type="button" aria-label={`Move ${c.santeeName}'s video down`} disabled={disabled || i === clips.length - 1} onClick={() => move(i, i + 1)}
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-ink disabled:opacity-30">
                  <Icon name="chevronDown" size={20} />
                </button>
              </li>
            ))}
          </ol>
        </>
      )}
      <span aria-live="polite" className="sr-only">{said}</span>
    </div>
  );
}

import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import type { RevealSantee } from '../api/types';
import { Icon } from '../components/Icon';
import { cn } from '../lib/cn';
import { duration } from '../lib/format';

/** az: by santee name (the reveal page's order). chain: along the gift chain from a chosen first pair. custom: dragged. */
export type OrderMode = 'az' | 'chain' | 'custom';

interface Saved { mode: OrderMode; start?: string; ids: string[] }

const storeKey = (eventId: string) => `flockmas.supercutOrder.${eventId}`;

function load(eventId: string): Saved {
  try {
    const v = JSON.parse(localStorage.getItem(storeKey(eventId)) ?? 'null');
    if (Array.isArray(v)) return { mode: 'custom', ids: v.filter((id) => typeof id === 'string') }; // saved before modes
    if (v && ['az', 'chain', 'custom'].includes(v.mode)) {
      return { mode: v.mode, start: typeof v.start === 'string' ? v.start : undefined, ids: Array.isArray(v.ids) ? v.ids : [] };
    }
  } catch { /* fall through */ }
  return { mode: 'az', ids: [] };
}

const label = (c: RevealSantee) => `${c.santaName ?? 'Their Secret Santa'} → ${c.santeeName}`;

/**
 * Follows the gift chain from the pair for santee `start`: after Alice → Dev comes Dev's video, Dev → Kara. Pairs with
 * no usable video are skipped and the chain carries on. The draw makes one loop, so this reaches everyone; any clip it
 * can't reach (no santa ID) goes at the end in A–Z order.
 */
export function chainOrder(all: RevealSantee[], clips: RevealSantee[], start: string): RevealSantee[] {
  const bySanta = new Map(all.filter((s) => s.santaId).map((s) => [s.santaId!, s]));
  const isClip = new Set(clips.map((c) => c.santeeId));
  const out: RevealSantee[] = [];
  const seen = new Set<string>();
  for (let cur = all.find((s) => s.santeeId === start); cur && !seen.has(cur.santeeId); cur = bySanta.get(cur.santeeId)) {
    seen.add(cur.santeeId);
    if (isClip.has(cur.santeeId)) out.push(cur);
  }
  return [...out, ...clips.filter((c) => !seen.has(c.santeeId))];
}

/**
 * The host's play order for the supercut, kept on this device until they start it. `all` is every pair from the reveal
 * list (to follow the chain through pairs with no video); `clips` the ones with a video, in A–Z order.
 */
export function useClipOrder(eventId: string, all: RevealSantee[], clips: RevealSantee[]) {
  const [saved, setSaved] = useState(() => load(eventId));
  const save = (next: Saved) => {
    setSaved(next);
    if (next.mode === 'az') localStorage.removeItem(storeKey(eventId));
    else localStorage.setItem(storeKey(eventId), JSON.stringify(next));
  };

  const start = saved.start && clips.some((c) => c.santeeId === saved.start) ? saved.start : clips[0]?.santeeId;
  let order = clips;
  if (saved.mode === 'chain' && start) order = chainOrder(all, clips, start);
  if (saved.mode === 'custom') {
    const byId = new Map(clips.map((c) => [c.santeeId, c]));
    order = saved.ids.flatMap((id) => byId.get(id) ?? []);
    const placed = new Set(order.map((c) => c.santeeId));
    order = [...order, ...clips.filter((c) => !placed.has(c.santeeId))];
  }

  return {
    order,
    mode: saved.mode,
    start,
    setMode: (mode: OrderMode) => save({ mode, start, ids: order.map((c) => c.santeeId) }),
    setStart: (id: string) => save({ mode: 'chain', start: id, ids: [] }),
    setCustom: (next: RevealSantee[]) => save({ mode: 'custom', start, ids: next.map((c) => c.santeeId) }),
  };
}

function Grip() {
  return (
    <svg width="14" height="20" viewBox="0 0 14 20" fill="currentColor" aria-hidden="true">
      {[3, 10, 17].flatMap((y) => [<circle key={`a${y}`} cx="4" cy={y} r="1.8" />, <circle key={`b${y}`} cx="10" cy={y} r="1.8" />])}
    </svg>
  );
}

const modes: { mode: OrderMode; name: string; summary: string }[] = [
  { mode: 'az', name: 'A–Z', summary: 'A–Z by santee' },
  { mode: 'chain', name: 'Gift chain', summary: 'the gift chain' },
  { mode: 'custom', name: 'Custom', summary: 'your order' },
];

export function ClipOrder({ clips, all, mode, start, onMode, onStart, onCustom, disabled }: {
  clips: RevealSantee[];
  all: RevealSantee[];
  mode: OrderMode;
  start?: string;
  onMode: (m: OrderMode) => void;
  onStart: (santeeId: string) => void;
  onCustom: (c: RevealSantee[]) => void;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [dragId, setDragId] = useState<string | null>(null);
  const [said, setSaid] = useState('');
  const list = useRef<HTMLOListElement>(null);
  const skipped = all.length - clips.length;

  const move = (from: number, to: number, announce = true) => {
    if (to < 0 || to >= clips.length || to === from) return;
    const next = clips.slice();
    const [c] = next.splice(from, 1);
    next.splice(to, 0, c);
    onCustom(next);
    if (announce) setSaid(`The video from ${label(c)} moved to ${to + 1} of ${clips.length}.`);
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
    if (i >= 0) setSaid(`The video from ${label(clips[i])} moved to ${i + 1} of ${clips.length}.`);
    setDragId(null);
  };
  const key = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      e.preventDefault();
      move(i, e.key === 'ArrowUp' ? i - 1 : i + 1);
    }
  };

  const first = clips.slice(0, 2).map(label).join(', ');
  return (
    <div className="flex flex-col gap-2.5 rounded-2xl bg-surface px-3.5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <div className="flex min-w-0 flex-col">
          <span className="text-[15px] font-extrabold">Play order: {modes.find((m) => m.mode === mode)?.summary}</span>
          {!open && <span className="truncate text-[13px] text-muted">{first}{clips.length > 2 && `, and ${clips.length - 2} more`}</span>}
        </div>
        <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} aria-controls="clip-order-panel"
          className="inline-flex min-h-11 items-center gap-1.5 px-2 text-[14px] font-extrabold text-primary-text">
          {open ? 'Done' : 'Change order'}<Icon name={open ? 'chevronUp' : 'chevronDown'} size={16} />
        </button>
      </div>
      {open && (
        <div id="clip-order-panel" className="flex flex-col gap-2.5">
          <div role="group" aria-label="Order" className="flex rounded-full border-2 border-card-border bg-paper p-0.5">
            {modes.map((m) => (
              <button key={m.mode} type="button" aria-pressed={mode === m.mode} disabled={disabled}
                onClick={() => { onMode(m.mode); setSaid(`Play order: ${m.summary}.`); }}
                className={cn('min-h-10 flex-1 rounded-full px-2 text-[14px] font-extrabold',
                  mode === m.mode ? 'bg-ink text-paper' : 'text-muted')}>
                {m.name}
              </button>
            ))}
          </div>
          {mode === 'chain' && (
            <div className="flex flex-col gap-1.5">
              <label htmlFor="chain-start" className="text-[14px] font-extrabold">Start with</label>
              <select id="chain-start" value={start} disabled={disabled} onChange={(e) => onStart(e.target.value)}
                className="min-h-11 rounded-input border-2 border-card-border bg-paper px-3 text-[15px] text-ink">
                {clips.map((c) => <option key={c.santeeId} value={c.santeeId}>{label(c)}</option>)}
              </select>
              <span className="text-[13px] text-muted">
                Each video is followed by the one its santee made, so the gifts pass along the flock.
                {skipped > 0 && ' Pairs with no video here are skipped and the chain carries on.'}
              </span>
            </div>
          )}
          <span className="text-[13px] text-muted">{mode === 'custom' ? 'Drag a video by its handle, or use the arrows.' : 'Drag a video or use the arrows to make your own order.'}</span>
          <ol ref={list} aria-label="Supercut play order" className="m-0 flex list-none flex-col gap-1.5 p-0">
            {clips.map((c, i) => (
              <li key={c.santeeId}
                className={cn('flex items-center gap-2 rounded-[12px] border-2 bg-paper py-1 pr-1 pl-0.5',
                  dragId === c.santeeId ? 'border-primary shadow-card' : 'border-card-border')}>
                <button type="button" aria-label={`Move the video from ${label(c)}, ${i + 1} of ${clips.length}. Use the arrow keys.`}
                  onPointerDown={(e) => down(e, c.santeeId)} onPointerMove={drag} onPointerUp={drop} onPointerCancel={drop}
                  onKeyDown={(e) => key(e, i)} disabled={disabled}
                  className={cn('flex size-11 shrink-0 touch-none items-center justify-center text-muted', dragId === c.santeeId ? 'cursor-grabbing' : 'cursor-grab')}>
                  <Grip />
                </button>
                <span className="w-6 shrink-0 text-center text-[14px] font-extrabold text-muted">{i + 1}</span>
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-[15px] font-extrabold">{label(c)}</span>
                  <span className="text-[13px] text-muted">{duration(c.video?.durationSec ?? 0)}</span>
                </span>
                <button type="button" aria-label={`Move the video from ${label(c)} up`} disabled={disabled || i === 0} onClick={() => move(i, i - 1)}
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-ink disabled:opacity-30">
                  <Icon name="chevronUp" size={20} />
                </button>
                <button type="button" aria-label={`Move the video from ${label(c)} down`} disabled={disabled || i === clips.length - 1} onClick={() => move(i, i + 1)}
                  className="flex size-11 shrink-0 items-center justify-center rounded-full text-ink disabled:opacity-30">
                  <Icon name="chevronDown" size={20} />
                </button>
              </li>
            ))}
          </ol>
        </div>
      )}
      <span aria-live="polite" className="sr-only">{said}</span>
    </div>
  );
}

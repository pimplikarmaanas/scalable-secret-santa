// Matches the video bucket's expiry rule (infra/lib/backend-stack.ts).
export const VIDEO_KEEP_DAYS = 180;

const viewerZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

export function browserTimeZone(): string {
  return viewerZone;
}

export function zoneLabel(timeZone: string, at = new Date()): string {
  const long = new Intl.DateTimeFormat('en-US', { timeZone, timeZoneName: 'longGeneric' })
    .formatToParts(at)
    .find((p) => p.type === 'timeZoneName')?.value;
  return long ? `${long} (${zoneCity(timeZone)})` : zoneCity(timeZone);
}

export function zoneCity(timeZone: string): string {
  return (timeZone.split('/').pop() ?? timeZone).replaceAll('_', ' ');
}

function offsetMinutes(timeZone: string, at: number): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric',
  }).formatToParts(at);
  const n = (t: string) => Number(parts.find((p) => p.type === t)?.value);
  return (Date.UTC(n('year'), n('month') - 1, n('day'), n('hour'), n('minute')) - at) / 60000;
}

export function eventStart(date: string, time: string, timeZone: string): Date {
  const [y, m, d] = date.split('-').map(Number);
  const [hh, mm] = time.split(':').map(Number);
  const wall = Date.UTC(y, m - 1, d, hh, mm);
  // Two passes settle the offset across a daylight-saving change.
  let at = wall - offsetMinutes(timeZone, wall) * 60000;
  at = wall - offsetMinutes(timeZone, at) * 60000;
  return new Date(at);
}

function sameYear(d: Date, zone: string): boolean {
  const y = (x: Date) => new Intl.DateTimeFormat('en-US', { timeZone: zone, year: 'numeric' }).format(x);
  return y(d) === y(new Date());
}

function dayLabel(d: Date, zone: string): string {
  return sameYear(d, zone)
    ? new Intl.DateTimeFormat('en-US', { timeZone: zone, weekday: 'short', month: 'short', day: 'numeric' }).format(d)
    : new Intl.DateTimeFormat('en-US', { timeZone: zone, month: 'short', day: 'numeric', year: 'numeric' }).format(d);
}

function timeLabel(d: Date, zone: string): string {
  return new Intl.DateTimeFormat('en-US', { timeZone: zone, hour: 'numeric', minute: '2-digit' }).format(d);
}

export interface WhenLabel {
  main: string;
  hostLocal?: string;
}

export function whenLabel(ev: { date?: string; time?: string; timeZone?: string }, viewer = viewerZone): WhenLabel | undefined {
  if (!ev.date) return undefined;
  if (!ev.time || !ev.timeZone) {
    const d = new Date(`${ev.date}T12:00:00Z`);
    return { main: dayLabel(d, 'UTC') };
  }
  const start = eventStart(ev.date, ev.time, ev.timeZone);
  const main = `${dayLabel(start, viewer)} · ${timeLabel(start, viewer)}`;
  if (offsetMinutes(viewer, start.getTime()) === offsetMinutes(ev.timeZone, start.getTime())) return { main };
  return { main, hostLocal: `${timeLabel(start, ev.timeZone)} in ${zoneCity(ev.timeZone)}` };
}

export function shortDate(iso: string): string {
  return new Intl.DateTimeFormat('en-US', { month: 'short', day: 'numeric' }).format(new Date(iso));
}

export function messageTime(iso: string, now = Date.now()): string {
  const d = new Date(iso);
  if (now - d.getTime() < 60_000) return 'Just now';
  return new Intl.DateTimeFormat('en-US', { weekday: 'short', hour: 'numeric', minute: '2-digit' }).format(d);
}

export function duration(sec: number): string {
  const s = Math.round(sec);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

export function countdown(to: Date, now = Date.now()): { days: number; hours: number } {
  const diff = Math.max(0, to.getTime() - now);
  return { days: Math.floor(diff / 86_400_000), hours: Math.floor((diff % 86_400_000) / 3_600_000) };
}

export function initials(name: string): string {
  return name.trim().split(/\s+/).slice(0, 2).map((w) => w[0]?.toUpperCase() ?? '').join('');
}

export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? name;
}

export function people(n: number): string {
  return n === 1 ? '1 person' : `${n} people`;
}

export function eventDay(ev: { date?: string }): string | undefined {
  return ev.date ? dayLabel(new Date(`${ev.date}T12:00:00Z`), 'UTC') : undefined;
}

export function eventPlace(ev: { location?: string; virtual?: boolean }): string | undefined {
  return ev.location || (ev.virtual ? 'Online' : undefined);
}

export function storeName(url?: string): string | undefined {
  if (!url) return undefined;
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return undefined;
  }
}

function amount(s?: string): number | undefined {
  const m = s?.replace(/,/g, '').match(/\d+(\.\d+)?/);
  return m ? Number(m[0]) : undefined;
}

export function overBudget(price?: string, budget?: string): boolean {
  const p = amount(price);
  const b = amount(budget);
  return p !== undefined && b !== undefined && p > b;
}

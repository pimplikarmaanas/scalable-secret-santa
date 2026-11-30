// Dates, times and names as the designs show them.

const viewerZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

/** The browser's time zone, sent as an event's timeZone. */
export function browserTimeZone(): string {
  return viewerZone;
}

/** "Eastern Time" style name for a zone, with the city: "Eastern Time (New York)". */
export function zoneLabel(timeZone: string, at = new Date()): string {
  const long = new Intl.DateTimeFormat('en-US', { timeZone, timeZoneName: 'longGeneric' })
    .formatToParts(at)
    .find((p) => p.type === 'timeZoneName')?.value;
  return long ? `${long} (${zoneCity(timeZone)})` : zoneCity(timeZone);
}

/** "America/New_York" → "New York". */
export function zoneCity(timeZone: string): string {
  return (timeZone.split('/').pop() ?? timeZone).replaceAll('_', ' ');
}

/** Minutes a zone is ahead of UTC at an instant. */
function offsetMinutes(timeZone: string, at: number): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric',
  }).formatToParts(at);
  const n = (t: string) => Number(parts.find((p) => p.type === t)?.value);
  return (Date.UTC(n('year'), n('month') - 1, n('day'), n('hour'), n('minute')) - at) / 60000;
}

/** The instant an event starts: its local date and time in its time zone. */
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

/** "Fri, Dec 18", or "Dec 12, 2025" in another year. */
function dayLabel(d: Date, zone: string): string {
  return sameYear(d, zone)
    ? new Intl.DateTimeFormat('en-US', { timeZone: zone, weekday: 'short', month: 'short', day: 'numeric' }).format(d)
    : new Intl.DateTimeFormat('en-US', { timeZone: zone, month: 'short', day: 'numeric', year: 'numeric' }).format(d);
}

function timeLabel(d: Date, zone: string): string {
  return new Intl.DateTimeFormat('en-US', { timeZone: zone, hour: 'numeric', minute: '2-digit' }).format(d);
}

export interface WhenLabel {
  /** "Fri, Dec 18 · 6:30 PM", in the viewer's own time zone. */
  main: string;
  /** "6:30 PM in New York" when the event's zone differs from the viewer's. */
  hostLocal?: string;
}

/** When an event is, for the viewer. Undefined with no date. */
export function whenLabel(ev: { date?: string; time?: string; timeZone?: string }, viewer = viewerZone): WhenLabel | undefined {
  if (!ev.date) return undefined;
  if (!ev.time || !ev.timeZone) {
    // A date alone is a calendar day, the same everywhere.
    const d = new Date(`${ev.date}T12:00:00Z`);
    return { main: dayLabel(d, 'UTC') };
  }
  const start = eventStart(ev.date, ev.time, ev.timeZone);
  const main = `${dayLabel(start, viewer)} · ${timeLabel(start, viewer)}`;
  if (offsetMinutes(viewer, start.getTime()) === offsetMinutes(ev.timeZone, start.getTime())) return { main };
  return { main, hostLocal: `${timeLabel(start, ev.timeZone)} in ${zoneCity(ev.timeZone)}` };
}

/** "Nov 13" for a timestamp, in the viewer's zone. */
export function shortDate(iso: string): string {
  return new Intl.DateTimeFormat('en-US', { month: 'short', day: 'numeric' }).format(new Date(iso));
}

/** "Mon 7:12 PM" for a message time; "Just now" within a minute. */
export function messageTime(iso: string, now = Date.now()): string {
  const d = new Date(iso);
  if (now - d.getTime() < 60_000) return 'Just now';
  return new Intl.DateTimeFormat('en-US', { weekday: 'short', hour: 'numeric', minute: '2-digit' }).format(d);
}

/** 72 → "1:12". */
export function duration(sec: number): string {
  const s = Math.round(sec);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/** Days and hours until a moment, never negative. */
export function countdown(to: Date, now = Date.now()): { days: number; hours: number } {
  const diff = Math.max(0, to.getTime() - now);
  return { days: Math.floor(diff / 86_400_000), hours: Math.floor((diff % 86_400_000) / 3_600_000) };
}

/** "Priya Shah" → "PS"; "Priya" → "P". */
export function initials(name: string): string {
  return name.trim().split(/\s+/).slice(0, 2).map((w) => w[0]?.toUpperCase() ?? '').join('');
}

/** "Priya Shah" → "Priya". */
export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? name;
}

/** "1 person" / "3 people". */
export function people(n: number): string {
  return n === 1 ? '1 person' : `${n} people`;
}

/** "Fri, Dec 18" (or "Dec 12, 2025" in another year): an event's day, in its own time zone. */
export function eventDay(ev: { date?: string }): string | undefined {
  return ev.date ? dayLabel(new Date(`${ev.date}T12:00:00Z`), 'UTC') : undefined;
}

/** Where an event is: the place, or "Online" for a virtual event with none. */
export function eventPlace(ev: { location?: string; virtual?: boolean }): string | undefined {
  return ev.location || (ev.virtual ? 'Online' : undefined);
}

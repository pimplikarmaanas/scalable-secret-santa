import { useId, useMemo, useState } from 'react';
import type { Event, EventInput } from '../api/types';
import { StepHeading } from '../components/Card';
import { Icon } from '../components/Icon';
import { inputClass, Label, TextAreaField, TextField } from '../components/Form';
import { Segmented, Switch } from '../components/Toggle';
import { cn } from '../lib/cn';
import { browserTimeZone, zoneLabel } from '../lib/format';

// Sections 1 (The event) and 2 (Gifts) of CreateEvent.dc.html, with the time
// zone line and video switch from Additions B. Edit event uses them too.

export interface EventDraft {
  name: string;
  date: string;
  time: string;
  timeZone: string;
  where: 'person' | 'virtual';
  location: string;
  callUrl: string;
  budget: string;
  notes: string;
  videoRequired: boolean;
}

export type DraftErrors = Partial<Record<'name' | 'date' | 'time' | 'callUrl', string>>;

export function emptyDraft(): EventDraft {
  return {
    name: '', date: '', time: '', timeZone: browserTimeZone(), where: 'person', location: '', callUrl: '',
    budget: '$25', notes: '', videoRequired: true,
  };
}

export function draftFromEvent(ev: Event): EventDraft {
  return {
    name: ev.name, date: ev.date ?? '', time: ev.time ?? '', timeZone: ev.timeZone ?? browserTimeZone(),
    where: ev.virtual ? 'virtual' : 'person', location: ev.location ?? '', callUrl: ev.callUrl ?? '',
    budget: ev.budget ?? '', notes: ev.notes ?? '', videoRequired: ev.videoRequired,
  };
}

/**
 * The body for POST or PATCH /v1/events. Every field is sent ("" clears), so
 * an edit can be one PATCH of the whole form. Only the place or the call link
 * is kept, depending on in person or virtual, and the time zone only goes with a time.
 */
export function draftToInput(d: EventDraft): Required<EventInput> {
  const time = d.date ? d.time : '';
  return {
    name: d.name.trim(),
    date: d.date,
    time,
    timeZone: time ? d.timeZone : '',
    virtual: d.where === 'virtual',
    location: d.where === 'person' ? d.location.trim() : '',
    callUrl: d.where === 'virtual' ? d.callUrl.trim() : '',
    budget: d.budget.trim(),
    notes: d.notes.trim(),
    videoRequired: d.videoRequired,
  };
}

/** The same checks the API makes, in friendlier words. */
export function checkDraft(d: EventDraft): DraftErrors {
  const e: DraftErrors = {};
  if (!d.name.trim()) e.name = 'Give your event a name.';
  if (d.time && !d.date) e.date = 'Pick a date to go with the time.';
  const link = d.callUrl.trim();
  if (d.where === 'virtual' && link) {
    let ok = false;
    try {
      const u = new URL(link);
      ok = (u.protocol === 'https:' || u.protocol === 'http:') && !!u.host;
    } catch { /* not a URL */ }
    if (!ok) e.callUrl = 'Paste the whole link, starting with https://';
  }
  return e;
}

const budgets = ['$15', '$25', '$50'];

export function EventFields({ value, onChange, errors }: {
  value: EventDraft;
  onChange: (patch: Partial<EventDraft>) => void;
  errors: DraftErrors;
}) {
  const ids = { s1: useId(), s2: useId(), budget: useId(), video: useId(), videoHelp: useId() };
  return (
    <>
      <section aria-labelledby={ids.s1} className="flex flex-col gap-[18px] rounded-card border-2 border-card-border bg-surface p-6">
        <StepHeading n={1} id={ids.s1}>The event</StepHeading>
        <TextField label="Event name" value={value.name} maxLength={100} placeholder="e.g. Studio Flockmas 2026"
          onChange={(e) => onChange({ name: e.target.value })} error={errors.name} />
        <div className="flex flex-wrap gap-3.5 *:flex-[1_1_170px]">
          <TextField label="Date" type="date" value={value.date} onChange={(e) => onChange({ date: e.target.value })} error={errors.date} />
          <TextField label="Time" type="time" value={value.time} onChange={(e) => onChange({ time: e.target.value })} error={errors.time} />
        </div>
        {value.time && <TimeZoneLine zone={value.timeZone} onChange={(timeZone) => onChange({ timeZone })} />}

        <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
          <legend className="mb-2 p-0 text-[15px] font-extrabold">Where</legend>
          <Segmented label="Where" value={value.where} onChange={(where) => onChange({ where })}
            options={[{ value: 'person', label: 'In person', icon: 'pin' }, { value: 'virtual', label: 'Virtual', icon: 'video' }]} />
          {value.where === 'person' ? (
            <TextField label="Address or room" optional value={value.location} maxLength={200} placeholder="e.g. Room 4B, 200 Main St"
              onChange={(e) => onChange({ location: e.target.value })} className="mt-2" />
          ) : (
            <TextField label="Video call link" optional type="url" inputMode="url" value={value.callUrl} maxLength={500} placeholder="https://meet…"
              help="Shared with everyone in the exchange." onChange={(e) => onChange({ callUrl: e.target.value })} error={errors.callUrl} className="mt-2" />
          )}
        </fieldset>
      </section>

      <section aria-labelledby={ids.s2} className="flex flex-col gap-[18px] rounded-card border-2 border-card-border bg-surface p-6">
        <StepHeading n={2} id={ids.s2}>Gifts</StepHeading>
        <div className="flex flex-col gap-2">
          <Label htmlFor={ids.budget}>Gift budget</Label>
          <div className="flex flex-wrap items-center gap-2.5">
            <input id={ids.budget} inputMode="decimal" value={value.budget} maxLength={50} placeholder="$25"
              onChange={(e) => onChange({ budget: e.target.value })} className={cn(inputClass, 'max-w-[140px]')} />
            {budgets.map((b) => (
              <button key={b} type="button" aria-pressed={value.budget === b} onClick={() => onChange({ budget: b })}
                className={cn('min-h-11 rounded-full border-2 px-4 text-[15px] font-extrabold text-ink',
                  value.budget === b ? 'border-ink bg-gold-soft' : 'border-line bg-surface')}>
                {b}
              </button>
            ))}
          </div>
        </div>
        <TextAreaField label="Rules or notes" optional value={value.notes} maxLength={2000}
          placeholder="e.g. Homemade gifts welcome. Wrap it so nobody can guess by the shape!"
          help="Everyone sees this on their home page, signed by you." onChange={(e) => onChange({ notes: e.target.value })} />
        <div className="flex items-start justify-between gap-3.5 border-t border-dashed border-line pt-3.5">
          <div className="flex items-start gap-3">
            <Icon name="video" size={22} className="mt-0.5 text-primary-text" />
            <div className="flex flex-col gap-[3px]">
              <span id={ids.video} className="text-[15px] font-extrabold">Ask everyone for a video</span>
              <span id={ids.videoHelp} className="text-[14px] leading-[1.45] text-muted">
                Each Secret Santa records a short clip for their santee. It plays at the party reveal. Up to 2 minutes, and nobody sees it early.
              </span>
            </div>
          </div>
          <Switch checked={value.videoRequired} onChange={(videoRequired) => onChange({ videoRequired })}
            labelledBy={ids.video} describedBy={ids.videoHelp} />
        </div>
      </section>
    </>
  );
}

/** "Eastern Time (New York). Change": the browser's zone, or one picked from the list. */
function TimeZoneLine({ zone, onChange }: { zone: string; onChange: (z: string) => void }) {
  const [picking, setPicking] = useState(false);
  const id = useId();
  const zones = useMemo(() => (picking ? Intl.supportedValuesOf('timeZone') : []), [picking]);
  if (picking) {
    return (
      <div className="-mt-2 flex flex-col gap-1.5">
        <Label htmlFor={id}>Time zone</Label>
        <select id={id} value={zone} autoFocus onChange={(e) => { onChange(e.target.value); setPicking(false); }}
          onBlur={() => setPicking(false)} className={cn(inputClass, 'max-w-[420px]')}>
          {!zones.includes(zone) && <option value={zone}>{zone}</option>}
          {zones.map((z) => <option key={z} value={z}>{z.replaceAll('_', ' ')}</option>)}
        </select>
      </div>
    );
  }
  return (
    <p className="-mt-2 mb-0 flex items-center gap-2 text-[14px] leading-[1.45] text-muted">
      <Icon name="clock" size={16} />
      <span>
        {zoneLabel(zone)}. Guests elsewhere see it in their own time too.{' '}
        <button type="button" onClick={() => setPicking(true)} className="font-extrabold text-ink underline">Change</button>
      </span>
    </p>
  );
}

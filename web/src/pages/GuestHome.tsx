import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, MyVideo } from '../api/types';
import { useGuest } from '../auth/guest';
import { Button, ButtonLink } from '../components/Button';
import { Loading, Notice } from '../components/Feedback';
import { Doodle, Icon, type IconName } from '../components/Icon';
import { GiftBox, PigeonGiftTag, PigeonMailbox } from '../components/Mascot';
import { errorText } from '../components/Toast';
import { GuestLayout } from '../layouts/GuestLayout';
import { cn } from '../lib/cn';
import { countdown, eventDay, eventPlace, eventStart, firstName, initials, shortDate, whenLabel } from '../lib/format';
import { isUnwrapped, markUnwrapped, markWrapped } from '../lib/unwrap';
import { useAsync } from '../lib/useAsync';

// The guest's home: Reveal.dc.html, States.dc.html ("Before the draw") and
// Additions F (online events, other time zones, the host's note, the video request).

export default function GuestHome() {
  const { data } = useGuest();
  const { event, me, host } = data;
  const drawn = event.status === 'assigned';
  const hostFirst = host.name ? firstName(host.name) : undefined;

  return (
    <GuestLayout name={me.name}>
      <Doodle name="star" size={22} rotate={-10} at={{ right: 50, top: 14 }} />
      <Doodle name="snowflake" size={18} rotate={12} at={{ right: 22, top: 44 }} />
      <div className="flex flex-col gap-1">
        <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">Hi {firstName(me.name)}!</h1>
        <p className="m-0 text-[16px] text-muted">{event.name}{hostFirst && ` · hosted by ${hostFirst}`}</p>
      </div>

      {drawn ? <AfterDraw event={event} participantId={me.participantId} hostFirst={hostFirst} /> : <BeforeDraw event={event} hostFirst={hostFirst} />}
    </GuestLayout>
  );
}

function BeforeDraw({ event, hostFirst }: { event: Event; hostFirst?: string }) {
  const line = [whenLabel(event)?.main ?? eventDay(event), eventPlace(event), event.budget && `up to ${event.budget}`].filter(Boolean).join(' · ');
  return (
    <>
      <div className="flex flex-col items-center gap-3 rounded-[26px] border-2 border-night-border bg-night px-[18px] py-[22px] text-center text-night-ink">
        <PigeonMailbox size={140} label="The pigeon waving from the top of a mailbox" />
        <h2 className="m-0 font-head text-[22px] font-semibold">Names haven't been drawn yet</h2>
        <p className="m-0 text-[15px] leading-normal text-[#C9D1E3]">
          Check back soon. {hostFirst ?? 'Your host'} draws names once everyone's in, and we'll email you when it's time.
        </p>
      </div>
      {line && <p className="m-0 text-center text-[14px] text-muted">{line}</p>}
      <HostNote event={event} hostFirst={hostFirst} />
    </>
  );
}

function AfterDraw({ event, participantId, hostFirst }: { event: Event; participantId: string; hostFirst?: string }) {
  const santee = useAsync(() => api<{ santee: { name: string } }>('guest', 'GET', '/v1/me/santee').then((r) => r.santee), []);
  return (
    <>
      <EventDetails event={event} />
      <HostNote event={event} hostFirst={hostFirst} />
      {event.videosUnlockedAt && (
        <Link to="/me/videos" className="flex items-center gap-3 rounded-card border-2 border-card-border bg-pine-soft px-4 py-3.5 text-ink no-underline">
          <Icon name="unlock" size={24} className="text-pine" />
          <span className="flex flex-1 flex-col">
            <strong className="font-head text-[17px] font-semibold">The videos are unlocked</strong>
            <span className="text-[14px] text-muted">See who had whom and watch every video.</span>
          </span>
          <Icon name="arrowRight" size={18} />
        </Link>
      )}
      {santee.data ? (
        <Santee name={santee.data.name} event={event} participantId={participantId} hostFirst={hostFirst} />
      ) : santee.error !== undefined ? (
        <div className="flex flex-col items-start gap-3">
          <Notice tone="red">
            {santee.error instanceof ApiError && santee.error.code === 'NOT_ASSIGNED'
              ? 'Names are being drawn right now. Try again in a moment.'
              : `${errorText(santee.error).title} ${errorText(santee.error).detail ?? ''}`}
          </Notice>
          <Button variant="secondary" size="sm" icon="refresh" onClick={() => void santee.reload()}>Try again</Button>
        </div>
      ) : <Loading label="Finding your Secret Santee…" className="py-8" />}
    </>
  );
}

/** When, where, budget and countdown (Reveal.dc.html), in the guest's own time zone (Additions F). */
function EventDetails({ event }: { event: Event }) {
  const when = whenLabel(event);
  const start = event.date
    ? event.time && event.timeZone ? eventStart(event.date, event.time, event.timeZone) : new Date(`${event.date}T00:00:00`)
    : undefined;
  const left = start && start.getTime() > Date.now() ? countdown(start) : undefined;
  const cells: Array<{ icon: IconName; label: string; value: ReactNode; sub?: ReactNode }> = [];
  if (when) cells.push({ icon: 'calendar', label: 'When', value: when.main, sub: when.hostLocal });
  if (event.virtual) {
    cells.push({
      icon: 'pin', label: 'Where', value: event.location || 'Online',
      sub: event.callUrl && <a href={event.callUrl} target="_blank" rel="noopener noreferrer" className="font-extrabold text-primary-text">Join the call</a>,
    });
  } else if (event.location) cells.push({ icon: 'pin', label: 'Where', value: `In person · ${event.location}` });
  if (event.budget) cells.push({ icon: 'tag', label: 'Budget', value: `Up to ${event.budget}` });
  if (left) {
    cells.push({ icon: 'clock', label: 'Countdown', value: event.time ? `${left.days} days · ${left.hours} hrs` : left.days === 1 ? '1 day' : `${left.days} days` });
  }
  if (!cells.length) return null;
  return (
    <section aria-label="Event details" className="grid grid-cols-2 gap-x-3 gap-y-3.5 rounded-card border-2 border-card-border bg-surface p-4">
      {cells.map((c) => (
        <div key={c.label} className="flex items-start gap-2.5">
          <Icon name={c.icon} className="mt-0.5 text-primary-text" />
          <div className="flex min-w-0 flex-col gap-px">
            <span className="text-[13px] font-bold text-muted">{c.label}</span>
            <span className="text-[15px] font-extrabold break-words">{c.value}</span>
            {c.sub && <span className="text-[13px] text-muted">{c.sub}</span>}
          </div>
        </div>
      ))}
    </section>
  );
}

/** The host's rules or notes, signed by them (Additions F). */
function HostNote({ event, hostFirst }: { event: Event; hostFirst?: string }) {
  if (!event.notes) return null;
  return (
    <aside aria-label={hostFirst ? `A note from ${hostFirst}` : 'A note from your host'}
      className="flex -rotate-[0.6deg] flex-col gap-1.5 rounded-card border-2 border-card-border bg-gold-soft p-4 text-gold-ink">
      <span className="font-hand text-[24px] leading-none font-bold text-gold-text">a note from {hostFirst ?? 'your host'}</span>
      <p className="m-0 text-[15px] leading-normal whitespace-pre-line">{event.notes}</p>
    </aside>
  );
}

type Phase = 'wrapped' | 'opening' | 'revealed';

/**
 * The wrapped gift, then the name. Unwrapping is remembered on this device
 * for this santee, so a redraw that changes the santee wraps it up again.
 */
function Santee({ name, event, participantId, hostFirst }: { name: string; event: Event; participantId: string; hostFirst?: string }) {
  const [phase, setPhase] = useState<Phase>(() => (isUnwrapped(event.eventId, participantId, name) ? 'revealed' : 'wrapped'));
  const timer = useRef<number | undefined>(undefined);
  const nameRef = useRef<HTMLHeadingElement>(null);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  const unwrap = () => {
    if (phase !== 'wrapped') return;
    setPhase('opening');
    const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;
    timer.current = window.setTimeout(() => {
      markUnwrapped(event.eventId, participantId, name);
      setPhase('revealed');
      requestAnimationFrame(() => nameRef.current?.focus());
    }, reduce ? 0 : 800);
  };
  const rewrap = () => { markWrapped(event.eventId, participantId); setPhase('wrapped'); };
  const first = firstName(name);

  if (phase !== 'revealed') {
    return (
      <section aria-label="Your Secret Santee"
        className="relative flex flex-col items-center gap-3.5 overflow-hidden rounded-[28px] border-2 border-night-border bg-night px-5 pt-6 pb-[22px] text-center text-[#F1F4FA]">
        {[['12%', '12%', 5, 0.7], ['84%', '9%', 6, 0.7], ['72%', '30%', 4, 0.5], ['20%', '36%', 4, 0.5]].map(([l, t, s, o]) => (
          <div key={`${l}${t}`} aria-hidden="true" className="absolute rounded-full bg-white" style={{ left: l, top: t, width: s, height: s, opacity: o as number }} />
        ))}
        <GiftBox open={phase === 'opening'} />
        <h2 className="m-0 font-head text-[24px] font-semibold">Your Secret Santee is inside</h2>
        <p className="m-0 max-w-[30ch] text-[16px] leading-[1.45] text-[#C9D1E3]">
          {event.assignedAt ? `Names were drawn on ${shortDate(event.assignedAt)}. ` : ''}Unwrap it somewhere nobody's peeking over your shoulder.
        </p>
        <Button className="min-h-14 w-full text-[19px]" disabled={phase === 'opening'} onClick={unwrap}>
          {phase === 'opening' ? 'Unwrapping…' : 'Unwrap your Secret Santee'}
        </Button>
        <p className="m-0 flex items-center gap-1.5 text-[14px] text-[#C9D1E3]"><Icon name="lock" size={16} />Only you will see this name</p>
      </section>
    );
  }

  return (
    <div className="flex animate-pop flex-col gap-4">
      <section aria-label="Your Secret Santee"
        className="relative flex flex-col gap-3.5 overflow-hidden rounded-[28px] border-2 border-night-border bg-night px-5 py-[22px] text-[#F1F4FA]">
        <div className="-mb-2.5 flex items-end justify-between">
          <span className="font-hand text-[30px] leading-none font-bold text-night-gold">You're buying for</span>
          <PigeonGiftTag size={92} />
        </div>
        <div className="flex items-center gap-3.5">
          <span aria-hidden="true" className="flex size-[60px] shrink-0 items-center justify-center rounded-full bg-gold font-head text-[24px] font-semibold text-[#2A1E16]">
            {initials(name)}
          </span>
          <h2 ref={nameRef} tabIndex={-1} className="m-0 font-head text-[36px] leading-[1.05] font-semibold outline-none">{name}</h2>
        </div>
        <p className="m-0 flex items-start gap-2 rounded-[14px] bg-white/8 p-3 text-[14px] leading-[1.45] text-night-muted">
          <Icon name="lock" size={18} className="mt-px" />
          <span>Only you can see this. {first} sees you as <strong className="text-white">“Your Secret Santa”</strong>. Nobody else sees who has whom until the party reveal.</span>
        </p>
      </section>

      <VideoRequest event={event} santeeFirst={first} hostFirst={hostFirst} />

      <div className="grid grid-cols-2 gap-2.5">
        <ButtonLink to="/me/notes" variant="secondary" icon="chat" className="min-h-[52px] px-3 text-[16px]">Send a note</ButtonLink>
        <ButtonLink to="/me/video" variant="secondary" icon="video" className="min-h-[52px] px-3 text-[16px]">Record video</ButtonLink>
      </div>
      <button type="button" onClick={rewrap} className="min-h-11 self-center px-3 text-[14px] font-bold text-muted underline">Hide name again</button>
    </div>
  );
}

/** Additions F: shown when the host asked for videos, until this santa's video is in. */
function VideoRequest({ event, santeeFirst, hostFirst }: { event: Event; santeeFirst: string; hostFirst?: string }) {
  const [needed, setNeeded] = useState(false);
  useEffect(() => {
    if (!event.videoRequired || event.videosUnlockedAt) return;
    let live = true;
    api<{ video: MyVideo }>('guest', 'GET', '/v1/me/video').then(
      (r) => { if (live) setNeeded(!r.video.url && r.video.status !== 'processing' && r.video.status !== 'uploading'); },
      (e) => { if (live && e instanceof ApiError && e.code === 'NOT_FOUND') setNeeded(true); },
    );
    return () => { live = false; };
  }, [event.videoRequired, event.videosUnlockedAt]);
  if (!needed) return null;
  return (
    <div className={cn('flex items-center gap-3 rounded-card border-2 border-card-border bg-primary-soft px-4 py-3.5')}>
      <Icon name="video" size={26} className="text-primary-text" />
      <div className="flex flex-1 flex-col gap-0.5">
        <strong className="font-head text-[17px] font-semibold">{hostFirst ?? 'Your host'} asked for a video</strong>
        <span className="text-[14px] leading-[1.4]">Record a short hello for {santeeFirst}. It plays at the party.</span>
      </div>
      <ButtonLink to="/me/video" size="xs" className="min-h-11 px-3.5">Record</ButtonLink>
    </div>
  );
}

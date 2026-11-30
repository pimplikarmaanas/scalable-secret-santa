import { useEffect, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import type { DeletedState } from '../events/DeleteEvent';
import { api } from '../api/client';
import type { Event } from '../api/types';
import { useHost } from '../auth/host';
import { ButtonLink, Button } from '../components/Button';
import { Card } from '../components/Card';
import { Chip, Notice, Skeleton } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { PigeonGiftTag } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { errorText } from '../components/Toast';
import { HostLayout } from '../layouts/HostLayout';
import { HostMenu } from '../layouts/HostMenu';
import { eventDay, eventPlace, firstName, people } from '../lib/format';
import { useAsync } from '../lib/useAsync';

// Events.dc.html: the host's events, newest first (the API's order).

type Stage = 'draft' | 'drawn' | 'unlocked';

const stages: Record<Stage, { label: string; tone: 'plain' | 'gold' | 'pine'; cta: string }> = {
  draft: { label: 'Draft', tone: 'plain', cta: 'Add people and draw' },
  drawn: { label: 'Names drawn', tone: 'gold', cta: 'Open dashboard' },
  unlocked: { label: 'Videos unlocked', tone: 'pine', cta: 'See every pair' },
};

function stageOf(ev: Event): Stage {
  if (ev.videosUnlockedAt) return 'unlocked';
  return ev.status === 'assigned' ? 'drawn' : 'draft';
}

export default function Events() {
  const { state } = useHost();
  const name = state.status === 'in' ? state.host.name : undefined;
  const location = useLocation();
  const navigate = useNavigate();
  const [deleted] = useState(() => (location.state as Partial<DeletedState> | null)?.deleted?.name);
  // Show the notice once; a refresh shouldn't repeat it.
  useEffect(() => { if (location.state) navigate(location.pathname, { replace: true, state: null }); }, [location.state, location.pathname, navigate]);
  const events = useAsync(() => api<{ events: Event[] }>('host', 'GET', '/v1/events').then((r) => r.events), []);

  return (
    <HostLayout right={<HostMenu />} className="pt-10 pb-[72px]">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <PageHeading eyebrow={name ? `hi ${firstName(name)}` : 'hi there'}>Your events</PageHeading>
        <ButtonLink to="/events/new" icon="plus">New event</ButtonLink>
      </div>

      {deleted && <Notice tone="pine">Deleted {deleted}. Everyone's links have stopped working.</Notice>}

      {events.error !== undefined && !events.data ? (
        <div className="flex flex-col items-start gap-3">
          <Notice tone="red">{errorText(events.error).title} {errorText(events.error).detail}</Notice>
          <Button variant="secondary" size="sm" icon="refresh" onClick={() => void events.reload()}>Try again</Button>
        </div>
      ) : !events.data ? (
        <ul aria-label="Loading your events" aria-busy="true" className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-[18px] p-0">
          {[0, 1, 2].map((i) => (
            <li key={i} className="flex flex-col gap-3 rounded-card border-2 border-line bg-surface p-5">
              <Skeleton className="h-6 w-24 rounded-full" />
              <Skeleton className="h-7 w-3/4" />
              <Skeleton className="h-4 w-2/3" />
              <Skeleton className="h-4 w-1/2" />
            </li>
          ))}
        </ul>
      ) : events.data.length === 0 ? (
        <Card className="items-center gap-3.5 px-6 py-10 text-center">
          <PigeonGiftTag label="The pigeon holding a gift tag" />
          <h2 className="m-0 font-head text-[28px] font-semibold">No events yet</h2>
          <p className="m-0 max-w-[420px] text-[16px] leading-normal text-muted">
            Make your first gift exchange. Add everyone by name and email, and they each get their own link.
          </p>
          <ButtonLink to="/events/new">Create an event</ButtonLink>
        </Card>
      ) : (
        <ul aria-label="Events, newest first" className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-[18px] p-0">
          {events.data.map((ev) => <EventCard key={ev.eventId} ev={ev} />)}
        </ul>
      )}
    </HostLayout>
  );
}

function EventCard({ ev }: { ev: Event }) {
  const stage = stageOf(ev);
  const s = stages[stage];
  const where = [eventDay(ev), eventPlace(ev)].filter(Boolean).join(' · ');
  const who = people(ev.participantCount) + (ev.budget ? ` · up to ${ev.budget}` : '');
  const to = stage === 'unlocked' ? `/events/${ev.eventId}/videos` : `/events/${ev.eventId}`;
  return (
    <li className="flex">
      <Link to={to}
        className="flex flex-1 flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-5 text-ink no-underline transition-transform hover:-translate-y-0.5 hover:opacity-100">
        <Chip tone={s.tone} className="self-start px-3 py-1">{s.label}</Chip>
        <span className="font-head text-[24px] leading-[1.15] font-semibold">{ev.name}</span>
        <span className="flex flex-col gap-1 text-[15px] text-muted">
          {where && <span>{where}</span>}
          <span>{who}</span>
        </span>
        <span className="mt-auto inline-flex items-center gap-1.5 font-extrabold text-primary-text">
          {s.cta}
          <Icon name="arrowRight" size={16} strokeWidth={2.2} />
        </span>
      </Link>
    </li>
  );
}

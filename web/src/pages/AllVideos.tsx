import { useParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, Pair, RevealSantee, SupercutFile } from '../api/types';
import { useGuest } from '../auth/guest';
import { Button, ButtonLink } from '../components/Button';
import { EmptyState, Loading, Notice } from '../components/Feedback';
import { PigeonNapping } from '../components/Mascot';
import { errorText } from '../components/Toast';
import { BackLink } from '../events/DeleteEvent';
import { GuestLayout } from '../layouts/GuestLayout';
import { HostLayout } from '../layouts/HostLayout';
import { HostNav } from '../layouts/HostNav';
import { firstName, people, shortDate } from '../lib/format';
import { useAsync } from '../lib/useAsync';
import { PairList } from '../video/PairList';
import { HostSupercut, SupercutPlayer } from '../video/Supercut';

interface PairsResponse { pairs: Pair[]; videosUnlockedAt: string; supercut?: SupercutFile }

function videoCount(pairs: Pair[]) {
  const n = pairs.filter((p) => p.video).length;
  return n === 1 ? '1 video' : `${n} videos`;
}

export function GuestAllVideos() {
  const { data } = useGuest();
  const { event, me, host } = data;
  const unlocked = !!event.videosUnlockedAt;
  const pairs = useAsync(() => (unlocked ? api<PairsResponse>('guest', 'GET', '/v1/me/pairs') : Promise.resolve(null)), [unlocked]);

  return (
    <GuestLayout name={me.name}>
      <div className="flex flex-col gap-0.5">
        <span className="font-hand text-[24px] leading-none font-bold text-primary-text">unwrapped at the party</span>
        <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">Who had whom</h1>
        <span className="text-[14px] text-muted">{event.name}{event.videosUnlockedAt && ` · unlocked ${shortDate(event.videosUnlockedAt)}`}</span>
      </div>
      {!unlocked ? (
        <div className="flex flex-col items-center gap-3 rounded-card border-2 border-night-border bg-night px-[18px] py-[26px] text-center text-night-ink">
          <PigeonNapping label="The pigeon napping on a gift" />
          <strong className="font-head text-[22px] font-semibold">Not unlocked yet</strong>
          <span className="text-[15px] leading-normal text-night-muted">
            {host.name ? firstName(host.name) : 'Your host'} unlocks every pair and video at the party. We'll email you when it happens.
          </span>
        </div>
      ) : pairs.data ? (
        <>
          {pairs.data.supercut && <SupercutPlayer file={pairs.data.supercut} eventName={event.name} />}
          <PairList pairs={pairs.data.pairs} layout="phone" />
        </>
      )
        : pairs.error !== undefined ? (
          <div className="flex flex-col items-start gap-3">
            <Notice tone="red">{errorText(pairs.error).title} {errorText(pairs.error).detail}</Notice>
            <Button variant="secondary" size="sm" icon="refresh" onClick={() => void pairs.reload()}>Try again</Button>
          </div>
        ) : <Loading label="Loading every pair…" />}
    </GuestLayout>
  );
}

export function HostAllVideos() {
  const { eventId = '' } = useParams();
  const data = useAsync(async () => {
    const event = (await api<{ event: Event }>('host', 'GET', `/v1/events/${eventId}`)).event;
    if (!event.videosUnlockedAt) return { event, pairs: null, santees: [] };
    const [pairs, reveal] = await Promise.all([
      api<PairsResponse>('host', 'GET', `/v1/events/${eventId}/pairs`).then((r) => r.pairs),
      api<{ santees: RevealSantee[] }>('host', 'GET', `/v1/events/${eventId}/reveal`),
    ]);
    return { event, pairs, santees: reveal.santees };
  }, [eventId]);

  let body;
  if (data.error instanceof ApiError && data.error.code === 'NOT_FOUND') {
    body = (
      <EmptyState className="bg-surface py-10" art={<PigeonNapping label="The pigeon napping on a gift" />} level={1} title="We couldn't find that event"
        action={<ButtonLink to="/events" className="mt-2">Back to my events</ButtonLink>}>It may have been deleted.</EmptyState>
    );
  } else if (data.error !== undefined) {
    body = (
      <div className="flex flex-col items-start gap-3">
        <Notice tone="red">{errorText(data.error).title} {errorText(data.error).detail}</Notice>
        <Button variant="secondary" size="sm" icon="refresh" onClick={() => void data.reload()}>Try again</Button>
      </div>
    );
  } else if (!data.data) {
    body = <Loading label="Loading every pair…" />;
  } else {
    const { event, pairs, santees } = data.data;
    body = (
      <>
        <BackLink to={`/events/${eventId}`}>{`Back to ${event.name}`}</BackLink>
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="font-hand text-[28px] leading-none font-bold text-primary-text">unwrapped at the party</span>
            <h1 className="m-0 font-head text-[clamp(32px,5vw,44px)] leading-[1.05] font-semibold">Who had whom</h1>
            <span className="text-[16px] font-bold text-muted">
              {event.name}{event.videosUnlockedAt && ` · unlocked ${shortDate(event.videosUnlockedAt)}`}{pairs && ` · ${people(pairs.length).replace('people', 'pairs').replace('person', 'pair')}, ${videoCount(pairs)}`}
            </span>
          </div>
          <ButtonLink to={`/events/${eventId}`} variant="secondary" size="sm" className="min-h-12">Back to dashboard</ButtonLink>
        </div>
        {pairs ? (
          <>
            <HostSupercut event={event} santees={santees} />
            <PairList pairs={pairs} layout="grid" />
          </>
        ) : (
          <EmptyState className="bg-surface py-8" art={<PigeonNapping label="The pigeon napping on a gift" />} level={2} title="Not unlocked yet"
            action={<ButtonLink to={`/events/${eventId}/party`} icon="gift" className="mt-2">Go to the party reveal</ButtonLink>}>
            Reveal the pairs at the party, then unlock the videos. Every pair shows up here after that.
          </EmptyState>
        )}
      </>
    );
  }
  return <HostLayout right={<HostNav />}>{body}</HostLayout>;
}

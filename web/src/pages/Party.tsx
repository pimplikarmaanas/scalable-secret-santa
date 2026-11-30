import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, Pair } from '../api/types';
import { Button, ButtonLink } from '../components/Button';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { Pigeon, PigeonFlying, PigeonGiftTag } from '../components/Mascot';
import { NightSky } from '../components/NightSky';
import { errorText, useToast } from '../components/Toast';
import { duration, firstName, people } from '../lib/format';

// Party.dc.html (+ PartyStart, PartyUnlock): the host reveals the pairs one at
// a time, each with its video, then unlocks the videos for everyone. The API
// hands out one pair per call, so nobody (the host included) can look ahead;
// going back only shows pairs already revealed. Always on the night sky.

interface Reveal { revealed: number; total: number; pairs: Pair[]; videosUnlockedAt?: string }

// The pair on screen, kept for this tab so a refresh comes back to it (the
// server only knows how many have been revealed, not which one is showing).
const shownKey = (eventId: string) => `flockmas.party.${eventId}`;

export default function Party() {
  const { eventId = '' } = useParams();
  const [params] = useSearchParams();
  const toast = useToast();
  const [event, setEvent] = useState<Event>();
  const [pairs, setPairs] = useState<Pair[]>([]);
  const [total, setTotal] = useState(0);
  const [unlockedAt, setUnlockedAt] = useState<string>();
  /** The pair on screen: -1 before the start, total once they're all shown. */
  const [idx, setIdx] = useState(-1);
  const [loadError, setLoadError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [unlockOpen, setUnlockOpen] = useState(params.get('unlock') === '1');

  const load = useCallback(async () => {
    try {
      const [ev, rv] = await Promise.all([
        api<{ event: Event }>('host', 'GET', `/v1/events/${eventId}`).then((r) => r.event),
        api<Reveal>('host', 'GET', `/v1/events/${eventId}/reveal`),
      ]);
      setEvent(ev);
      setPairs(rv.pairs);
      setTotal(rv.total);
      setUnlockedAt(rv.videosUnlockedAt);
      // Pick up where the party left off: the pair that was on screen if this
      // tab remembers it, else the last one revealed (or the end).
      const fallback = rv.revealed === 0 ? -1 : rv.revealed >= rv.total ? rv.total : rv.revealed - 1;
      const saved = Number(sessionStorage.getItem(shownKey(eventId)));
      const valid = sessionStorage.getItem(shownKey(eventId)) !== null && Number.isInteger(saved)
        && ((saved >= -1 && saved < rv.revealed) || (saved === rv.total && rv.revealed >= rv.total));
      setIdx(valid ? saved : fallback);
      setLoadError(undefined);
    } catch (e) {
      setLoadError(e);
    }
  }, [eventId]);
  useEffect(() => { void load(); }, [load]);

  const next = useCallback(async () => {
    if (busy || idx >= total) return;
    if (idx + 1 < pairs.length) { setIdx(idx + 1); return; }
    if (pairs.length >= total) { setIdx(total); return; }
    setBusy(true);
    try {
      const r = await api<{ revealed: number; total: number; pair: Pair }>('host', 'POST', `/v1/events/${eventId}/reveal/next`);
      if (!r.pair) { await load(); return; }
      setPairs((ps) => [...ps, r.pair]);
      setTotal(r.total);
      setIdx(r.revealed - 1);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'REVEAL_DONE') setIdx(total);
      else if (e instanceof ApiError && e.code === 'CONFLICT') await load(); // another click (or screen) got there first
      else toast.show(e);
    } finally {
      setBusy(false);
    }
  }, [busy, idx, total, pairs.length, eventId, load, toast]);
  const back = useCallback(() => setIdx((i) => Math.max(0, Math.min(i, total) - 1)), [total]);

  useEffect(() => {
    if (event) sessionStorage.setItem(shownKey(eventId), String(idx));
  }, [event, eventId, idx]);

  // Arrow keys, for presenting on a big screen.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (unlockOpen || unlockedAt || e.target instanceof HTMLInputElement || e.target instanceof HTMLVideoElement) return;
      if (e.key === 'ArrowRight' && idx >= 0 && idx < total) { e.preventDefault(); void next(); }
      if (e.key === 'ArrowLeft' && idx > 0) { e.preventDefault(); back(); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [next, back, idx, total, unlockOpen, unlockedAt]);

  let body: ReactNode;
  if (loadError !== undefined) {
    const notDrawn = loadError instanceof ApiError && loadError.code === 'NOT_ASSIGNED';
    const missing = loadError instanceof ApiError && loadError.code === 'NOT_FOUND';
    body = (
      <Center>
        <h1 className="m-0 font-head text-[40px] font-semibold">{notDrawn ? "Names haven't been drawn yet" : missing ? "We couldn't find that event" : "We couldn't load the party"}</h1>
        <p className="m-0 max-w-[560px] text-[19px] text-night-muted">
          {notDrawn ? 'Draw names on the dashboard first. Then come back here at the party.' : missing ? 'It may have been deleted.' : `${errorText(loadError).title} ${errorText(loadError).detail ?? ''}`}
        </p>
        {notDrawn || missing ? <CreamLink to={missing ? '/events' : `/events/${eventId}`}>Back</CreamLink>
          : <Button onClick={() => void load()} icon="refresh">Try again</Button>}
      </Center>
    );
  } else if (!event) {
    body = <Loading className="text-night-muted" label="Getting the party ready…" />;
  } else if (unlockedAt) {
    body = (
      <Center>
        <span className="flex size-24 items-center justify-center rounded-full border-2 border-[#2A1E16] bg-[#E3EEDF] text-[#2F5D3A]"><Icon name="check" size={46} /></span>
        <h1 className="m-0 font-head text-[clamp(36px,6vw,52px)] leading-[1.05] font-semibold">Videos unlocked</h1>
        <p className="m-0 max-w-[560px] text-[19px] leading-normal text-night-muted">
          We've emailed all {people(event.participantCount)}. Everyone can now see every pair and watch or download every video from their own link. Videos are kept for 60 days after upload.
        </p>
        <div className="flex flex-wrap justify-center gap-3">
          <ButtonLink to={`/events/${eventId}/videos`} className="min-h-[58px] px-7 text-[19px] shadow-[4px_4px_0_#2A1E16]">See all pairs and videos</ButtonLink>
          <CreamLink to={`/events/${eventId}`}>Back to dashboard</CreamLink>
        </div>
      </Center>
    );
  } else if (idx < 0) {
    body = (
      <Center>
        <div className="rounded-full bg-[#F5EADB] p-[18px]"><PigeonGiftTag label="The pigeon holding a gift tag" /></div>
        <span className="font-hand text-[34px] leading-none font-bold text-night-gold">gather round, flock</span>
        <h1 className="m-0 font-head text-[clamp(40px,7vw,56px)] leading-[1.05] font-semibold">Who had whom?</h1>
        <p className="m-0 max-w-[560px] text-[19px] leading-normal text-night-muted">
          {total} pairs, in a random order picked when you start. Each click shows the next pair and its video. Nobody can skip ahead, you included.
        </p>
        <Button busy={busy} onClick={() => void next()} className="min-h-16 px-9 text-[22px] shadow-[4px_4px_0_#2A1E16]">
          {busy ? 'Revealing…' : 'Reveal the first pair'}
        </Button>
      </Center>
    );
  } else if (idx >= total) {
    body = (
      <Center>
        <div className="rounded-full bg-[#F5EADB] p-[18px]"><PigeonFlying size={120} label="The pigeon flying off with your video" /></div>
        <span className="font-hand text-[34px] leading-none font-bold text-night-gold">that's the whole flock</span>
        <h1 className="m-0 font-head text-[clamp(36px,6vw,52px)] leading-[1.05] font-semibold">All {total} pairs revealed</h1>
        <p className="m-0 max-w-[560px] text-[19px] leading-normal text-night-muted">
          Unlock the videos so everyone can watch and download them on their own phone. Until you do, guests still see only their own santee.
        </p>
        <div className="flex flex-wrap justify-center gap-3">
          <CreamButton onClick={back}>Back to the last pair</CreamButton>
          <Button icon="unlock" onClick={() => setUnlockOpen(true)} className="min-h-[60px] px-[30px] text-[20px] shadow-[4px_4px_0_#2A1E16]">Unlock videos for everyone</Button>
        </div>
      </Center>
    );
  } else if (!pairs[idx]) {
    body = <Loading className="text-night-muted" label="Getting the next pair…" />;
  } else {
    const p = pairs[idx];
    body = (
      <>
        <div className="flex flex-wrap items-center gap-8">
          <div className="min-w-0 flex-[3_1_480px]">
            {p.video ? (
              <div role="group" aria-label={`Video from ${p.santaName} to ${p.santeeName}`}
                className="overflow-hidden rounded-[24px_10px_26px_12px/12px_26px_10px_24px] border-2 border-[#F5EADB] bg-[#18263A]">
                <video key={p.video.url} src={p.video.url} controls playsInline preload="auto" className="block aspect-video w-full bg-[#18263A]" />
              </div>
            ) : (
              <div className="flex aspect-video w-full flex-col items-center justify-center gap-2.5 rounded-[24px_10px_26px_12px/12px_26px_10px_24px] border-2 border-dashed border-[#F5EADB]/50 p-6 text-center">
                <span className="font-hand text-[32px] font-bold text-night-gold">no video for this pair</span>
                <span className="text-[17px] text-night-muted">Ask {firstName(p.santaName)} to say a few words instead!</span>
              </div>
            )}
          </div>
          <h1 className="sr-only" aria-live="polite">Pair {idx + 1} of {total}: {p.santaName} shopped for {p.santeeName}</h1>
          <div className="flex min-w-0 flex-[2_1_320px] flex-col gap-3.5" aria-hidden="true">
            <span className="font-hand text-[30px] leading-none font-bold text-night-gold">pair {idx + 1}</span>
            <div className="flex flex-col gap-1">
              <span className="text-[16px] font-extrabold tracking-[.06em] text-night-muted uppercase">Secret Santa</span>
              <span className="font-head text-[clamp(36px,5vw,48px)] leading-[1.05] font-semibold break-words">{p.santaName}</span>
            </div>
            <span aria-hidden="true" className="flex items-center gap-2.5 text-gold">
              <Icon name="arrowDown" size={40} /><span className="font-hand text-[28px] font-bold">shopped for</span>
            </span>
            <div className="flex flex-col gap-1">
              <span className="text-[16px] font-extrabold tracking-[.06em] text-night-muted uppercase">Santee</span>
              <span className="font-head text-[clamp(36px,5vw,48px)] leading-[1.05] font-semibold break-words">{p.santeeName}</span>
            </div>
            {p.video && <span className="text-[15px] text-night-muted">{duration(p.video.durationSec)} video</span>}
          </div>
        </div>
        <div className="flex flex-wrap justify-between gap-3">
          <CreamButton onClick={back} disabled={idx === 0} icon="arrowLeft">Previous pair</CreamButton>
          <Button busy={busy} onClick={() => void next()} iconAfter={busy ? undefined : 'arrowRight'} className="min-h-14 px-[30px] text-[20px] shadow-[4px_4px_0_#2A1E16]">
            {busy ? 'Revealing…' : idx + 1 >= total ? 'Finish' : 'Next pair'}
          </Button>
        </div>
      </>
    );
  }

  // Where the room is: the pair on screen, not how many the server has handed out.
  const position = idx < 0 ? 0 : idx >= total ? total : idx + 1;
  const showProgress = !!event && !unlockedAt && loadError === undefined;
  const progressLabel = idx < 0 ? `${total} pairs` : idx >= total ? `All ${total} revealed` : `Pair ${position} of ${total}`;
  return (
    <div className="relative flex min-h-dvh flex-col overflow-hidden bg-night text-night-ink">
      <NightSky />
      <header className="relative">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-[#F5EADB]/20 px-8 py-4">
        <div className="flex items-center gap-3">
          <Pigeon size={38} />
          <div className="flex flex-col">
            <span className="font-head text-[20px] font-semibold">{event?.name ?? 'The party'}</span>
            <span className="text-[14px] text-night-muted">The reveal</span>
          </div>
        </div>
        <div className="flex items-center gap-[18px]">
          {showProgress && <span className="font-head text-[20px] font-semibold">{progressLabel}</span>}
          <Link to={`/events/${eventId}`} className="inline-flex min-h-11 items-center text-[15px] font-extrabold text-night-ink">Exit to dashboard</Link>
        </div>
      </div>
      {showProgress && (
        <div role="progressbar" aria-label="Pair on screen" aria-valuemin={0} aria-valuemax={total} aria-valuenow={position} aria-valuetext={progressLabel}
          className="relative h-2 bg-[#F5EADB]/15">
          <div className="h-full bg-gold transition-[width] duration-300" style={{ width: total ? `${(position / total) * 100}%` : 0 }} />
        </div>
      )}
      </header>
      <main className="relative mx-auto flex w-full max-w-[1200px] flex-1 flex-col justify-center gap-7 px-8 py-10">{body}</main>

      {event && !unlockedAt && (
        <UnlockDialog open={unlockOpen} event={event} onClose={() => setUnlockOpen(false)}
          onUnlocked={(at) => { setUnlockOpen(false); setUnlockedAt(at); }} />
      )}
    </div>
  );
}

function Center({ children }: { children: ReactNode }) {
  return <div className="flex flex-col items-center gap-4 text-center">{children}</div>;
}

/** The cream secondary button on the night sky (same in both themes). */
const cream = 'inline-flex min-h-14 items-center justify-center gap-2 rounded-btn2 border-2 border-[#2A1E16] bg-[#FFFDF8] px-6 font-head text-[18px] font-semibold text-[#2A1E16] no-underline';

function CreamButton({ onClick, disabled, icon, children }: { onClick: () => void; disabled?: boolean; icon?: 'arrowLeft'; children: ReactNode }) {
  return <button type="button" onClick={onClick} disabled={disabled} className={cream}>{icon && <Icon name={icon} />}{children}</button>;
}

function CreamLink({ to, children }: { to: string; children: ReactNode }) {
  return <Link to={to} className={cream}>{children}</Link>;
}

function UnlockDialog({ open, event, onClose, onUnlocked }: { open: boolean; event: Event; onClose: () => void; onUnlocked: (at: string) => void }) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const unlock = async () => {
    setBusy(true);
    try {
      const r = await api<{ videosUnlockedAt: string }>('host', 'POST', `/v1/events/${event.eventId}/unlock`);
      onUnlocked(r.videosUnlockedAt);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'INTERNAL') {
        // The videos are unlocked even when the emails couldn't be queued; pressing again resends them.
        toast.show({ title: "Unlocked, but the emails didn't send.", detail: 'Press Unlock again to resend them.' });
      } else toast.show(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} alert busy={busy} onClose={onClose} title="Unlock videos for everyone?"
      actions={<>
        <Button variant="secondary" size="sm" onClick={onClose} disabled={busy}>Not yet</Button>
        <Button size="sm" busy={busy} onClick={() => void unlock()}>{busy ? 'Unlocking…' : 'Unlock and email everyone'}</Button>
      </>}>
      <DialogList>
        <DialogItem icon={<Icon name="eye" className="mt-0.5 text-pine" />}>Every guest sees every pair and can watch and download every video.</DialogItem>
        <DialogItem icon={<Icon name="mail" className="mt-0.5 text-gold-text" />}>All {people(event.participantCount)} get an email saying the videos are open. It doesn't name any pairs.</DialogItem>
        <DialogItem icon={<Icon name="alert" className="mt-0.5 text-primary-text" />}><strong>This can't be undone.</strong> Videos can't be locked again.</DialogItem>
      </DialogList>
    </Dialog>
  );
}

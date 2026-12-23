import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, RevealSantee } from '../api/types';
import { Button, ButtonLink } from '../components/Button';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Loading } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { Pigeon, PigeonGiftTag } from '../components/Mascot';
import { NightSky } from '../components/NightSky';
import { errorText, useToast } from '../components/Toast';
import { duration, people, VIDEO_KEEP_DAYS } from '../lib/format';
import { YouTubeEmbed } from '../video/YouTube';

interface Reveal { santees: RevealSantee[]; videosUnlockedAt?: string }

const openKey = (eventId: string) => `flockmas.party.open.${eventId}`;

export default function Party() {
  const { eventId = '' } = useParams();
  const [params] = useSearchParams();
  const toast = useToast();
  const [event, setEvent] = useState<Event>();
  const [santees, setSantees] = useState<RevealSantee[]>([]);
  const [unlockedAt, setUnlockedAt] = useState<string>();
  const [openId, setOpenId] = useState(() => sessionStorage.getItem(openKey(eventId)));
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
      setSantees(rv.santees);
      setUnlockedAt(rv.videosUnlockedAt);
      setLoadError(undefined);
      return ev;
    } catch (e) {
      setLoadError(e);
    }
  }, [eventId]);
  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    if (openId) sessionStorage.setItem(openKey(eventId), openId);
    else sessionStorage.removeItem(openKey(eventId));
  }, [eventId, openId]);

  const reveal = useCallback(async (santeeId: string) => {
    setBusy(true);
    try {
      const r = await api<{ santeeId: string; santaName: string }>('host', 'POST', `/v1/events/${eventId}/reveal/${santeeId}`);
      setSantees((ss) => ss.map((s) => (s.santeeId === r.santeeId ? { ...s, santaName: r.santaName } : s)));
    } catch (e) {
      toast.show(e);
    } finally {
      setBusy(false);
    }
  }, [eventId, toast]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && openId && !unlockOpen) setOpenId(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [openId, unlockOpen]);

  const sendUnlockEmails = async () => {
    setBusy(true);
    try {
      await api('host', 'POST', `/v1/events/${eventId}/unlock`);
      setEvent((ev) => ev && { ...ev, unlockEmailsPending: false });
    } catch (e) {
      toast.show(e);
    } finally {
      setBusy(false);
    }
  };

  // The unlock is saved before its emails are queued, so after a server error ask what happened.
  const unlockFailed = async (e: unknown) => {
    const ev = e instanceof ApiError && e.code === 'INTERNAL' ? await load() : undefined;
    if (!ev?.videosUnlockedAt) { toast.show(e); return; }
    setUnlockOpen(false);
    setOpenId(null);
    toast.show({ title: "Unlocked, but the emails didn't send.", detail: 'Press “Send them now” to try again.' });
  };

  const total = santees.length;
  const revealed = santees.filter((s) => s.santaName).length;
  const open = santees.find((s) => s.santeeId === openId);
  const allRevealed = total > 0 && revealed >= total;
  // Events unlocked before every reveal was required keep the reveal open, so it can be finished. The pair just
  // revealed stays on screen until the host moves on.
  const finished = !!unlockedAt && allRevealed && !open;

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
  } else if (finished) {
    body = (
      <Center>
        <span className="flex size-24 items-center justify-center rounded-full border-2 border-[#2A1E16] bg-[#E3EEDF] text-[#2F5D3A]"><Icon name="check" size={46} /></span>
        <h1 className="m-0 font-head text-[clamp(36px,6vw,52px)] leading-[1.05] font-semibold">Videos unlocked</h1>
        <p className="m-0 max-w-[560px] text-[19px] leading-normal text-night-muted">
          {event.unlockEmailsPending ? "The emails didn't go out, so nobody has been told yet." : `We've emailed all ${people(event.participantCount)}.`} Everyone can now see every pair and watch or download every video from their own link. Videos are kept for {VIDEO_KEEP_DAYS} days after upload.
        </p>
        <div className="flex flex-wrap justify-center gap-3">
          {event.unlockEmailsPending && (
            <Button icon="mail" busy={busy} onClick={() => void sendUnlockEmails()} className="min-h-[58px] px-7 text-[19px] shadow-[4px_4px_0_#2A1E16]">
              {busy ? 'Sending…' : 'Send them now'}
            </Button>
          )}
          <ButtonLink to={`/events/${eventId}/videos`} className="min-h-[58px] px-7 text-[19px] shadow-[4px_4px_0_#2A1E16]">See all pairs and videos</ButtonLink>
          <CreamLink to={`/events/${eventId}`}>Back to dashboard</CreamLink>
        </div>
      </Center>
    );
  } else if (open) {
    body = (
      <>
        <div className="flex flex-wrap items-center gap-8">
          <div className="min-w-0 flex-[3_1_480px]">
            {open.video ? (
              <div role="group" aria-label={`Video for ${open.santeeName}`}
                className="overflow-hidden rounded-[24px_10px_26px_12px/12px_26px_10px_24px] border-2 border-[#F5EADB] bg-[#18263A]">
                {open.video.url
                  ? <video key={open.video.url} src={open.video.url} controls playsInline preload="auto" className="block aspect-video w-full bg-[#18263A]" />
                  : open.video.youtubeId && <YouTubeEmbed key={open.video.youtubeId} id={open.video.youtubeId} label={`Video for ${open.santeeName}`} />}
              </div>
            ) : (
              <div className="flex aspect-video w-full flex-col items-center justify-center gap-2.5 rounded-[24px_10px_26px_12px/12px_26px_10px_24px] border-2 border-dashed border-[#F5EADB]/50 p-6 text-center">
                <span className="font-hand text-[32px] font-bold text-night-gold">no video for {open.santeeName}</span>
                <span className="text-[17px] text-night-muted">Their Secret Santa can say a few words instead!</span>
              </div>
            )}
          </div>
          <div className="flex min-w-0 flex-[2_1_320px] flex-col gap-3.5">
            <div className="flex flex-col gap-1">
              <span className="text-[16px] font-extrabold tracking-[.06em] text-night-muted uppercase">Santee</span>
              <h1 className="m-0 font-head text-[clamp(36px,5vw,48px)] leading-[1.05] font-semibold break-words">{open.santeeName}</h1>
              {open.video && <span className="text-[15px] text-night-muted">{open.video.youtubeId ? 'YouTube video' : `${duration(open.video.durationSec)} video`}</span>}
            </div>
            <span aria-hidden="true" className="flex items-center gap-2.5 text-gold">
              <Icon name="arrowDown" size={40} /><span className="font-hand text-[28px] font-bold">a gift from</span>
            </span>
            <div className="flex flex-col gap-1" aria-live="polite">
              <span className="text-[16px] font-extrabold tracking-[.06em] text-night-muted uppercase">Secret Santa</span>
              {open.santaName
                ? <span className="font-head text-[clamp(36px,5vw,48px)] leading-[1.05] font-semibold break-words">{open.santaName}</span>
                : <span className="font-hand text-[clamp(36px,5vw,48px)] leading-[1.05] font-bold text-night-gold">who could it be?</span>}
            </div>
            {!open.santaName && (
              <Button busy={busy} icon="eye" onClick={() => void reveal(open.santeeId)} className="min-h-14 self-start px-[30px] text-[20px] shadow-[4px_4px_0_#2A1E16]">
                {busy ? 'Revealing…' : 'Reveal the Secret Santa'}
              </Button>
            )}
          </div>
        </div>
        <div className="flex flex-wrap justify-between gap-3">
          <CreamButton onClick={() => setOpenId(null)} icon="arrowLeft">Back to everyone</CreamButton>
          {open.santaName && (
            <Button onClick={() => setOpenId(null)} iconAfter="arrowRight" className="min-h-14 px-[30px] text-[20px] shadow-[4px_4px_0_#2A1E16]">Pick the next person</Button>
          )}
        </div>
      </>
    );
  } else {
    body = (
      <div className="flex flex-col gap-8">
        <Center>
          <div className="rounded-full bg-[#F5EADB] p-[14px]"><PigeonGiftTag size={72} label="The pigeon holding a gift tag" /></div>
          <span className="font-hand text-[34px] leading-none font-bold text-night-gold">gather round, flock</span>
          <h1 className="m-0 font-head text-[clamp(36px,6vw,52px)] leading-[1.05] font-semibold">Who's opening a gift?</h1>
          <p className="m-0 max-w-[560px] text-[19px] leading-normal text-night-muted">
            Pick their name to play their video. Their Secret Santa stays hidden until you reveal it.
          </p>
        </Center>
        <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-4 p-0">
          {santees.map((s) => (
            <li key={s.santeeId}>
              <button type="button" onClick={() => setOpenId(s.santeeId)}
                className={`flex min-h-[96px] w-full flex-col items-start justify-center gap-1.5 rounded-[18px_8px_20px_10px/10px_20px_8px_18px] border-2 px-5 py-4 text-left ${s.santaName ? 'border-[#F5EADB]/30 bg-[#F5EADB]/10 text-night-ink' : 'border-[#2A1E16] bg-[#FFFDF8] text-[#2A1E16] shadow-[4px_4px_0_#2A1E16]'}`}>
                <span className="font-head text-[24px] leading-tight font-semibold break-words">{s.santeeName}</span>
                <span className={`flex items-center gap-1.5 text-[15px] font-bold ${s.santaName ? 'text-night-muted' : 'text-[#6B5B4E]'}`}>
                  {s.santaName
                    ? <><Icon name="check" size={16} />from {s.santaName}</>
                    : s.video ? <><Icon name="play" size={16} />video ready</> : <><Icon name="videoOff" size={16} />no video</>}
                </span>
              </button>
            </li>
          ))}
        </ul>
        <Center>
          {unlockedAt ? (
            <p className="m-0 text-[19px] text-night-muted">The videos are already unlocked. Reveal the rest to finish the party.</p>
          ) : allRevealed ? (
            <>
              <p className="m-0 text-[19px] text-night-muted">Everyone's Secret Santa is revealed. Unlock the videos so everyone can watch them on their own phone.</p>
              <Button icon="unlock" onClick={() => setUnlockOpen(true)} className="min-h-[56px] px-7 text-[19px] shadow-[4px_4px_0_#2A1E16]">Unlock videos for everyone</Button>
            </>
          ) : (
            <p className="m-0 flex items-center gap-2 text-[19px] text-night-muted">
              <Icon name="lock" size={20} />
              {total - revealed === 1 ? 'Reveal the last Secret Santa' : `Reveal the other ${total - revealed} Secret Santas`} to unlock the videos for everyone.
            </p>
          )}
        </Center>
      </div>
    );
  }

  const showProgress = !!event && !finished && loadError === undefined;
  const progressLabel = `${revealed} of ${total} revealed`;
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
        <div role="progressbar" aria-label="Secret Santas revealed" aria-valuemin={0} aria-valuemax={total} aria-valuenow={revealed} aria-valuetext={progressLabel}
          className="relative h-2 bg-[#F5EADB]/15">
          <div className="h-full bg-gold transition-[width] duration-300" style={{ width: total ? `${(revealed / total) * 100}%` : 0 }} />
        </div>
      )}
      </header>
      <main className="relative mx-auto flex w-full max-w-[1200px] flex-1 flex-col justify-center gap-7 px-8 py-10">{body}</main>

      {event && !unlockedAt && allRevealed && (
        <UnlockDialog open={unlockOpen} event={event} onClose={() => setUnlockOpen(false)}
          onFailed={unlockFailed}
          onUnlocked={(at) => { setUnlockOpen(false); setOpenId(null); setUnlockedAt(at); }} />
      )}
    </div>
  );
}

function Center({ children }: { children: ReactNode }) {
  return <div className="flex flex-col items-center gap-4 text-center">{children}</div>;
}

const cream = 'inline-flex min-h-14 items-center justify-center gap-2 rounded-btn2 border-2 border-[#2A1E16] bg-[#FFFDF8] px-6 font-head text-[18px] font-semibold text-[#2A1E16] no-underline';

function CreamButton({ onClick, disabled, icon, children }: { onClick: () => void; disabled?: boolean; icon?: 'arrowLeft'; children: ReactNode }) {
  return <button type="button" onClick={onClick} disabled={disabled} className={cream}>{icon && <Icon name={icon} />}{children}</button>;
}

function CreamLink({ to, children }: { to: string; children: ReactNode }) {
  return <Link to={to} className={cream}>{children}</Link>;
}

function UnlockDialog({ open, event, onClose, onFailed, onUnlocked }: {
  open: boolean; event: Event; onClose: () => void; onFailed: (e: unknown) => Promise<void>; onUnlocked: (at: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const unlock = async () => {
    setBusy(true);
    try {
      const r = await api<{ videosUnlockedAt: string }>('host', 'POST', `/v1/events/${event.eventId}/unlock`);
      onUnlocked(r.videosUnlockedAt);
    } catch (e) {
      await onFailed(e);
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

import { useCallback, useEffect, useState } from 'react';
import { api } from '../api/client';
import type { Event, RevealSantee, Supercut, SupercutFile, SkipReason } from '../api/types';
import { Button, ButtonLink } from '../components/Button';
import { Notice, Spinner } from '../components/Feedback';
import { Icon } from '../components/Icon';
import { errorText, useToast } from '../components/Toast';
import { cn } from '../lib/cn';
import { duration, shortDate, VIDEO_KEEP_DAYS } from '../lib/format';
import { ClipOrder, useClipOrder } from './ClipOrder';

export const MAX_SUPERCUT_GUESTS = 30;
const POLL_MS = 3000;

const reasons: Record<SkipReason, string> = {
  youtube: 'YouTube link',
  expired: `older than ${VIDEO_KEEP_DAYS} days`,
  missing: 'video was deleted',
  failed: "couldn't be converted",
};

const shell = 'flex flex-col gap-3.5 rounded-card border-2 border-card-border bg-gold-soft p-[18px]';

function Heading({ eyebrow, title }: { eyebrow: string; title: string }) {
  return (
    <div className="flex flex-col gap-0.5">
      <span className="font-hand text-[24px] leading-none font-bold text-primary-text">{eyebrow}</span>
      <h2 className="m-0 font-head text-[22px] leading-tight font-semibold">{title}</h2>
    </div>
  );
}

/** The finished supercut: player, download and how long it's kept. Hosts and guests see the same. */
export function SupercutPlayer({ file, eventName, className }: { file: SupercutFile; eventName: string; className?: string }) {
  return (
    <section aria-labelledby="supercut-title" className={cn(shell, className)}>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-0.5">
          <span className="font-hand text-[24px] leading-none font-bold text-primary-text">every video, one movie</span>
          <h2 id="supercut-title" className="m-0 font-head text-[22px] leading-tight font-semibold">The supercut</h2>
          <span className="text-[14px] text-muted">{duration(file.durationSec)} · available until {shortDate(file.expiresAt)}</span>
        </div>
        <a href={file.downloadUrl} download className="inline-flex min-h-11 items-center gap-2 rounded-btn2 border-2 border-ink bg-surface px-4 font-head text-[15px] font-semibold text-ink no-underline">
          <Icon name="download" size={18} />Download
        </a>
      </div>
      <video src={file.url} controls playsInline preload="metadata" aria-label={`Supercut of ${eventName}`}
        className="block aspect-video max-h-[70vh] w-full rounded-[14px] bg-night" />
      <span className="text-[13px] text-muted">It's deleted after {shortDate(file.expiresAt)}. Download it to keep it.</span>
    </section>
  );
}

function Skipped({ list }: { list: Supercut['skipped'] }) {
  if (!list.length) return null;
  return (
    <details className="text-[14px] text-muted">
      <summary className="cursor-pointer font-extrabold">{list.length === 1 ? '1 video was left out' : `${list.length} videos were left out`}</summary>
      <ul className="m-0 mt-1.5 flex list-none flex-col gap-1 p-0">
        {list.map((s) => <li key={`${s.santaName}-${s.santeeName}`}>{s.santaName} → {s.santeeName}: {reasons[s.reason] ?? s.reason}</li>)}
      </ul>
    </details>
  );
}

/**
 * The host's supercut card at the top of their videos page. Shows nothing for events too big for a supercut or with
 * no uploaded videos and no finished supercut; otherwise the suggestion, the build's progress, a retry, or the finished supercut.
 */
export function HostSupercut({ event, santees }: { event: Event; santees: RevealSantee[] }) {
  const toast = useToast();
  const [cut, setCut] = useState<Supercut | null>();
  const [triesLeft, setTriesLeft] = useState(3);
  const [loadError, setLoadError] = useState<unknown>();
  const [starting, setStarting] = useState(false);
  const path = `/v1/events/${event.eventId}/supercut`;
  const clips = santees.filter((s) => s.video?.url);
  const allRevealed = santees.every((s) => s.santaName);
  const { order, mode, start: chainStart, setMode, setStart, setCustom } = useClipOrder(event.eventId, santees, clips);
  const tooBig = event.participantCount > MAX_SUPERCUT_GUESTS;

  const load = useCallback(async () => {
    try {
      const r = await api<{ supercut: Supercut | null; triesLeft: number }>('host', 'GET', path);
      setCut(r.supercut);
      setTriesLeft(r.triesLeft);
      setLoadError(undefined);
    } catch (e) {
      setLoadError(e);
    }
  }, [path]);
  useEffect(() => { if (!tooBig) void load(); }, [load, tooBig]);

  const building = cut?.status === 'building';
  useEffect(() => {
    if (!building) return;
    const t = setInterval(() => { if (document.visibilityState === 'visible') void load(); }, POLL_MS);
    return () => clearInterval(t);
  }, [building, load]);

  const start = async () => {
    setStarting(true);
    try {
      const r = await api<{ supercut: Supercut }>('host', 'POST', path, { order: order.map((c) => c.santeeId) });
      setCut(r.supercut);
    } catch (e) {
      toast.show(e);
      void load();
    } finally {
      setStarting(false);
    }
  };

  // A finished supercut can outlast the videos it was made from.
  if (tooBig || (!clips.length && !cut?.ready)) return null;
  if (cut?.status === 'ready' && cut.ready) {
    return (
      <div className="flex flex-col gap-2">
        <SupercutPlayer file={cut.ready} eventName={event.name} />
        <Skipped list={cut.skipped} />
      </div>
    );
  }
  if (loadError !== undefined) {
    return (
      <section className={shell}>
        <Heading eyebrow="want to save this memory?" title="Save a supercut" />
        <Notice tone="red">{errorText(loadError).title} {errorText(loadError).detail}</Notice>
        <Button variant="secondary" size="xs" icon="refresh" className="self-start" onClick={() => void load()}>Try again</Button>
      </section>
    );
  }
  if (cut === undefined) return null;

  if (building) {
    const pct = cut.clipsTotal ? Math.round((cut.clipsDone / cut.clipsTotal) * 100) : 0;
    const label = `${cut.clipsDone} of ${cut.clipsTotal} videos ready`;
    return (
      <section aria-labelledby="supercut-title" className={shell}>
        <div className="flex items-center gap-3">
          <Spinner size={24} className="text-primary-text" />
          <div className="flex flex-col gap-0.5">
            <h2 id="supercut-title" className="m-0 font-head text-[22px] leading-tight font-semibold">Making your supercut…</h2>
            <span className="text-[14px] text-muted" aria-live="polite">{cut.clipsDone >= cut.clipsTotal ? 'Joining the videos together' : label}</span>
          </div>
        </div>
        <div role="progressbar" aria-label="Supercut progress" aria-valuemin={0} aria-valuemax={cut.clipsTotal} aria-valuenow={cut.clipsDone} aria-valuetext={label}
          className="h-2.5 overflow-hidden rounded-full bg-surface">
          <div className="h-full bg-primary transition-[width] duration-500" style={{ width: `${pct}%` }} />
        </div>
        <span className="text-[14px] text-muted">This can take a few minutes. You can leave this page; it keeps going, and everyone sees it here when it's done.</span>
        <Skipped list={cut.skipped} />
      </section>
    );
  }

  const failed = cut?.status === 'failed';
  const youtube = santees.filter((s) => s.video?.youtubeId).length;
  const total = clips.reduce((sum, p) => sum + (p.video?.durationSec ?? 0), 0);
  return (
    <section aria-labelledby="supercut-title" className={shell}>
      <div className="flex flex-col gap-0.5">
        <span className="font-hand text-[24px] leading-none font-bold text-primary-text">want to save this memory?</span>
        <h2 id="supercut-title" className="m-0 font-head text-[22px] leading-tight font-semibold">Save a supercut</h2>
      </div>
      {failed ? (
        <Notice tone="red">
          {cut.error ?? "We couldn't make the supercut."}{' '}
          {triesLeft > 0 ? (triesLeft === 1 ? 'You can try 1 more time.' : `You can try ${triesLeft} more times.`) : "It can't be tried again."}
        </Notice>
      ) : (
        <span className="text-[15px] leading-normal">
          Join {clips.length === 1 ? 'the video' : `all ${clips.length} videos`} ({duration(total)}) into one movie. Everyone in the flock can watch and download it.
          {youtube > 0 && <span className="text-muted"> YouTube links can't go in{youtube === 1 ? '' : ` (${youtube})`}.</span>}
        </span>
      )}
      {!allRevealed ? (
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[14px] text-muted">Reveal every Secret Santa at the party first.</span>
          <ButtonLink to={`/events/${event.eventId}/party`} variant="secondary" size="xs" icon="gift">Go to the party reveal</ButtonLink>
        </div>
      ) : triesLeft > 0 && (
        <>
          {clips.length > 1 && <ClipOrder clips={order} all={santees} mode={mode} start={chainStart} onMode={setMode} onStart={setStart} onCustom={setCustom} disabled={starting} />}
          <Button size="xs" icon={failed ? 'refresh' : 'video'} busy={starting} className="self-start" onClick={() => void start()}>
            {starting ? 'Starting…' : failed ? 'Try again' : 'Save a supercut'}
          </Button>
        </>
      )}
      {cut && <Skipped list={cut.skipped} />}
    </section>
  );
}

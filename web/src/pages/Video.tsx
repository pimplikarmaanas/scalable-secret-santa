import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, MyVideo, PairVideo, Upload } from '../api/types';
import { useGuest } from '../auth/guest';
import { Button, ButtonLink } from '../components/Button';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Chip, Loading, Notice } from '../components/Feedback';
import { LoadFailed } from '../components/LoadFailed';
import { Icon } from '../components/Icon';
import { PigeonFlying, PigeonMailbox } from '../components/Mascot';
import { useToast } from '../components/Toast';
import { Tabs } from '../components/Toggle';
import { GuestLayout } from '../layouts/GuestLayout';
import { cn } from '../lib/cn';
import { duration, firstName, shortDate, VIDEO_KEEP_DAYS } from '../lib/format';
import { UnwrapFirst } from '../components/UnwrapFirst';
import { isUnwrapped } from '../lib/unwrap';
import { useAsync } from '../lib/useAsync';
import { TextField } from '../components/Form';
import { canRecord, Recorder } from '../video/Recorder';
import { checkFile, megabytes, postToS3 } from '../video/upload';
import { YouTubeEmbed } from '../video/YouTube';

type Tab = 'send' | 'receive';
const POLL_MS = 4000;
// Conversion takes up to 15 minutes. After a while longer something needed a retry, so check less often.
const POLL_FAST_FOR_MS = 20 * 60 * 1000;
const POLL_SLOW_MS = 30_000;
const KEEP_NOTE = `Videos are kept for ${VIDEO_KEEP_DAYS} days after upload, so download any you want to keep.`;

export default function Video() {
  const { data } = useGuest();
  const { event, me, host } = data;
  const [params, setParams] = useSearchParams();
  const tab: Tab = params.get('tab') === 'receive' ? 'receive' : 'send';
  const drawn = event.status === 'assigned';
  const santee = useAsync(
    () => (drawn ? api<{ santee: { name: string } }>('guest', 'GET', '/v1/me/santee').then((r) => r.santee.name) : Promise.resolve(null)),
    [drawn],
  );
  const santeeName = santee.data && isUnwrapped(event.eventId, me.participantId, santee.data) ? santee.data : null;
  const santeeFirst = santeeName ? firstName(santeeName) : null;
  const hostFirst = host.name ? firstName(host.name) : undefined;

  return (
    <GuestLayout name={me.name}>
      <Tabs label="Which video" idPrefix="video" value={tab} onChange={(t) => setParams(t === 'send' ? {} : { tab: t }, { replace: true })}
        options={[{ value: 'send', label: santeeFirst ? `For ${santeeFirst}` : 'My video' }, { value: 'receive', label: 'From my Santa' }]} />
      <div id={`video-panel-${tab}`} role="tabpanel" aria-labelledby={`video-tab-${tab}`} className="flex flex-col gap-4">
        {tab === 'receive' ? <Receive event={event} hostFirst={hostFirst} />
          : !drawn ? <NotYet />
            : santee.data === undefined ? (santee.error !== undefined
              ? <LoadFailed error={santee.error} retry={() => void santee.reload()} retrying={santee.loading} />
              : <Loading />)
              : !santeeFirst ? <UnwrapFirst>Then you can record a video for them here.</UnwrapFirst>
                : <Send event={event} santeeFirst={santeeFirst} hostFirst={hostFirst} />}
      </div>
    </GuestLayout>
  );
}

function NotYet() {
  return (
    <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
      <PigeonMailbox size={130} label="The pigeon waving from a mailbox" />
      <h1 className="m-0 font-head text-[22px] font-semibold">Videos start after the draw</h1>
      <p className="m-0 text-[15px] leading-normal text-muted">Once you know who you're buying for, you can record a short hello for them here.</p>
    </div>
  );
}

type Local =
  | { mode: 'idle' }
  | { mode: 'recording' }
  | { mode: 'link' }
  | { mode: 'preview'; file: File; type: string; seconds: number | null; url: string }
  | { mode: 'uploading'; file: File; fraction: number }
  | { mode: 'stopped'; file: File; type: string; seconds: number | null; fraction: number };

function Send({ event, santeeFirst, hostFirst }: { event: Event; santeeFirst: string; hostFirst?: string }) {
  const toast = useToast();
  const [mine, setMine] = useState<MyVideo | null | undefined>(undefined);
  const [loadError, setLoadError] = useState<unknown>();
  const [draft, setLocal] = useState<Local>({ mode: 'idle' });
  // No new videos after the unlock. An upload already on its way may finish.
  const closed = !!event.videosUnlockedAt;
  const local: Local = closed && draft.mode !== 'uploading' ? { mode: 'idle' } : draft;
  const [problem, setProblem] = useState('');
  const [lastName, setLastName] = useState<string | null>(null);
  const [replacing, setReplacing] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleted, setDeleted] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const cancelUpload = useRef<(() => void) | null>(null);

  const load = useCallback(async () => {
    try {
      const r = await api<{ video: MyVideo }>('guest', 'GET', '/v1/me/video');
      setMine(r.video);
      setLoadError(undefined);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'NOT_FOUND') setMine(null);
      else setLoadError(e);
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  const busyOnServer = mine?.status === 'uploading' || mine?.status === 'processing';
  const playable = !!(mine?.url || mine?.youtubeId);
  useEffect(() => {
    if (!busyOnServer || local.mode !== 'idle') return;
    const began = Date.now();
    let stopped = false;
    let timer: number;
    const next = () => {
      timer = window.setTimeout(async () => {
        if (document.visibilityState === 'visible') await load();
        if (!stopped) next();
      }, Date.now() - began < POLL_FAST_FOR_MS ? POLL_MS : POLL_SLOW_MS);
    };
    next();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [busyOnServer, local.mode, load]);

  const previewUrl = local.mode === 'preview' ? local.url : null;
  useEffect(() => () => { if (previewUrl) URL.revokeObjectURL(previewUrl); }, [previewUrl]);
  useEffect(() => () => cancelUpload.current?.(), []);

  const choose = async (file: File) => {
    setProblem('');
    const checked = await checkFile(file);
    if ('problem' in checked) { setProblem(checked.problem); setLocal({ mode: 'idle' }); return; }
    setLocal({ mode: 'preview', file, type: checked.type, seconds: checked.seconds, url: URL.createObjectURL(file) });
  };

  const send = async (file: File, type: string, seconds: number | null) => {
    // Leaving the preview revoked its URL, so going back needs a new one.
    const backToPreview = () => setLocal({ mode: 'preview', file, type, seconds, url: URL.createObjectURL(file) });
    setLocal({ mode: 'uploading', file, fraction: 0 });
    setLastName(file.name);
    let upload: Upload;
    try {
      upload = (await api<{ upload: Upload }>('guest', 'POST', '/v1/me/video/upload', { contentType: type, size: file.size })).upload;
    } catch (err) {
      toast.show(err);
      backToPreview();
      return;
    }
    const job = postToS3(upload, file, file.name, (fraction) => setLocal((l) => (l.mode === 'uploading' ? { ...l, fraction } : l)));
    cancelUpload.current = job.cancel;
    try {
      await job.done;
      cancelUpload.current = null;
      setMine((m) => ({ ...(m ?? { updatedAt: new Date().toISOString() }), status: 'processing', error: undefined }));
      setLocal({ mode: 'idle' });
      setReplacing(false);
      void load();
    } catch (err) {
      cancelUpload.current = null;
      if (err instanceof DOMException && err.name === 'AbortError') {
        try {
          await api('guest', 'DELETE', '/v1/me/video/upload');
          backToPreview();
          void load();
        } catch (cancelErr) {
          if (cancelErr instanceof ApiError && cancelErr.code === 'CONFLICT') {
            setLocal({ mode: 'idle' });
            setReplacing(false);
            void load();
          } else if (cancelErr instanceof ApiError && cancelErr.code === 'NOT_FOUND') {
            backToPreview();
          } else {
            backToPreview();
            toast.show(cancelErr);
          }
        }
      } else {
        setLocal((l) => ({ mode: 'stopped', file, type, seconds, fraction: l.mode === 'uploading' ? l.fraction : 0 }));
      }
    }
  };

  const remove = async () => {
    setDeleting(true);
    try {
      await api('guest', 'DELETE', '/v1/me/video');
    } catch (err) {
      if (!(err instanceof ApiError && err.code === 'NOT_FOUND')) {
        toast.show(err);
        return;
      }
    } finally {
      setDeleting(false);
    }
    setConfirmDelete(false);
    setMine(null);
    setReplacing(false);
    setLastName(null);
    setDeleted(true);
  };
  const deleteButton = !closed && (
    <Button variant="text" size="sm" icon="trash" className="self-center" onClick={() => setConfirmDelete(true)}>Delete video</Button>
  );

  const saveLink = async (url: string) => {
    try {
      const r = await api<{ video: MyVideo }>('guest', 'PUT', '/v1/me/video/link', { url });
      setMine(r.video);
      setLocal({ mode: 'idle' });
      setReplacing(false);
      setLastName(null);
      setDeleted(false);
      return '';
    } catch (err) {
      if (err instanceof ApiError && err.status === 400) return "That doesn't look like a YouTube video link. Copy it from YouTube's Share button.";
      toast.show(err);
      return '';
    }
  };

  const pick = () => fileInput.current?.click();
  const startOver = () => { setProblem(''); setLocal({ mode: 'idle' }); setReplacing(true); };

  let body: ReactNode;
  if (local.mode === 'recording') {
    body = <Recorder onCancel={startOver} onDone={(f) => void choose(f)} />;
  } else if (local.mode === 'link') {
    body = <LinkForm onSave={saveLink} onCancel={startOver} />;
  } else if (local.mode === 'preview') {
    body = (
      <>
        <h2 className="m-0 font-head text-[20px] font-semibold">Preview before uploading</h2>
        <Player src={local.url} label="Preview of your video" />
        <p className="m-0 text-[14px] text-muted">{[local.seconds && duration(local.seconds), megabytes(local.file.size)].filter(Boolean).join(' · ')}</p>
        <Button icon="upload" className="min-h-14" onClick={() => void send(local.file, local.type, local.seconds)}>Save it for the party</Button>
        <Button variant="secondary" onClick={startOver}>Re-record or pick another</Button>
      </>
    );
  } else if (local.mode === 'uploading') {
    const pct = Math.round(local.fraction * 100);
    body = (
      <div className="flex flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-4">
        <div className="flex items-center gap-3">
          <span className="flex size-12 shrink-0 items-center justify-center rounded-[12px_4px_12px_4px] bg-night text-white"><Icon name="video" size={22} /></span>
          <div className="flex min-w-0 flex-1 flex-col">
            <span className="truncate text-[15px] font-extrabold">{local.file.name}</span>
            <span className="text-[13px] text-muted">{(local.file.size * local.fraction / 1048576).toFixed(1)} of {megabytes(local.file.size)}</span>
          </div>
          <span className="font-head text-[20px] font-semibold">{pct}%</span>
        </div>
        <div role="progressbar" aria-label="Upload progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}
          className="h-3.5 overflow-hidden rounded-[7px] border-2 border-card-border bg-skeleton">
          <div className="h-full bg-pine transition-[width] duration-200" style={{ width: `${pct}%` }} />
        </div>
        <p className="m-0 text-[14px] text-muted">Keep this page open until the upload finishes. After that you can close it.</p>
        <Button variant="secondary" size="xs" className="self-start" onClick={() => cancelUpload.current?.()}>Cancel</Button>
      </div>
    );
  } else if (local.mode === 'stopped') {
    body = (
      <div role="alert" className="flex flex-col gap-3 rounded-[18px] border-2 border-card-border bg-primary-soft p-4">
        <div className="flex gap-2.5">
          <Icon name="alert" size={22} className="text-primary-text" />
          <span className="text-[15px] leading-[1.45]"><strong>Upload stopped at {Math.round(local.fraction * 100)}%.</strong> Check your connection and try again. Nothing was sent.</span>
        </div>
        <Button icon="refresh" onClick={() => void send(local.file, local.type, local.seconds)}>Retry upload</Button>
        <Button variant="secondary" size="sm" onClick={startOver}>Pick another video</Button>
      </div>
    );
  } else if (mine === undefined) {
    body = loadError !== undefined
      ? <LoadFailed error={loadError} retry={() => { setLoadError(undefined); void load(); }} />
      : <Loading label="Checking your video…" />;
  } else if (busyOnServer) {
    const waiting = mine?.status === 'uploading' && !lastName;
    body = (
      <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-5 text-center" role="status">
        <span className="flex size-16 items-center justify-center rounded-full border-2 border-card-border bg-gold-soft text-gold-text"><Icon name="refresh" size={30} className="animate-spin [animation-duration:2.4s]" /></span>
        <strong className="font-head text-[22px] font-semibold">{waiting ? 'Waiting for your upload…' : 'Uploaded! Getting it ready…'}</strong>
        <span className="text-[15px] leading-normal text-muted">
          {waiting
            ? `An upload was started but hasn’t arrived yet.${closed ? '' : ' If you closed the page while it was sending, pick the video again.'}`
            : <>We're converting {lastName ?? 'your video'} so it plays on every phone and browser. A long clip can take up to 15 minutes.</>}
        </span>
        <p className="m-0 rounded-[14px] bg-surface2 px-3 py-2.5 text-left text-[14px] leading-[1.45]">You can close this page. If anything goes wrong, we'll email you (never {santeeFirst}).</p>
        {playable && <Notice tone="pine" icon="check" className="text-left text-[14px]">Your earlier video stays saved until this one is ready.</Notice>}
        {waiting && !closed && <Button variant="secondary" size="sm" onClick={startOver}>Record or pick it again</Button>}
      </div>
    );
  } else if (mine?.status === 'failed') {
    body = (
      <div role="alert" className="flex flex-col gap-3 rounded-[18px] border-2 border-card-border bg-primary-soft p-4">
        <div className="flex gap-2.5">
          <Icon name="alert" size={22} className="text-primary-text" />
          <div className="flex flex-col gap-1">
            <strong className="font-head text-[19px] font-semibold">We couldn't use that video</strong>
            <span className="text-[15px] leading-[1.45]">{closed ? "The videos are unlocked now, so a new one can't be added." : mine.error ?? 'Something went wrong with that upload. Try again.'}</span>
          </div>
        </div>
        {playable && (
          <p className="m-0 flex items-start gap-2 rounded-[14px] bg-surface p-3 text-[14px] leading-[1.45]">
            <Icon name="check" size={18} className="mt-px text-pine" />
            <span><strong>Your earlier video is still saved.</strong> {closed ? 'That one is what everyone can watch.' : 'That one plays at the party unless a new one works.'}</span>
          </p>
        )}
        {!closed && <Button onClick={startOver}>Pick another video</Button>}
      </div>
    );
    if (playable) body = <>{body}<Player video={mine} label="Your earlier video" />{deleteButton}</>;
  } else if (mine && playable) {
    body = (
      <>
        <Player video={mine} label={`Your video for ${santeeFirst}`} />
        <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
          <PigeonFlying size={100} label="The pigeon flying off with your video" />
          <strong className="font-head text-[22px] font-semibold">{closed ? 'Your video is out!' : 'Ready for the party!'}</strong>
          <span className="text-[15px] leading-normal text-muted">
            {closed ? <>The videos are unlocked, so {santeeFirst} and everyone else can watch it. It can't be changed now.</> : <>It's saved for the party. {santeeFirst} won't see it, or know it exists, until your host plays it at the reveal. You can replace it any time before then; this one stays saved until the new one is ready.</>}
          </span>
          {!closed && <Button variant="secondary" size="sm" onClick={startOver}>Replace video</Button>}
          {deleteButton}
          <span className="text-[13px] leading-[1.45] text-muted">
            {mine.url ? KEEP_NOTE : `Keep it Unlisted on YouTube, and don't delete it there, or ${closed ? "nobody can watch it" : "it won't play at the party"}.`}
          </span>
        </div>
      </>
    );
  }
  const none = mine === null || (!!mine?.expired && mine.status === 'ready');
  const choosing = !closed && local.mode === 'idle' && mine !== undefined && (none || replacing);

  return (
    <>
      <div className="flex flex-col gap-0.5">
        <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">Video for {santeeFirst}</h1>
        <span className="font-hand text-[24px] font-bold text-primary-text">a little something for the big reveal…</span>
      </div>
      {event.videoRequired && !playable && !closed && (
        <Chip tone="gold" icon="video" className="self-start">{hostFirst ?? 'Your host'} asked everyone for one</Chip>
      )}
      {!closed && <Notice tone="plain" icon="lock" className="px-3.5 text-[14px]">
        <strong>Nobody sees it before the party, not even {santeeFirst}.</strong> Your host plays it when they reveal who had whom, so it's your big moment. Until then, keep it a secret.
      </Notice>}
      {none && mine?.expired && (
        <Notice tone="gold">Your video was deleted because it was more than {VIDEO_KEEP_DAYS} days old.{!closed && ' Record or upload it again below.'}</Notice>
      )}
      {closed && !playable && !busyOnServer && mine !== undefined && local.mode === 'idle' && (
        <Notice tone="plain" icon="lock" className="px-3.5 text-[14px]">
          <strong>Videos are closed.</strong> Your host has unlocked them for everyone, so new ones can't be added.
        </Notice>
      )}
      {problem && <Notice tone="red">{problem}</Notice>}
      {deleted && !closed && mine === null && local.mode === 'idle' && (
        <Notice tone="pine" icon="check">Your video is deleted. {santeeFirst}'s pair gets no video at the reveal, unless you make a new one before then.</Notice>
      )}
      <input ref={fileInput} type="file" accept="video/mp4,video/quicktime,video/webm,.mp4,.m4v,.mov,.webm" hidden
        onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ''; if (f) void choose(f); }} />
      {choosing ? (
        <>
          <div className="grid grid-cols-2 gap-3">
            <ChoiceButton icon="camera" tint="bg-primary-soft text-primary-text" title="Record now" sub="Use your camera"
              disabled={!canRecord()} onClick={() => { setProblem(''); setLocal({ mode: 'recording' }); }} />
            <ChoiceButton icon="upload" tint="bg-pine-soft text-pine" title="Upload" sub="Pick from your phone" onClick={pick} />
          </div>
          <p className="m-0 text-center text-[14px] leading-[1.45] text-muted">Up to 5 minutes · mp4, mov or webm · up to 1 GB</p>
          {!canRecord() && <p className="m-0 text-center text-[13px] text-muted">This browser can't record. Record with your camera app, then upload it.</p>}
          <Button variant="link" icon="link" className="self-center" onClick={() => { setProblem(''); setLocal({ mode: 'link' }); }}>
            Longer or bigger video? Use a YouTube link
          </Button>
          {mine && (playable || busyOnServer) && (
            <Button variant="link" className="self-center" onClick={() => { setReplacing(false); setProblem(''); }}>
              {busyOnServer ? 'Back' : 'Keep my current video'}
            </Button>
          )}
        </>
      ) : body}
      <Dialog open={confirmDelete} alert busy={deleting} onClose={() => setConfirmDelete(false)} title="Delete your video?"
        actions={<>
          <Button variant="secondary" size="sm" onClick={() => setConfirmDelete(false)} disabled={deleting}>Keep it</Button>
          <Button size="sm" busy={deleting} onClick={() => void remove()}>{deleting ? 'Deleting…' : 'Delete video'}</Button>
        </>}>
        <DialogList>
          <DialogItem icon={<Icon name="trash" className="mt-0.5 text-primary-text" />}>
            It's deleted for good, and nobody will ever see it.
          </DialogItem>
          <DialogItem icon={<Icon name="video" className="mt-0.5 text-pine" />}>You can record or upload a new one any time before the party.</DialogItem>
        </DialogList>
      </Dialog>
    </>
  );
}

function ChoiceButton({ icon, tint, title, sub, onClick, disabled }: {
  icon: 'camera' | 'upload';
  tint: string;
  title: string;
  sub: string;
  onClick: () => void;
  disabled?: boolean;
}) {
  return (
    <button type="button" onClick={onClick} disabled={disabled}
      className="flex min-h-[150px] flex-col items-center justify-center gap-2.5 rounded-card border-2 border-card-border bg-surface p-4 text-ink">
      <span className={cn('flex size-14 items-center justify-center rounded-full', tint)}><Icon name={icon} size={28} /></span>
      <span className="font-head text-[18px] font-semibold">{title}</span>
      <span className="text-[13px] text-muted">{sub}</span>
    </button>
  );
}

function Player({ src, video, label }: { src?: string; video?: { url?: string; youtubeId?: string }; label: string }) {
  const url = src ?? video?.url;
  return (
    <div role="group" aria-label={label}
      className="overflow-hidden rounded-[20px_8px_22px_10px/10px_22px_8px_20px] border-2 border-card-border bg-night">
      {url ? <video src={url} controls playsInline preload="metadata" className="block max-h-[70vh] w-full bg-night" />
        : video?.youtubeId && <YouTubeEmbed id={video.youtubeId} label={label} />}
    </div>
  );
}

function LinkForm({ onSave, onCancel }: { onSave: (url: string) => Promise<string>; onCancel: () => void }) {
  const [url, setUrl] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const submit = async () => {
    if (!url.trim()) { setError('Paste your YouTube link first.'); return; }
    setSaving(true);
    setError(await onSave(url.trim()));
    setSaving(false);
  };
  return (
    <form className="flex flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <h2 className="m-0 font-head text-[20px] font-semibold">Use a YouTube link</h2>
      <ol className="m-0 flex flex-col gap-1 pl-5 text-[15px] leading-normal">
        <li>Upload your video to YouTube.</li>
        <li>Set it to <strong>Unlisted</strong>, not Private, or it won't play.</li>
        <li>Tap <strong>Share</strong>, copy the link, and paste it below.</li>
      </ol>
      <TextField label="YouTube link" type="url" inputMode="url" autoComplete="off" placeholder="https://youtu.be/…" maxLength={500}
        value={url} onChange={(e) => { setUrl(e.target.value); setError(''); }} error={error || undefined} />
      <p className="m-0 text-[13px] leading-[1.45] text-muted">Anyone with an Unlisted link can watch it, so don't share the link with anyone.</p>
      <Button type="submit" busy={saving} icon="check" className="min-h-14">{saving ? 'Saving…' : 'Save it for the party'}</Button>
      <Button variant="secondary" onClick={onCancel} disabled={saving}>Back</Button>
    </form>
  );
}

function Receive({ event, hostFirst }: { event: Event; hostFirst?: string }) {
  const unlocked = !!event.videosUnlockedAt;
  const received = useAsync(
    () => (unlocked
      ? api<{ video: PairVideo }>('guest', 'GET', '/v1/me/video/received').then((r) => r.video, (e) => {
        if (e instanceof ApiError && e.code === 'NOT_FOUND') return null;
        throw e;
      })
      : Promise.resolve(null)),
    [unlocked],
  );

  let body: ReactNode;
  if (!unlocked) {
    body = (
      <div className="relative flex flex-col items-center gap-3 overflow-hidden rounded-card border-2 border-night-border bg-night px-[18px] py-[26px] text-center text-night-ink">
        <div aria-hidden="true" className="absolute top-[14%] left-[14%] size-[5px] rounded-full bg-white opacity-60" />
        <div aria-hidden="true" className="absolute top-[24%] left-[82%] size-1.5 rounded-full bg-white opacity-60" />
        <span className="flex size-16 items-center justify-center rounded-full border-2 border-[#2A1E16] bg-[#F5EADB] text-[#2A1E16]"><Icon name="lock" size={30} /></span>
        <span className="font-hand text-[26px] leading-none font-bold text-night-gold">no peeking</span>
        <strong className="font-head text-[22px] font-semibold">Videos open at the party</strong>
        <span className="text-[15px] leading-normal text-night-muted">When {hostFirst ?? 'your host'} unlocks them, everyone can watch every video here, and we'll email the whole flock.</span>
      </div>
    );
  } else if (received.data === undefined || (received.data === null && received.loading)) {
    body = received.error !== undefined
      ? <LoadFailed error={received.error} retry={() => void received.reload()} retrying={received.loading} />
      : <Loading label="Finding your video…" />;
  } else if (received.data === null) {
    body = (
      <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
        <PigeonMailbox size={140} label="The pigeon waiting by the mailbox" />
        <strong className="font-head text-[20px] font-semibold">No video for you this time</strong>
        <span className="text-[15px] leading-normal text-muted">The videos are unlocked, but your Secret Santa didn't send one. You can still watch everyone else's.</span>
        <ButtonLink to="/me/videos" variant="secondary" size="sm">Watch all videos</ButtonLink>
      </div>
    );
  } else {
    const v = received.data;
    const secs = Math.round(v.durationSec);
    body = (
      <>
        <Player video={v} label="Video from your Secret Santa" />
        <p className="m-0 text-[14px] text-muted">
          {v.youtubeId ? 'YouTube video' : secs < 60 ? `${secs} seconds` : duration(secs)}{event.videosUnlockedAt && ` · unlocked at the party, ${shortDate(event.videosUnlockedAt)}`}
        </p>
        <div className="grid grid-cols-2 gap-2.5">
          <ButtonLink to="/me/videos" variant="secondary" size="sm" className="min-h-[50px] text-[16px]">All videos</ButtonLink>
          {v.downloadUrl && (
            <a href={v.downloadUrl} download className="inline-flex min-h-[50px] items-center justify-center gap-1.5 rounded-btn2 border-2 border-ink bg-surface font-head text-[16px] font-semibold text-ink no-underline">
              <Icon name="download" size={18} />Download
            </a>
          )}
        </div>
        {v.url && <p className="m-0 text-[13px] text-muted">Kept for {VIDEO_KEEP_DAYS} days after it was uploaded. Download it to keep it.</p>}
        <ButtonLink to="/me/messages?with=santa" variant="secondary" icon="chat" className="min-h-[52px] text-[17px]">Send a thank-you message</ButtonLink>
      </>
    );
  }

  return (
    <>
      <div className="flex flex-col gap-0.5">
        <span className="font-hand text-[24px] leading-none font-bold text-primary-text">a little something from</span>
        <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">Your Secret Santa</h1>
      </div>
      <Notice tone="plain" icon="lock" className="px-3.5 text-[14px]">
        Videos stay hidden until your host unlocks them at the party. Before that, nobody can tell whether a video was made for them.
      </Notice>
      {body}
    </>
  );
}

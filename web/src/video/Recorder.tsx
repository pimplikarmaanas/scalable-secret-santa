import { useEffect, useRef, useState } from 'react';
import { Button } from '../components/Button';
import { Notice } from '../components/Feedback';
import { duration } from '../lib/format';
import { MAX_SECONDS } from './upload';

// Records from the camera with MediaRecorder. Safari records MP4, other
// browsers WebM; both are accepted. Stops by itself at 2 minutes.

function pickType(): string {
  for (const t of ['video/mp4', 'video/webm;codecs=vp9,opus', 'video/webm;codecs=vp8,opus', 'video/webm']) {
    if (typeof MediaRecorder !== 'undefined' && MediaRecorder.isTypeSupported(t)) return t;
  }
  return '';
}

export function canRecord(): boolean {
  return typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia && pickType() !== '';
}

export function Recorder({ onDone, onCancel }: { onDone: (file: File) => void; onCancel: () => void }) {
  const live = useRef<HTMLVideoElement>(null);
  const stream = useRef<MediaStream | null>(null);
  const recorder = useRef<MediaRecorder | null>(null);
  const [phase, setPhase] = useState<'asking' | 'ready' | 'recording' | 'blocked'>('asking');
  const [seconds, setSeconds] = useState(0);

  useEffect(() => {
    let cancelled = false;
    navigator.mediaDevices.getUserMedia({ video: { facingMode: 'user', width: { ideal: 1280 }, height: { ideal: 720 } }, audio: true }).then(
      (s) => {
        if (cancelled) { s.getTracks().forEach((t) => t.stop()); return; }
        stream.current = s;
        if (live.current) live.current.srcObject = s;
        setPhase('ready');
      },
      () => { if (!cancelled) setPhase('blocked'); },
    );
    return () => {
      cancelled = true;
      // Leaving mid-recording throws the clip away instead of handing it back.
      if (recorder.current?.state === 'recording') {
        recorder.current.onstop = null;
        recorder.current.stop();
      }
      stream.current?.getTracks().forEach((t) => t.stop());
    };
  }, []);

  useEffect(() => {
    if (phase !== 'recording') return;
    const started = Date.now();
    const t = window.setInterval(() => {
      const s = Math.floor((Date.now() - started) / 1000);
      setSeconds(s);
      if (s >= MAX_SECONDS) recorder.current?.stop();
    }, 250);
    return () => window.clearInterval(t);
  }, [phase]);

  const start = () => {
    if (!stream.current) return;
    const type = pickType();
    const chunks: Blob[] = [];
    const r = new MediaRecorder(stream.current, { mimeType: type });
    r.ondataavailable = (e) => { if (e.data.size) chunks.push(e.data); };
    r.onstop = () => {
      const base = type.split(';')[0];
      const blob = new Blob(chunks, { type: base });
      stream.current?.getTracks().forEach((t) => t.stop());
      onDone(new File([blob], `video-for-your-santee.${base === 'video/mp4' ? 'mp4' : 'webm'}`, { type: base }));
    };
    recorder.current = r;
    r.start(1000);
    setSeconds(0);
    setPhase('recording');
  };

  if (phase === 'blocked') {
    return (
      <div className="flex flex-col gap-3">
        <Notice tone="red">Your camera or microphone is blocked. Allow them for this site in your browser settings, or upload a video instead.</Notice>
        <Button variant="secondary" onClick={onCancel}>Back</Button>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3">
      <div className="relative overflow-hidden rounded-[20px_8px_22px_10px/10px_22px_8px_20px] border-2 border-card-border bg-night">
        {/* Mirrored like a selfie camera; the recording itself isn't. */}
        <video ref={live} autoPlay muted playsInline aria-label="Your camera" className="aspect-[3/4] w-full -scale-x-100 object-cover" />
        {phase === 'recording' && (
          <span role="timer" aria-live="off" className="absolute top-3 left-3 flex items-center gap-2 rounded-full bg-[#2A1E16]/80 px-3 py-1 text-[14px] font-extrabold text-white">
            <span aria-hidden="true" className="size-2.5 animate-shimmer rounded-full bg-[#E5484D]" />
            {duration(seconds)} / {duration(MAX_SECONDS)}
          </span>
        )}
        {phase === 'asking' && <p className="absolute inset-0 m-0 flex items-center justify-center p-6 text-center font-extrabold text-white">Allow camera and microphone to start…</p>}
      </div>
      {phase === 'recording' ? (
        <Button onClick={() => recorder.current?.stop()} className="min-h-14">Stop and preview</Button>
      ) : (
        <Button icon="video" disabled={phase !== 'ready'} onClick={start} className="min-h-14">Start recording</Button>
      )}
      <Button variant="secondary" size="sm" onClick={onCancel} disabled={phase === 'recording'}>Cancel</Button>
    </div>
  );
}

import { useState } from 'react';
import type { Pair } from '../api/types';
import { Icon } from '../components/Icon';
import { Notice } from '../components/Feedback';
import { cn } from '../lib/cn';
import { duration, VIDEO_KEEP_DAYS } from '../lib/format';
import { YouTubeEmbed } from './YouTube';

export function PairList({ pairs, layout }: { pairs: Pair[]; layout: 'phone' | 'grid' }) {
  const [playing, setPlaying] = useState<number | null>(null);
  return (
    <>
      <Notice tone="gold" icon="clock" className="text-[14px]">
        <strong>Videos are kept for {VIDEO_KEEP_DAYS} days</strong> after they were uploaded. Download the ones you want to keep.
      </Notice>
      <ol aria-label="Every pair, by Secret Santa"
        className={cn('m-0 list-none p-0', layout === 'grid' ? 'grid grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-3' : 'flex flex-col gap-2.5')}>
        {pairs.map((p, i) => {
          const santa = p.mine ? 'You' : p.santaName;
          const santee = p.forMe ? 'you' : p.santeeName;
          const tag = p.mine ? ' · made by you' : p.forMe ? ' · made for you' : '';
          const open = playing === i && p.video;
          return (
            <li key={`${p.santaName}-${i}`}
              className={cn('flex flex-col gap-3 rounded-card border-2 border-card-border p-3', p.mine || p.forMe ? 'bg-gold-soft' : 'bg-surface',
                open && layout === 'grid' && 'col-span-full')}>
              <div className="flex items-center gap-3">
                {p.video ? (
                  <button type="button" onClick={() => setPlaying(open ? null : i)} aria-expanded={!!open}
                    aria-label={`${open ? 'Close' : 'Play'} the video from ${p.santaName} to ${p.santeeName}`}
                    className="flex size-16 shrink-0 items-center justify-center rounded-[12px_4px_12px_4px] border-2 border-card-border bg-night text-white">
                    <Icon name={open ? 'x' : 'play'} size={24} strokeWidth={2.2} />
                  </button>
                ) : (
                  <span aria-hidden="true" className="flex size-16 shrink-0 items-center justify-center rounded-[12px_4px_12px_4px] border-2 border-dashed border-line text-muted">
                    <Icon name="videoOff" size={22} />
                  </span>
                )}
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="text-[15px] leading-[1.3] font-extrabold">{santa} <span className="text-muted">→</span> {santee}</span>
                  <span className="text-[13px] text-muted">{!p.video ? 'No video' : p.video.youtubeId ? 'YouTube video' : `${duration(p.video.durationSec)} video`}{tag}</span>
                </div>
                {p.video?.downloadUrl && (
                  <a href={p.video.downloadUrl} download aria-label={`Download the video from ${p.santaName} to ${p.santeeName}`}
                    className="flex size-11 shrink-0 items-center justify-center rounded-full border-2 border-card-border bg-surface text-ink">
                    <Icon name="download" size={20} />
                  </a>
                )}
              </div>
              {open && p.video?.url && (
                <video src={p.video.url} controls autoPlay playsInline aria-label={`Video from ${p.santaName} to ${p.santeeName}`}
                  className="block max-h-[70vh] w-full rounded-[14px] bg-night" />
              )}
              {open && p.video?.youtubeId && (
                <YouTubeEmbed id={p.video.youtubeId} autoPlay label={`Video from ${p.santaName} to ${p.santeeName}`} className="rounded-[14px] bg-night" />
              )}
            </li>
          );
        })}
      </ol>
    </>
  );
}

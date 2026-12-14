import { cn } from '../lib/cn';

export function YouTubeEmbed({ id, label, autoPlay, className }: { id: string; label: string; autoPlay?: boolean; className?: string }) {
  const src = `https://www.youtube-nocookie.com/embed/${encodeURIComponent(id)}?rel=0&playsinline=1${autoPlay ? '&autoplay=1' : ''}`;
  return (
    <iframe src={src} title={label} allow="autoplay; encrypted-media; fullscreen; picture-in-picture" allowFullScreen
      referrerPolicy="strict-origin-when-cross-origin" className={cn('block aspect-video w-full border-0', className)} />
  );
}

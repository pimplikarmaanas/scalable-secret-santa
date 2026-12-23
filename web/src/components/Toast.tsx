import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from 'react';
import { ApiError } from '../api/client';
import { VIDEO_KEEP_DAYS } from '../lib/format';
import { Icon } from './Icon';
import { Button } from './Button';

export function errorText(err: unknown): { title: string; detail?: string } {
  if (!(err instanceof ApiError)) return { title: "That didn't go through.", detail: 'Try again in a moment.' };
  switch (err.code) {
    case 'VALIDATION_ERROR':
      return { title: capitalize(err.message) + '.' };
    case 'DUPLICATE_EMAIL':
      return { title: 'That email is already in the flock.' };
    case 'EVENT_FULL':
      return { title: 'An event can have up to 99 people.' };
    case 'WISHLIST_FULL':
      return { title: 'Your wishlist is full.', detail: 'It can have up to 50 ideas. Delete one to add another.' };
    case 'EVENT_LOCKED':
      return { title: 'Names have already been drawn.', detail: 'Nobody can be added or removed now.' };
    case 'CONFLICT':
      return { title: 'Someone else changed this at the same moment.', detail: 'We reloaded it. Try again.' };
    case 'VIDEOS_UNLOCKED':
      return { title: 'The videos are unlocked.', detail: "Everyone can watch them now, so they can't be added or changed." };
    case 'VIDEOS_LOCKED':
      return { title: 'Unlock the videos first.', detail: 'A supercut can be saved once everyone can see the videos.' };
    case 'REVEAL_NOT_DONE':
      return { title: 'Reveal every Secret Santa first.', detail: 'Finish the party reveal, then save the supercut.' };
    case 'TOO_MANY_GUESTS':
      return { title: 'Supercuts are for events of up to 30 people.' };
    case 'NO_CLIPS':
      return { title: 'There are no videos to put in a supercut.', detail: `YouTube links and videos older than ${VIDEO_KEEP_DAYS} days can't go in.` };
    case 'VIDEOS_CONVERTING':
      return { title: 'A video is still uploading or converting.', detail: 'It would be left out, so wait a few minutes and try again.' };
    case 'SUPERCUT_BUSY':
      return { title: 'Your supercut is already being made.' };
    case 'SUPERCUT_DONE':
      return { title: 'Your supercut is already made.' };
    case 'SUPERCUT_LIMIT':
      return { title: "The supercut couldn't be made.", detail: "It failed 3 times, so it can't be tried again." };
    case 'NOT_AVAILABLE':
      return { title: "Supercuts aren't available yet.", detail: 'Try again later.' };
    case 'NETWORK':
      return { title: "That didn't go through.", detail: 'Check your connection and try again.' };
    case 'UNAUTHORIZED':
      return { title: 'Your sign-in has expired.', detail: 'Sign in again to carry on.' };
    case 'NOT_FOUND':
      return { title: "We couldn't find that.", detail: 'It may have been removed.' };
    case 'EMAILS_NOT_SENT':
      return { title: "Saved, but the emails didn't send.", detail: 'Press Save again to resend them.' };
    case 'RATE_LIMITED':
      return { title: 'Flockmas is busy right now.', detail: 'Try again in a moment.' };
    default:
      return { title: "That didn't go through.", detail: 'Something went wrong on our side. Try again.' };
  }
}

function capitalize(s: string) {
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

interface ToastItem {
  id: number;
  title: string;
  detail?: string;
  retry?: () => void;
}

interface ToastApi {
  show: (msg: { title: string; detail?: string } | unknown, retry?: () => void) => void;
}

const Ctx = createContext<ToastApi>({ show: () => {} });

export function useToast(): ToastApi {
  return useContext(Ctx);
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const next = useRef(1);

  const dismiss = useCallback((id: number) => setItems((xs) => xs.filter((x) => x.id !== id)), []);

  const show = useCallback<ToastApi['show']>((msg, retry) => {
    const text = msg && typeof msg === 'object' && 'title' in msg && !(msg instanceof Error)
      ? (msg as { title: string; detail?: string })
      : errorText(msg);
    const id = next.current++;
    setItems((xs) => [...xs.slice(-2), { id, ...text, retry }]);
    if (!retry) setTimeout(() => dismiss(id), 7000);
  }, [dismiss]);

  return (
    <Ctx.Provider value={{ show }}>
      {children}
      <div aria-live="assertive" className="pointer-events-none fixed inset-x-0 bottom-[88px] z-50 flex flex-col items-center gap-3 px-4 md:bottom-6">
        {items.map((t) => (
          <div key={t.id} role="alert"
            className="pointer-events-auto flex w-full max-w-[520px] animate-pop items-center gap-3 rounded-2xl border-2 border-ink bg-surface py-3 pr-3.5 pl-4 text-[15px] shadow-card">
            <Icon name="alert" size={20} className="text-primary-text" />
            <p className="m-0 flex-1 leading-[1.45]"><strong>{t.title}</strong>{t.detail && <> {t.detail}</>}</p>
            {t.retry ? (
              <Button variant="outline" size="xs" onClick={() => { dismiss(t.id); t.retry?.(); }}>Retry</Button>
            ) : (
              <Button variant="link" size="xs" onClick={() => dismiss(t.id)} aria-label="Dismiss">OK</Button>
            )}
          </div>
        ))}
      </div>
    </Ctx.Provider>
  );
}

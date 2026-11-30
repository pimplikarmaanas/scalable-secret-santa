import { useEffect, useRef, type ReactNode, type RefObject } from 'react';
import { Link, useLocation } from 'react-router';
import { Avatar } from '../components/Avatar';
import { Icon, type IconName } from '../components/Icon';
import { cn } from '../lib/cn';
import { Brand } from './Brand';
import { Doodle } from '../components/Icon';
import { ThemeToggle } from '../components/ThemeToggle';
import { UnreadDot } from '../components/UnreadDot';
import { useUnread } from '../lib/unread';

// The wishlist ("My list") is later work, so its tab is left out for now.
const tabs: Array<{ to: string; label: string; icon: IconName; also?: string[] }> = [
  { to: '/me', label: 'Home', icon: 'home' },
  { to: '/me/santee', label: 'Santee', icon: 'gift' },
  { to: '/me/video', label: 'Video', icon: 'video', also: ['/me/videos'] },
  { to: '/me/messages', label: 'Messages', icon: 'chat' },
];

/**
 * Guest pages (phone first): header with the guest's initials, the page, and
 * the section tabs pinned to the bottom. `tabs={false}` hides them, for
 * screens shown before the guest is in (expired link).
 */
export function GuestLayout({ name, showTabs = true, footer, footerLabel = 'Message box', className, children }: {
  /** The guest's name, for the avatar. */
  name?: string;
  showTabs?: boolean;
  /** Pinned above the tabs, like the message box on Messages. */
  footer?: ReactNode;
  /** Names the footer's region for screen readers. */
  footerLabel?: string;
  className?: string;
  children: ReactNode;
}) {
  const { pathname } = useLocation();
  const unread = useUnread(showTabs);
  const messagesUnread = unread.santa || unread.santee;
  const header = useRef<HTMLElement>(null);
  const bottom = useRef<HTMLDivElement>(null);
  useStickyScrollPadding(header, bottom, showTabs || !!footer);
  return (
    <div className="paper flex min-h-dvh flex-col">
      <header ref={header} className="sticky top-0 z-10 border-b border-line bg-surface">
        <div className="mx-auto flex h-[60px] max-w-[560px] items-center justify-between px-4">
          <Brand to={null} small />
          <div className="flex items-center gap-2">
            <ThemeToggle />
            {name && <Avatar name={name} label={`You are ${name}`} />}
          </div>
        </div>
      </header>
      <main className={cn('relative mx-auto flex w-full max-w-[560px] flex-1 flex-col gap-4 px-4 pt-5 pb-6', className)}>
        <Doodle name="snowflake" size={18} rotate={12} at={{ left: 6, bottom: 14 }} />
        <Doodle name="star" size={16} rotate={-10} at={{ right: 10, bottom: 34 }} />
        {children}
      </main>
      {(showTabs || footer) && (
        <div ref={bottom} className="sticky bottom-0 z-10">
          {footer && <section aria-label={footerLabel} className="border-t border-line bg-surface">{footer}</section>}
          {showTabs && (
        <nav aria-label="Sections" className="border-t border-line bg-surface pb-[env(safe-area-inset-bottom)]">
          <div className="mx-auto grid h-[72px] max-w-[560px]" style={{ gridTemplateColumns: `repeat(${tabs.length}, minmax(0, 1fr))` }}>
            {tabs.map((t) => {
              // Exact match, plus related pages (All videos counts as Video).
              const active = pathname === t.to || (t.also?.some((p) => pathname.startsWith(p)) ?? false);
              return (
                <Link key={t.to} to={t.to} aria-current={active ? 'page' : undefined}
                  className={cn('flex flex-col items-center justify-center gap-[3px] text-[12px] no-underline',
                    active ? 'font-extrabold text-primary-text' : 'font-bold text-muted')}>
                  <span className="relative">
                    <Icon name={t.icon} size={22} />
                    {t.to === '/me/messages' && messagesUnread && <UnreadDot className="absolute -top-0.5 -right-1" />}
                  </span>
                  {t.label}
                </Link>
              );
            })}
          </div>
        </nav>
          )}
        </div>
      )}
    </div>
  );
}

/**
 * Tells the page how much of the window the pinned header and bottom bar
 * cover, so scrolling something into view (the newest message, a field with an
 * error) stops clear of them instead of underneath.
 */
function useStickyScrollPadding(top: RefObject<HTMLElement | null>, bottom: RefObject<HTMLElement | null>, hasBottom: boolean) {
  useEffect(() => {
    const root = document.documentElement.style;
    const update = () => {
      root.scrollPaddingTop = `${top.current?.offsetHeight ?? 0}px`;
      root.scrollPaddingBottom = `${bottom.current?.offsetHeight ?? 0}px`;
    };
    update();
    const watch = new ResizeObserver(update);
    if (top.current) watch.observe(top.current);
    if (bottom.current) watch.observe(bottom.current);
    return () => {
      watch.disconnect();
      root.scrollPaddingTop = '';
      root.scrollPaddingBottom = '';
    };
  }, [top, bottom, hasBottom]);
}

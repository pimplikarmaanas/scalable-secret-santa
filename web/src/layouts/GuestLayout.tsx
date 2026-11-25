import type { ReactNode } from 'react';
import { Link, useLocation } from 'react-router';
import { Avatar } from '../components/Avatar';
import { Icon, type IconName } from '../components/Icon';
import { cn } from '../lib/cn';
import { Brand } from './Brand';
import { Doodle } from '../components/Icon';
import { ThemeToggle } from '../components/ThemeToggle';

// The wishlist ("My list") is later work, so its tab is left out for now.
const tabs: Array<{ to: string; label: string; icon: IconName; also?: string[] }> = [
  { to: '/me', label: 'Home', icon: 'home' },
  { to: '/me/santee', label: 'Santee', icon: 'gift' },
  { to: '/me/video', label: 'Video', icon: 'video', also: ['/me/videos'] },
  { to: '/me/notes', label: 'Notes', icon: 'chat' },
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
  /** Pinned above the tabs, like the message box on Notes. */
  footer?: ReactNode;
  /** Names the footer's region for screen readers. */
  footerLabel?: string;
  className?: string;
  children: ReactNode;
}) {
  const { pathname } = useLocation();
  return (
    <div className="paper flex min-h-dvh flex-col">
      <header className="sticky top-0 z-10 border-b border-line bg-surface">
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
        <div className="sticky bottom-0 z-10">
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
                  <Icon name={t.icon} size={22} />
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

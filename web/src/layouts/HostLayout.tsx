import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { Brand } from './Brand';
import { Doodle } from '../components/Icon';
import { ThemeToggle } from '../components/ThemeToggle';

/**
 * Host pages (desktop first): the header with the logo and `right` (My events,
 * avatar, sign out), then the page in a centered column.
 */
export function HostLayout({ right, width = 'wide', className, children }: {
  right?: ReactNode;
  /** wide 1120px (dashboard, events), narrow 720px (edit). */
  width?: 'wide' | 'narrow';
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className="paper flex min-h-screen flex-col">
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-[1120px] flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <Brand />
          <div className="flex items-center gap-1 sm:gap-3">
            <ThemeToggle />
            {right}
          </div>
        </div>
      </header>
      <main className={cn('relative mx-auto flex w-full flex-1 flex-col gap-6 px-6 pt-8 pb-16', width === 'wide' ? 'max-w-[1120px]' : 'max-w-[720px]', className)}>
        <Doodle name="snowflake" size={22} rotate={-8} at={{ left: -8, bottom: 70 }} />
        <Doodle name="holly" size={30} rotate={10} at={{ right: 0, bottom: 24 }} />
        <Doodle name="star" size={18} rotate={-14} at={{ left: '46%', bottom: 18 }} />
        {children}
      </main>
    </div>
  );
}

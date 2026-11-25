import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { Brand } from './Brand';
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
        {children}
      </main>
    </div>
  );
}

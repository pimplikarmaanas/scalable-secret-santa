import type { ReactNode } from 'react';
import { cn } from '../lib/cn';

/** The handwritten Caveat line above a heading: "let's gather the flock". */
export function Eyebrow({ className, children }: { className?: string; children: ReactNode }) {
  return <span className={cn('font-hand text-[28px] leading-none font-bold text-primary-text', className)}>{children}</span>;
}

/** A page title with an optional eyebrow above it. */
export function PageHeading({ eyebrow, small, className, children }: {
  eyebrow?: ReactNode;
  /** Phone screens use the smaller 30px title. */
  small?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={cn('flex flex-col gap-1', className)}>
      {eyebrow && <Eyebrow>{eyebrow}</Eyebrow>}
      <h1 className={cn('m-0 font-head font-semibold', small ? 'text-[30px] leading-[1.1]' : 'text-[clamp(32px,5vw,44px)] leading-[1.05]')}>
        {children}
      </h1>
    </div>
  );
}

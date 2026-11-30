import { useEffect, useId, useRef, type ReactNode } from 'react';
import { cn } from '../lib/cn';

export function Dialog({ open, onClose, title, art, alert, busy, children, actions, className }: {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  art?: ReactNode;
  alert?: boolean;
  busy?: boolean;
  children?: ReactNode;
  actions: ReactNode;
  className?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const bodyId = useId();

  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);

  return (
    <dialog
      ref={ref}
      role={alert ? 'alertdialog' : undefined}
      aria-labelledby={titleId}
      aria-describedby={children ? bodyId : undefined}
      onCancel={(e) => { e.preventDefault(); if (!busy) onClose(); }}
      onClick={(e) => { if (e.target === e.currentTarget && !busy) onClose(); }}
      className={cn(
        'm-auto mt-[min(120px,12vh)] w-[calc(100%-32px)] max-w-[480px] rounded-card border-2 border-ink bg-paper p-0 text-ink shadow-dialog',
        className,
      )}
    >
      {open && (
        <div className="flex flex-col gap-4 p-[26px]">
          <div className={cn('flex gap-3.5', art ? 'items-center' : '')}>
            {art}
            <h2 id={titleId} className="m-0 font-head text-[26px] leading-[1.15] font-semibold">{title}</h2>
          </div>
          {children && <div id={bodyId} className="flex flex-col gap-3 text-[15px] leading-[1.45]">{children}</div>}
          <div className="flex flex-wrap justify-end gap-2.5">{actions}</div>
        </div>
      )}
    </dialog>
  );
}

export function DialogList({ children }: { children: ReactNode }) {
  return <ul className="m-0 flex list-none flex-col gap-2.5 p-0">{children}</ul>;
}

export function DialogItem({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return <li className="flex gap-2.5">{icon}<span>{children}</span></li>;
}

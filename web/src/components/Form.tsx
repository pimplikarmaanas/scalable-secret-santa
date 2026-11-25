import { useId, type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes } from 'react';
import { cn } from '../lib/cn';

export const inputClass =
  'min-h-[50px] w-full rounded-input border-2 border-card-border bg-surface px-3.5 font-body text-[16px] font-semibold text-ink ' +
  'placeholder:font-semibold placeholder:text-muted aria-[invalid=true]:border-primary';

export function Label({ htmlFor, optional, children }: { htmlFor?: string; optional?: boolean; children: ReactNode }) {
  return (
    <label htmlFor={htmlFor} className="text-[15px] font-extrabold">
      {children}
      {optional && <span className="font-semibold text-muted"> (optional)</span>}
    </label>
  );
}

interface FieldProps {
  label: ReactNode;
  optional?: boolean;
  /** Muted line under the input. */
  help?: ReactNode;
  /** Red line under the input; also marks it invalid for screen readers. */
  error?: string;
  className?: string;
}

/** Wires a label, help and error to one input by id. */
function useFieldIds(id?: string) {
  const auto = useId();
  const inputId = id ?? auto;
  return { inputId, helpId: `${inputId}-help`, errorId: `${inputId}-error` };
}

function FieldShell({ label, optional, help, error, className, ids, children }: FieldProps & {
  ids: ReturnType<typeof useFieldIds>;
  children: ReactNode;
}) {
  return (
    <div className={cn('flex min-w-0 flex-col gap-1.5', className)}>
      <Label htmlFor={ids.inputId} optional={optional}>{label}</Label>
      {children}
      {help && <span id={ids.helpId} className="text-[13px] leading-[1.45] text-muted">{help}</span>}
      {error && <span id={ids.errorId} className="text-[14px] font-extrabold text-primary-text">{error}</span>}
    </div>
  );
}

function describedBy(ids: ReturnType<typeof useFieldIds>, help?: ReactNode, error?: string) {
  return [help && ids.helpId, error && ids.errorId].filter(Boolean).join(' ') || undefined;
}

export function TextField({ label, optional, help, error, className, id, ...input }: FieldProps & InputHTMLAttributes<HTMLInputElement>) {
  const ids = useFieldIds(id);
  return (
    <FieldShell label={label} optional={optional} help={help} error={error} className={className} ids={ids}>
      <input id={ids.inputId} aria-invalid={error ? true : undefined} aria-describedby={describedBy(ids, help, error)}
        className={inputClass} {...input} />
    </FieldShell>
  );
}

export function TextAreaField({ label, optional, help, error, className, id, rows = 3, ...input }: FieldProps & TextareaHTMLAttributes<HTMLTextAreaElement>) {
  const ids = useFieldIds(id);
  return (
    <FieldShell label={label} optional={optional} help={help} error={error} className={className} ids={ids}>
      <textarea id={ids.inputId} rows={rows} aria-invalid={error ? true : undefined} aria-describedby={describedBy(ids, help, error)}
        className={cn(inputClass, 'min-h-24 resize-y py-3')} {...input} />
    </FieldShell>
  );
}

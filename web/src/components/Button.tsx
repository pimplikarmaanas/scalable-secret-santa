import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { Link, type LinkProps } from 'react-router';
import { cn } from '../lib/cn';
import { Icon, type IconName } from './Icon';
import { Spinner } from './Feedback';

// Buttons from the designs:
// - primary:   cranberry, hand-drawn outline, ink shadow ("Draw names")
// - secondary: surface, the mirrored outline, no shadow ("Not yet", "Edit event")
// - outline:   small, card border ("Resend invite")
// - text:      red text only ("Add person")
// - link:      underlined ink text ("Use a different email")
export type Variant = 'primary' | 'secondary' | 'outline' | 'text' | 'link';
// Heights from the designs: lg 58 (draw), md 54 (most), sm 52 (dialogs), xs 44.
export type Size = 'lg' | 'md' | 'sm' | 'xs';

const base = 'inline-flex items-center justify-center gap-2 no-underline transition-transform active:translate-y-px';

const variants: Record<Variant, string> = {
  primary: 'font-head font-semibold text-white bg-primary border-2 border-ink rounded-btn shadow-btn',
  secondary: 'font-head font-semibold text-ink bg-surface border-2 border-ink rounded-btn2',
  outline: 'font-body font-extrabold text-ink bg-surface border-2 border-card-border rounded-btn2',
  text: 'font-body font-extrabold text-primary-text bg-transparent border-0 px-1',
  link: 'font-body font-extrabold text-ink bg-transparent border-0 underline px-2',
};

const sizes: Record<Variant, Record<Size, string>> = {
  primary: { lg: 'min-h-[58px] px-6 text-[20px]', md: 'min-h-[54px] px-6 text-[18px]', sm: 'min-h-[52px] px-6 text-[17px]', xs: 'min-h-11 px-4 text-[15px]' },
  secondary: { lg: 'min-h-[58px] px-6 text-[20px]', md: 'min-h-[54px] px-[22px] text-[18px]', sm: 'min-h-[52px] px-[22px] text-[17px]', xs: 'min-h-11 px-4 text-[15px]' },
  outline: { lg: 'min-h-[52px] px-5 text-[16px]', md: 'min-h-12 px-4 text-[15px]', sm: 'min-h-11 px-3.5 text-[14px]', xs: 'min-h-11 px-3.5 text-[14px]' },
  text: { lg: 'min-h-11 text-[17px]', md: 'min-h-11 text-[16px]', sm: 'min-h-11 text-[15px]', xs: 'min-h-11 text-[14px]' },
  link: { lg: 'min-h-11 text-[16px]', md: 'min-h-11 text-[15px]', sm: 'min-h-11 text-[14px]', xs: 'min-h-11 text-[14px]' },
};

export function buttonClass(variant: Variant = 'primary', size: Size = 'md', className?: string): string {
  return cn(base, variants[variant], sizes[variant][size], className);
}

interface Common {
  variant?: Variant;
  size?: Size;
  icon?: IconName;
  /** Icon after the label, like the arrow on "Next pair". */
  iconAfter?: IconName;
  children?: ReactNode;
}

type ButtonProps = Common & ButtonHTMLAttributes<HTMLButtonElement> & {
  /** Shows a spinner and blocks clicks while an action runs. */
  busy?: boolean;
};

export function Button({ variant, size, icon, iconAfter, busy, disabled, className, children, type = 'button', ...rest }: ButtonProps) {
  return (
    <button type={type} disabled={disabled || busy} aria-busy={busy || undefined} className={buttonClass(variant, size, className)} {...rest}>
      {busy ? <Spinner size={18} /> : icon && <Icon name={icon} size={18} />}
      {children}
      {iconAfter && <Icon name={iconAfter} size={18} />}
    </button>
  );
}

/** A link that looks like a button (navigation, not an action). */
export function ButtonLink({ variant, size, icon, iconAfter, className, children, ...rest }: Common & LinkProps) {
  return (
    <Link className={buttonClass(variant, size, className)} {...rest}>
      {icon && <Icon name={icon} size={18} />}
      {children}
      {iconAfter && <Icon name={iconAfter} size={18} />}
    </Link>
  );
}

/** A 44×44 icon-only button, like "Remove Dana". `label` is required: it's the only text. */
export function IconButton({ icon, label, className, size = 20, ...rest }: Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children'> & {
  icon: IconName;
  label: string;
  size?: number;
}) {
  return (
    <button type="button" aria-label={label} className={cn('inline-flex size-11 shrink-0 items-center justify-center rounded-full text-muted', className)} {...rest}>
      <Icon name={icon} size={size} />
    </button>
  );
}

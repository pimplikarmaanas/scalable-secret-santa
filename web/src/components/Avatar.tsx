import { cn } from '../lib/cn';
import { initials } from '../lib/format';

// The three avatar tints, cycled down a list (Dashboard).
const tints = ['bg-gold-soft text-gold-text', 'bg-pine-soft text-pine', 'bg-primary-soft text-primary-text'];

/** Initials in a circle. `label` is read out ("Signed in as Priya Shah"); without it the avatar is decorative. */
export function Avatar({ name, index = 0, size = 40, label, className }: {
  name: string;
  /** Position in a list, to pick the tint. */
  index?: number;
  size?: number;
  label?: string;
  className?: string;
}) {
  return (
    <span
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn('flex shrink-0 items-center justify-center rounded-full font-head font-semibold', tints[index % tints.length], className)}
      style={{ width: size, height: size, fontSize: size * 0.38 }}
    >
      {initials(name)}
    </span>
  );
}

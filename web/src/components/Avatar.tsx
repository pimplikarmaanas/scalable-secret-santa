import { cn } from '../lib/cn';
import { initials } from '../lib/format';

const tints = ['bg-gold-soft text-gold-text', 'bg-pine-soft text-pine', 'bg-primary-soft text-primary-text'];

export function Avatar({ name, index = 0, size = 40, label, className }: {
  name: string;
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

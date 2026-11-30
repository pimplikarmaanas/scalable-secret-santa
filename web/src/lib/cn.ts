import { extendTailwindMerge } from 'tailwind-merge';

// tailwind-merge lets a class passed in later win over a component's own
// (cn(base, 'bg-gold-soft') really ends up gold). It's told about the
// Flockmas theme names in app.css so it groups them correctly.
const merge = extendTailwindMerge({
  extend: {
    theme: {
      color: [
        'white', 'paper', 'surface', 'surface2', 'ink', 'muted', 'line', 'card-border', 'primary', 'primary-soft', 'primary-text',
        'gold', 'gold-soft', 'gold-text', 'gold-ink', 'pine', 'pine-soft', 'skeleton', 'night', 'night-border', 'night-ink',
        'night-muted', 'night-gold',
      ],
      font: ['head', 'body', 'hand'],
      radius: ['btn', 'btn2', 'card', 'input'],
      shadow: ['btn', 'card', 'dialog'],
    },
  },
});

/** Joins class names, skipping empty ones; later classes win conflicts: cn('a', busy && 'b'). */
export function cn(...parts: Array<string | false | null | undefined>): string {
  return merge(parts.filter(Boolean).join(' '));
}

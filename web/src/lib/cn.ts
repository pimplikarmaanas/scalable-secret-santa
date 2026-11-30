import { extendTailwindMerge } from 'tailwind-merge';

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

export function cn(...parts: Array<string | false | null | undefined>): string {
  return merge(parts.filter(Boolean).join(' '));
}

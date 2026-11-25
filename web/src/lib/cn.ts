/** Joins class names, skipping empty ones: cn('a', busy && 'b'). */
export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

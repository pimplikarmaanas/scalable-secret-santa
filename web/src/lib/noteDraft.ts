// Unsent notes, kept for this tab only, so a refresh or a switch between threads doesn't lose what was typed.
const key = (eventId: string, participantId: string, to: string) => `flockmas.noteDraft.${eventId}.${participantId}.${to}`;

export function readNoteDraft(eventId: string, participantId: string, to: string): string {
  return sessionStorage.getItem(key(eventId, participantId, to)) ?? '';
}

export function saveNoteDraft(eventId: string, participantId: string, to: string, text: string) {
  try {
    if (text) sessionStorage.setItem(key(eventId, participantId, to), text);
    else sessionStorage.removeItem(key(eventId, participantId, to));
  } catch {
    // Storage is full or blocked: the note is still in the box, just not kept over a refresh.
  }
}

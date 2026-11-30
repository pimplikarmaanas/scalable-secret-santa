const key = (eventId: string, participantId: string) => `flockmas.unwrapped.${eventId}.${participantId}`;

export function isUnwrapped(eventId: string, participantId: string, santeeName: string): boolean {
  return localStorage.getItem(key(eventId, participantId)) === santeeName;
}

export function markUnwrapped(eventId: string, participantId: string, santeeName: string) {
  localStorage.setItem(key(eventId, participantId), santeeName);
}

export function markWrapped(eventId: string, participantId: string) {
  localStorage.removeItem(key(eventId, participantId));
}

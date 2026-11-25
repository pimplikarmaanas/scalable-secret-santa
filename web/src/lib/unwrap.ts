// Whether the guest has unwrapped this santee on this device. Keyed to the
// santee's name, so a different santee (say, a new event) is wrapped again.
// Pages that show the santee's name check this first, so the name is never
// seen before the unwrap on the home page.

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

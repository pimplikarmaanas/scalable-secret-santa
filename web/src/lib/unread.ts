import { useEffect, useSyncExternalStore } from 'react';
import { api, GUEST_SIGNED_OUT, tokens } from '../api/client';

/**
 * Which of the guest's two message threads have messages they haven't opened, keyed
 * like the API's "with": `santa` is messages from their Secret Santa, `santee`
 * replies from their santee. Shown as dots on the Messages tab and inside Messages.
 *
 * One copy for every page: the guest layout polls `GET /v1/me/unread`, and the
 * Messages page updates it from each thread it loads (opening a thread clears its
 * dot on the server).
 */
export interface Unread {
  santa: boolean;
  santee: boolean;
}

const none: Unread = { santa: false, santee: false };
const POLL_MS = 30_000;

let state = none;
const listeners = new Set<() => void>();

export function setUnread(next: Unread) {
  if (next.santa === state.santa && next.santee === state.santee) return;
  state = { santa: next.santa, santee: next.santee };
  listeners.forEach((l) => l());
}

window.addEventListener(GUEST_SIGNED_OUT, () => setUnread(none));

async function refresh() {
  if (!tokens.guest() || document.visibilityState !== 'visible') return;
  try {
    const r = await api<{ unread: Unread }>('guest', 'GET', '/v1/me/unread');
    setUnread(r.unread);
  } catch {
    // Offline or signed out: keep what we had; the page shows its own errors.
  }
}

// However many components poll, only one timer runs.
let pollers = 0;
let timer: number | undefined;

function startPolling() {
  if (pollers++ > 0) return;
  void refresh();
  timer = window.setInterval(() => void refresh(), POLL_MS);
  document.addEventListener('visibilitychange', refresh);
}

function stopPolling() {
  if (--pollers > 0) return;
  window.clearInterval(timer);
  document.removeEventListener('visibilitychange', refresh);
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => { listeners.delete(l); };
};

/** The unread dots. With `poll`, also keeps them fresh while the page is open. */
export function useUnread(poll = false): Unread {
  useEffect(() => {
    if (!poll) return;
    startPolling();
    return stopPolling;
  }, [poll]);
  return useSyncExternalStore(subscribe, () => state);
}

// Google Identity Services: Google's own "Continue with Google" button. It
// hands back an ID token, which POST /v1/auth/google trades for a session.
// The button has to be Google's (that's the only way to get an ID token), so
// it is styled with Google's options to sit well in the Flockmas card.

interface CredentialResponse { credential: string }
interface GoogleId {
  initialize(o: { client_id: string; callback: (r: CredentialResponse) => void; ux_mode?: 'popup'; itp_support?: boolean }): void;
  renderButton(el: HTMLElement, o: Record<string, unknown>): void;
}
declare global {
  interface Window { google?: { accounts: { id: GoogleId } } }
}

export const googleClientId = window.FLOCKMAS?.googleClientId ?? '';

let script: Promise<GoogleId> | undefined;
let onCredential: ((idToken: string) => void) | undefined;

function load(): Promise<GoogleId> {
  script ??= new Promise((resolve, reject) => {
    const s = document.createElement('script');
    s.src = 'https://accounts.google.com/gsi/client';
    s.async = true;
    s.onload = () => {
      const id = window.google?.accounts.id;
      if (!id) { reject(new Error('Google sign-in did not load')); return; }
      // Initialize once; each button just swaps in its own callback.
      id.initialize({ client_id: googleClientId, ux_mode: 'popup', itp_support: true, callback: (r) => onCredential?.(r.credential) });
      resolve(id);
    };
    s.onerror = () => { script = undefined; reject(new Error('Google sign-in did not load')); };
    document.head.appendChild(s);
  });
  return script;
}

/**
 * Draws Google's button into `el`. Resolves false if Google can't be used
 * here: no client ID, the script was blocked, or this site isn't one of the
 * client's authorized origins (Google then draws nothing).
 */
export async function renderGoogleButton(el: HTMLElement, opts: { width: number; dark: boolean; onCredential: (idToken: string) => void }): Promise<boolean> {
  if (!googleClientId) return false;
  try {
    const id = await load();
    onCredential = opts.onCredential;
    el.replaceChildren();
    id.renderButton(el, {
      type: 'standard',
      theme: opts.dark ? 'filled_black' : 'outline',
      size: 'large',
      shape: 'pill',
      text: 'continue_with',
      logo_alignment: 'center',
      width: Math.min(400, Math.round(opts.width)), // Google's maximum
    });
  } catch {
    return false;
  }
  // An unauthorized origin leaves the button empty; give it a moment to appear.
  for (let i = 0; i < 20; i++) {
    if (el.querySelector('iframe')) return true;
    await new Promise((r) => setTimeout(r, 150));
  }
  return false;
}

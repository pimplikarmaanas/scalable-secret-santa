/// <reference types="vite/client" />

interface Window {
  /** Set by public/config.js. */
  FLOCKMAS?: { apiUrl: string; googleClientId?: string };
}

interface ImportMetaEnv {
  /** Overrides the API address, for example to point `npm run dev` at the deployed API. */
  readonly VITE_API_URL?: string;
}

/// <reference types="vite/client" />

interface Window {
  FLOCKMAS?: { apiUrl: string; googleClientId?: string };
}

interface ImportMetaEnv {
  readonly VITE_API_URL?: string;
}

import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// The local API has no CORS, so Vite proxies /v1 to it.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: { '/v1': process.env.FLOCKMAS_API ?? 'http://127.0.0.1:8080' },
  },
});

import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// In development the page calls /v1 on its own origin, and Vite forwards it to
// the local API (backend/scripts/dev.sh), which has no CORS of its own.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: { '/v1': 'http://127.0.0.1:8080' },
  },
});

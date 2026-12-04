import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';

// The build goes straight into internal/web/dist, which the Go binary embeds.
// `npm run dev` proxies /api to a `civic serve` running on 127.0.0.1:8080.
export default defineConfig({
  plugins: [svelte(), tailwindcss()],
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: false,
  },
  server: {
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
});

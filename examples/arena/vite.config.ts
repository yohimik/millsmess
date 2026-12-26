import { resolve } from 'node:path';
import { defineConfig } from 'vite';

const target = process.env.MME_SOCKET_URL || 'http://127.0.0.1:' + (process.env.MME_US_PORT || 8080);

export default defineConfig({
  appType: 'mpa',
  server: {
    host: '127.0.0.1',
    strictPort: true,
    proxy: {
      '/graphql': { target },
      '/region': { target },
      '/ws': { target, ws: true },
    },
  },
  build: {
    rolldownOptions: {
      input: {
        game: resolve(import.meta.dirname, 'index.html'),
        demo: resolve(import.meta.dirname, 'demo.html'),
      },
    },
  },
});

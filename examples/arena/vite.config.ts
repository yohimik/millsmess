import { resolve } from 'node:path';
import { defineConfig } from 'vite';

function shard(port: string) {
  return { target: 'http://127.0.0.1:' + port, ws: true, rewrite: (path: string) => path.slice(3) };
}
const inspector = 'http://127.0.0.1:' + (process.env.MME_INSPECTOR_PORT || '8082');

export default defineConfig({
  appType: 'mpa',
  server: {
    host: '127.0.0.1',
    strictPort: true,
    proxy: {
      '/graphql': inspector,
      '/regions': inspector,
      '/us/': shard(process.env.MME_US_PORT || '8080'),
      '/eu/': shard(process.env.MME_EU_PORT || '8081'),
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

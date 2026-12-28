import { defineConfig } from 'vite';
function shard(port: string) {
  return { target: 'http://127.0.0.1:' + port, ws: true, rewrite: (path: string) => path.slice(3) };
}
const inspector = 'http://127.0.0.1:' + (process.env.STARE_INSPECTOR_PORT || '8182');
export default defineConfig({
  server: {
    host: '127.0.0.1',
    port: 5174,
    strictPort: true,
    proxy: {
      '/graphql': inspector,
      '/regions': inspector,
      '/us/': shard(process.env.STARE_US_PORT || '8180'),
      '/eu/': shard(process.env.STARE_EU_PORT || '8181'),
    },
  },
});

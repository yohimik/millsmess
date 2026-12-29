import { defineConfig } from 'vite';

function shard(port: string) {
  return { target: 'http://127.0.0.1:' + port, ws: true, rewrite: (path: string) => path.slice(3) };
}
const notary = 'http://127.0.0.1:' + (process.env.MME_NOTARY_PORT || '8282');

export default defineConfig({
  server: {
    host: '127.0.0.1', port: 5175,
    strictPort: true,
    proxy: {
      '/ping': notary,
      '/graphql': notary,
      '/regions': notary,
      '/us/': shard(process.env.MME_US_PORT || '8280'),
      '/eu/': shard(process.env.MME_EU_PORT || '8281'),
    },
  },
});

import { execFileSync } from 'node:child_process';
import { readdirSync } from 'node:fs';
if (process.env.MILLSMESS_DEPLOY !== 'millsmess') throw Error('Set MILLSMESS_DEPLOY=millsmess to publish');
const site = '../examples/staring-contest/dist';
const publish = (...names: string[]) =>
  execFileSync(
    'gcloud',
    [
      'storage',
      'cp',
      '--project=millsmess',
      '--recursive',
      '--cache-control=no-cache',
      ...names.map((n) => site + '/' + n),
      'gs://millsmess-stare-client/',
    ],
    { stdio: 'inherit' },
  );
// Publish the HTML last so its newly hashed assets are already available.
publish(...readdirSync(site).filter((name) => name !== 'index.html'));
publish('index.html');

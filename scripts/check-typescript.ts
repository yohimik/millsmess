import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const web = process.argv.includes('--web');
const project = web ? 'examples/arena/browser' : '.';
const output = web ? 'examples/arena/web' : 'dist';
const files = web ? ['game.js', 'demo.js'] : ['index.js', 'index.d.ts'];
if (process.argv.includes('--client')) files.push('node.js', 'node.d.ts');
const dir = await mkdtemp(join(tmpdir(), 'mme-typescript-'));
try {
  execFileSync('tsc', ['-p', project, '--outDir', dir], { stdio: 'inherit' });
  for (const file of files) {
    const expected = await readFile(join(dir, file));
    if (!expected.equals(await readFile(join(output, file)))) {
      throw Error('Stale ' + file + '. Run dispat run generate --since all');
    }
  }
} finally {
  await rm(dir, { recursive: true, force: true });
}

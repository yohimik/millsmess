import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const files = ['index.js', 'index.d.ts'];
if (process.argv.includes('--client')) files.push('node.js', 'node.d.ts');
const dir = await mkdtemp(join(tmpdir(), 'mme-typescript-'));
try {
  execFileSync('tsc', ['-p', '.', '--outDir', dir], { stdio: 'inherit' });
  for (const file of files) {
    const expected = await readFile(join(dir, file));
    if (!expected.equals(await readFile(join('dist', file)))) {
      throw Error('Stale ' + file + '. Run dispat run generate --since all');
    }
  }
} finally {
  await rm(dir, { recursive: true, force: true });
}

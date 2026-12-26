import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { dirname, resolve } from 'node:path';
import { root } from '../scripts/model.ts';

// Each generator owns a disjoint set of files and can run independently.
export async function output(path: string, content: string, base = resolve(root, '..'), check = process.argv.includes('--check')) {
  const file = resolve(base, path);
  const old = await readFile(file, 'utf8').catch(error => {
    if (error.code !== 'ENOENT') throw error;
  });
  if (old === content) return;
  if (check) throw Error('Generated artifact differs: ' + path + '. Run dispat run generate --since all.');
  await mkdir(dirname(file), { recursive: true });
  await writeFile(file, content);
}

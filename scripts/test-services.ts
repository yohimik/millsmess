import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, readdir, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
// Local directory wildcards stop at nested go.mod files. Import patterns
// include the shared package and each adapter in the module graph.
const library = 'github.com/staringfun/millsmess/pkg';
const packages = [library + '/...', './services/...', './examples/...'];
const dir = await mkdtemp(join(tmpdir(), 'mme-coverage-'));
const profile = join(dir, 'coverage.out');
try {
  execFileSync('go', ['test', '-race', '-count=1', '-covermode=atomic',
    '-coverpkg=' + packages.join(','), '-coverprofile=' + profile, ...packages],
    { cwd: root, stdio: 'inherit' });

  // Imported packages are instrumented in multiple binaries. Count each block
  // once and credit a hit in any binary, including the integration tests.
  const blocks = new Map<string, { count: number; hit: boolean }>();
  const [mode, ...lines] = (await readFile(profile, 'utf8')).trim().split(/\r?\n/);
  if (mode !== 'mode: atomic' || !lines.length) throw Error('Missing Go coverage data');
  for (const line of lines) {
    const match = /^(.+:\d+\.\d+,\d+\.\d+) (\d+) (\d+)$/.exec(line);
    if (!match) throw Error('Invalid Go coverage line ' + line);
    const [, block, count, hits] = match;
    blocks.set(block, { count: Number(count), hit: Number(hits) > 0 || !!blocks.get(block)?.hit });
  }

  const totals = new Map<string, { hits: number; total: number }>();
  const merged = { hits: 0, total: 0 };
  for (const [block, { count, hit }] of blocks) {
    const pkg = dirname(block);
    const score = totals.get(pkg) ?? { hits: 0, total: 0 };
    for (const item of [score, merged]) {
      item.total += count;
      if (hit) item.hits += count;
    }
    totals.set(pkg, score);
  }
  if (!merged.total) throw Error('No statements measured');
  for (const dir of await readdir(join(root, 'pkg/adapters'), { withFileTypes: true })) {
    if (!dir.isDirectory()) continue;
    const name = library + '/adapters/' + dir.name;
    if (!totals.get(name)?.total) throw Error('Missing adapter coverage for ' + name);
  }
  totals.set('Merged statement coverage', merged);
  for (const [pkg, { hits, total }] of totals) {
    if (!total) continue;
    console.log(pkg + '  ' + (100 * hits / total).toFixed(2) + '% (' + hits + '/' + total + ')');
    if (100 * hits < 95 * total) process.exitCode = 1;
  }
  if (process.exitCode) console.error('At least 95% coverage required in each Go package');
} finally {
  await rm(dir, { recursive: true, force: true });
}

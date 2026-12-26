import { execFileSync } from 'node:child_process';
import { glob, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
// A local ./pkg/... wildcard stops at module boundaries. Discover source
// directories first so a package missing from go.work cannot silently vanish.
const modules = new Set(execFileSync('go', ['list', '-m', '-f', '{{.Dir}}'],
  { cwd: root, encoding: 'utf8' }).trim().split(/\r?\n/));
const libraries = new Set<string>();
for await (const file of glob('pkg/**/*.go', { cwd: root })) {
  const dir = dirname(file);
  if (!modules.has(join(root, dir))) throw Error(dir + ' needs its own go.mod and go.work entry');
  libraries.add('./' + dir);
}
const packages = [...libraries, './services/...', './internal/...', './examples/...'];
const dir = await mkdtemp(join(tmpdir(), 'mme-coverage-'));
const profile = join(dir, 'coverage.out');
try {
  execFileSync('go', ['test', '-tags', 'mme_dev', '-race', '-count=1', '-covermode=atomic',
    '-coverpkg=' + packages.join(','), '-coverprofile=' + profile, ...packages, './tests/integration/...'],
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
  for (const dir of libraries) {
    // Wire declarations and port interfaces have no executable statements.
    if (dir === './pkg/contracts' || dir === './pkg/ports') continue;
    const name = 'github.com/staringfun/millsmess/' + dir.slice(2);
    if (!totals.get(name)?.total) throw Error('Missing Go coverage for ' + name);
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

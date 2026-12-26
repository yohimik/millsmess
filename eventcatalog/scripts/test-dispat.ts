import { cp, mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { execFileSync } from 'node:child_process';
import { root } from './model.ts';

const workspace = resolve(root, '..');
const fixture = await mkdtemp(join(tmpdir(), 'millsmess-dispat-'));
const run = (bin: string, ...args: string[]) => execFileSync(bin, args, { cwd: fixture, stdio: 'inherit' });
const dispat = (...args: string[]) =>
  run('dispat', ...args, ...(process.env.CI ? ['--log-format', 'json'] : []));

try {
  const skip = new Set([
    'node_modules',
    '.eventcatalog-core',
    '.eventcatalog',
    '.astro',
    '.cache',
    'license.jwt',
    '.terraform',
    'tfplan',
  ]);
  for (const name of [
    '.gitignore',
    'dispat.yaml',
    'package.json',
    'pnpm-workspace.yaml',
    'pnpm-lock.yaml',
    'tsconfig.json',
    'specs',
    'go.mod',
    'go.sum',
    'go.work',
    'go.work.sum',
    'clients',
    'engine',
    'eventcatalog',
    'examples',
    'infra',
    'pkg',
    'scripts',
    'services',
    'tests',
    'internal',
  ]) {
    await cp(join(workspace, name), join(fixture, name), {
      recursive: true,
      filter: (path) =>
        !skip.has(basename(path)) &&
        path !== join(workspace, 'examples', 'staring-contest', 'public', 'vision') &&
        !/\.tf(vars|state)/.test(path) &&
        path !== join(workspace, 'examples', 'staring-contest', 'dist') &&
        path !== join(root, 'dist') &&
        path !== join(workspace, 'examples', 'arena', 'dist'),
    });
  }
  run('git', 'init', '-q');
  run('git', 'add', '.');
  run(
    'git',
    '-c',
    'user.name=Dispat Test',
    '-c',
    'user.email=test@example.invalid',
    'commit',
    '-qm',
    'feat%rc!: exercise the initial candidate train',
  );
  // The disposable checkout owns its dependencies. Sharing node_modules via
  // symlinks lets pnpm's install checks reach the developer's workspace.
  dispat('run', 'deps', '--since', 'all');
  process.env.GOFLAGS = '-overlay=' + join(fixture, '.dispat/workspace/overlay.json');
  dispat('compute', '--check');
  dispat('status', '--strict', '--require-release');
  dispat('run', 'generate', '--since', 'all');
  dispat('run', 'check', '--since', 'all');
  run('git', 'diff', '--exit-code');
  dispat('run', 'tests', '--since', 'all');
} finally {
  await rm(fixture, { recursive: true, force: true });
}

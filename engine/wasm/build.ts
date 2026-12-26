import { execFileSync } from 'node:child_process';
import { chmod, copyFile, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '../..');
const stare = process.argv.includes('--stare');
const output = join(
  root,
  stare ? 'examples/staring-contest/public/blink.wasm' : 'examples/arena/public/skiff.wasm',
);
const image =
  process.env.TINYGO_IMAGE ||
  'tinygo/tinygo-dev@sha256:77121bc3ef664382a73257a6456432255a8c7797d56ddc5b935428eab722117d';
const dir = await mkdtemp(join(tmpdir(), 'mme-wasm-'));
try {
  execFileSync(
    'docker',
    [
      'run',
      '--rm',
      '--network',
      'none',
      '--platform',
      'linux/amd64',
      '-v',
      root + ':/src:ro',
      '-v',
      dir + ':/out',
      '-w',
      '/src',
      image,
      'tinygo',
      'build',
      '-target=wasm-unknown',
      '-no-debug',
      '-scheduler=none',
      '-o',
      '/out/game.wasm',
      stare ? './examples/staring-contest' : './examples/arena/game/wasm',
    ],
    { stdio: 'inherit' },
  );
  const file = join(dir, 'game.wasm');
  const module = new WebAssembly.Module(await readFile(file));
  if (WebAssembly.Module.imports(module).length) throw Error('Expected a standalone game module');
  const { _initialize, step, classify, predict } = new WebAssembly.Instance(module).exports;
  if (typeof _initialize !== 'function') throw Error('Missing game exports');
  _initialize();
  if (stare) {
    if (
      typeof classify !== 'function' ||
      typeof predict !== 'function' ||
      classify(0x50035003) !== 1 ||
      predict(0, 1, 0) !== 16
    )
      throw Error('Invalid blink prediction');
  } else if (typeof step !== 'function' || step(20, 20, 90, 20) !== ((28 << 16) | 20))
    throw Error('Invalid game movement');
  await copyFile(file, output);
  await chmod(output, 0o644);
} finally {
  await rm(dir, { recursive: true, force: true });
}

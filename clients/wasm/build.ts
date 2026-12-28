import { execFileSync } from 'node:child_process';
import { chmod, copyFile, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, relative, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '../..');
const [source, output, ...required] = process.argv.slice(2);
if (!source || !output || !required.length) throw Error('Expected Go package, output.wasm and required export names');
const game = relative(root, resolve(source));
if (!game || game.startsWith('..')) throw Error('Game must be inside the workspace');

const image = process.env.TINYGO_IMAGE ||
  'tinygo/tinygo-dev@sha256:77121bc3ef664382a73257a6456432255a8c7797d56ddc5b935428eab722117d';
const dir = await mkdtemp(join(tmpdir(), 'mme-wasm-'));
function run(...args: string[]) {
  execFileSync('docker', [
    'run', '--rm', '--network', 'none', '--platform', 'linux/amd64',
    '-v', root + ':/src:ro', '-v', dir + ':/out', '-w', '/src', image, ...args,
  ], { stdio: 'inherit' });
}

try {
  run('tinygo', 'build', '-target=wasm-unknown', '-opt=z', '-panic=trap',
    '-no-debug', '-scheduler=none', '-o', '/out/game.wasm', './' + game);
  run('/tinygo/bin/wasm-opt', '-Oz', '--converge', '--strip-debug',
    '--strip-producers', '--strip-target-features', '/out/game.wasm', '-o', '/out/packed.wasm');
  const file = join(dir, 'packed.wasm');
  const bytes = await readFile(file);
  const module = new WebAssembly.Module(bytes);
  if (WebAssembly.Module.imports(module).length) throw Error('Expected a standalone game module');
  const rules = new WebAssembly.Instance(module).exports;
  for (const name of required) {
    if (typeof rules[name] !== 'function') throw Error('Missing game export ' + name);
  }
  if (typeof rules._initialize !== 'function') throw Error('Missing TinyGo initializer');
  rules._initialize();
  await copyFile(file, output);
  await chmod(output, 0o644);
  console.log(output, bytes.length, 'bytes');
} finally {
  await rm(dir, { recursive: true, force: true });
}

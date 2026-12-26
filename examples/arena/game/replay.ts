// Feed the same 600 ticks to the compiled module as the native Go replay test.
import { readFile } from 'node:fs/promises';
const bytes = await readFile(new URL('../public/skiff.wasm', import.meta.url));
const { _initialize, step, star, hit } = new WebAssembly.Instance(new WebAssembly.Module(bytes)).exports;
if (typeof _initialize !== 'function' || typeof step !== 'function' ||
    typeof star !== 'function' || typeof hit !== 'function') throw Error('Missing game exports');
_initialize();
let x = 360, y = 200;
const frames: number[][] = [];
for (let i = 0; i < 600; i++) {
  const pos = step(x, y, i * 47 % 1200 - 100, i * 79 % 680 - 50);
  x = pos >>> 16;
  y = pos & 65535;
  const s = star(i);
  frames.push([x, y, s >>> 16, s & 65535, hit(x, y, s >>> 16, s & 65535)]);
}
console.log(JSON.stringify(frames));

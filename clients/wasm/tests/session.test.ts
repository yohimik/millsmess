import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { loadGameWasm, WasmSessionRunner } from '../dist/index.js';

test('Wasm runner replays pending movement and snaps to confirmed state', async (t) => {
  const bytes = await readFile(new URL('../../../examples/arena/public/skiff.wasm', import.meta.url));
  const fetch = t.mock.method(globalThis, 'fetch', async () => new Response(bytes));
  const runner = await WasmSessionRunner.load('/skiff.wasm');
  runner.predict(0);
  runner.reconcile(40, 0, [100, 100]);
  runner.predict(1, [200, 100]);
  runner.predict(2, [108, 200]);
  assert.deepEqual(runner.position, [108, 108]);
  runner.reconcile(41, 1, [108, 102]);
  assert.deepEqual(runner.position, [108, 110]);
  runner.reconcile(40, 0, [400, 200]);
  assert.deepEqual(runner.position, [108, 110]);
  runner.reconcile(42, 2, [109, 110]);
  assert.deepEqual(runner.position, [109, 110]);
  for (let i = 3; i < 105; i++) runner.predict(i, [9999, 110]);
  runner.reconcile(43, 2, [100, 110]);
  assert.deepEqual(runner.position, [868, 110]);
  fetch.mock.mockImplementation(async () => new Response(null, { status: 404 }));
  await assert.rejects(WasmSessionRunner.load('/missing'), /unavailable/);
  fetch.mock.mockImplementation(async () => new Response(new Uint8Array([0, 97, 115, 109, 1, 0, 0, 0])));
  await assert.rejects(WasmSessionRunner.load('/empty'), /Invalid game/);
});

test('prediction waits for local input', () => {
  const runner = new WasmSessionRunner(() => 0);
  runner.reconcile(0, 0, [100, 100]);
  runner.predict(0);
  assert.deepEqual(runner.position, [100, 100]);
});

test('bind only the game functions requested by a client and check arity', async () => {
  const bytes = await readFile(new URL('../../../examples/staring-contest/public/blink.wasm', import.meta.url));
  const source = Uint8Array.from(bytes).buffer;
  type Blink = { classify(eyes: number): number };
  const rules = await loadGameWasm<Blink>(source, { classify: 1 });
  assert.deepEqual(Object.keys(rules), ['classify']);
  assert.equal(rules.classify(0x50035003), 1);
  await assert.rejects(loadGameWasm<{ classify(): number }>(source, { classify: 0 }), /Invalid game export/);
  await assert.rejects(loadGameWasm<{ _initialize(): number }>(source, { _initialize: 0 }), /Invalid game export/);
});

test('reject a module requiring a host import before instantiation', async () => {
  // A minimal module importing a single function named host.f.
  const source = new Uint8Array([
    0,97,115,109,1,0,0,0, 1,4,1,96,0,0, 2,10,1,4,104,111,115,116,1,102,0,0,
  ]).buffer;
  await assert.rejects(loadGameWasm(source, {}), /standalone/);
});

test('a late ack for a long click preserves progress through turns and idle ticks', async () => {
  const bytes = await readFile(new URL('../../../examples/arena/public/skiff.wasm', import.meta.url));
  const {step} = await loadGameWasm<{step(x:number,y:number,tx:number,ty:number):number}>(Uint8Array.from(bytes).buffer,{step:4});
  const runner = new WasmSessionRunner(step);
  runner.reconcile(1,0,[100,100]);
  runner.predict(1,[900,100]);
  for(let i=1;i<65;i++)runner.predict(1);
  runner.predict(2,[620,108]);
  runner.reconcile(2,1,[108,100]);
  runner.reconcile(3,0,[100,100]);
  assert.deepEqual(runner.position,[620,108]);
  for(let i=0;i<150;i++)runner.predict(2);
  runner.reconcile(12,1,[188,100]);
  assert.deepEqual(runner.position,[620,108]);
});

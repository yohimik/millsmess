import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { WasmSessionRunner } from '../dist/index.js';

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
  for (let i = 3; i < 40; i++) runner.predict(i, [9999, 110]);
  runner.reconcile(43, 2, [100, 110]);
  assert.deepEqual(runner.position, [356, 110]);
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

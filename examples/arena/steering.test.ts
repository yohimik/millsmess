import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { loadGameWasm, WasmSessionRunner } from '@millsmess/client/browser';
import { LocalShip, Steering, Pickups } from './steering.ts';

test('the most recent direction wins even when the previous key repeats', () => {
  const keys = new Steering();
  assert.equal(keys.press('tab', false), false);
  keys.press('arrowright', false);
  assert.deepEqual(keys.sample(), [1, 0]);
  keys.press('a', false);
  keys.press('arrowright', true);
  assert.deepEqual(keys.sample(), [-1, 0]);
  keys.press('arrowdown', false);
  assert.deepEqual(keys.sample(), [-1, 1]);
  keys.release('a');
  assert.deepEqual(keys.sample(), [1, 1]);
  keys.clear();
  keys.press('arrowdown', true);
  assert.equal(keys.sample(), undefined);
});

test('a short tap advances just once and a held key needs no auto-repeat', () => {
  const keys = new Steering();
  keys.press('arrowup', false);
  keys.release('arrowup');
  assert.deepEqual(keys.sample(), [0, -1]);
  assert.equal(keys.sample(), undefined);
  keys.press('s', false);
  for (let tick = 0; tick < 90; tick++) assert.deepEqual(keys.sample(), [0, 1]);
  keys.release('s');
  assert.equal(keys.sample(), undefined);
});

async function pilot() {
  const wasm = await readFile(new URL('./public/skiff.wasm', import.meta.url));
  const { step } = await loadGameWasm<{ step(x: number, y: number, tx: number, ty: number): number }>(
    Uint8Array.from(wasm).buffer, { step: 4 });
  const ship = new LocalShip(new WasmSessionRunner(step));
  ship.reconcile(1, 0, [100, 100]);
  return ship;
}

test('click, drag and held arrows have constant speed across display refresh rates', async () => {
  for (const mode of ['click', 'drag', 'arrow']) {
    const ship = await pilot();
    for (let i = 0; i < 60; i++) {
      if (mode === 'arrow') ship.advance([1, 0]);
      else ship.advance(undefined, [700 + (mode === 'drag' ? i : 0), 100]);
      const segment = ship.sample(0.5);
      if (i >= 6) {
        // Simulate delayed snapshots, coalesced inputs and a reordered packet.
        ship.reconcile(i + 2, mode === 'click' ? 1 : i - 4, [100 + 8 * (i - 5), 100]);
        ship.reconcile(i + 1, ship.sequence, [20, 20]);
      }
      assert.deepEqual(ship.sample(0.5), segment);
      for (const hz of [60, 90, 120, 144]) {
        for (let f = Math.ceil(i * hz / 30); f < (i + 1) * hz / 30; f++) {
          const phase = f * 30 / hz - i;
          const frame = ship.sample(phase)!;
          assert.ok(Math.abs(frame.x - (100 + 240 * f / hz)) < 1e-9);
          assert.equal(frame.y, 100);
        }
      }
    }
    assert.equal(ship.sequence, mode === 'click' ? 1 : 60);
  }
});

test('a late correction during a click cannot reverse motion or overshoot the stop', async () => {
  const ship = await pilot();
  ship.advance(undefined, [200, 100]);
  for (let i = 0; i < 8; i++) ship.advance();
  const last = ship.sample(1)!.x;
  ship.reconcile(11, 1, [113, 100]);
  assert.equal(ship.sample(1)!.x, last);
  let x = last;
  for (let i = 0; i < 20; i++) {
    ship.advance();
    const next = ship.sample(1)!.x;
    assert.ok(next >= x && next <= 200);
    x = next;
  }
  assert.equal(x, 200);
  ship.reconcile(40, 1, [200, 100]);
  ship.advance([-1, 0]);
  assert.equal(ship.sample(0.5)!.x, 196);
});

test('edge targets are identical to the packed destination and stop generating input', async () => {
  const ship = await pilot();
  assert.deepEqual(ship.advance(undefined, [-50, 100]), [20, 100]);
  for (let i = 0; i < 10; i++) assert.equal(ship.advance(undefined, [0, 100]), undefined);
  ship.reconcile(12, 1, [20, 100]);
  assert.equal(ship.advance([-1, 0]), undefined);
  assert.equal(ship.sequence, 1);
  assert.equal(ship.sample(1)!.x, 20);
});

test('Wasm pickup previews once, then reconciles replacement and rejected pickups', async () => {
  const wasm = await readFile(new URL('./public/skiff.wasm', import.meta.url));
  const {hit} = await loadGameWasm<{hit(x:number,y:number,sx:number,sy:number):number}>(
    Uint8Array.from(wasm).buffer, {hit:4});
  const p = new Pickups(hit);
  p.update([[100,100]], [75,100], 0);
  assert.equal(p.bonus(0),0);
  p.update([[100,100]], [76,100], 1);
  assert.equal(p.hidden(0,1),true);
  p.update([[100,100]], [160,100], 400);
  assert.equal(p.bonus(400),1);
  p.update([[320,320]], [160,100], 500);
  assert.equal(p.bonus(500),0);
  p.update([[320,320]], [320,320], 600);
  p.update([[320,320]], [320,320], 1700);
  assert.equal(p.hidden(0,1700),false);
  assert.equal(p.bonus(1700),0);
});

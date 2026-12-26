import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { measure, packet, Prediction } from './vision.ts';

test('binary landmarks, single face, aspect compensation and prediction replay', () => {
  const rules = new WebAssembly.Instance(
    new WebAssembly.Module(readFileSync(new URL('./public/blink.wasm', import.meta.url))),
  ).exports;
  const predict = new Prediction(rules as ConstructorParameters<typeof Prediction>[0]);
  const face = Array.from({ length: 478 }, () => ({ x: 0, y: 0 }));
  face[33].x = face[263].x = 80 / 1024;
  face[159].y = face[386].y = 40 / 1024;
  const eyes = measure([face], 0.5);
  assert.deepEqual(Array.from(new Uint8Array(packet(123, eyes))), [0, 0, 0, 123, 80, 20, 80, 20]);
  assert.equal(predict.sample(1, 100, measure([], 0.5)), 2);
  assert.equal(predict.sample(2, 120, measure([face, face], 0.5)), 4);
  assert.equal(predict.sample(3, 140, eyes), 0);
  assert.equal(predict.sample(4, 160, 0x50035003), 1);
  predict.sample(5, 190, eyes);
  assert.equal(predict.progress & 7, 1);
  predict.reconcile(40, 3, 40 << 4);
  assert.equal(predict.progress & 7, 1);
  predict.reconcile(42, 5, 0);
  assert.equal(predict.progress, 0);
  assert.equal(predict.sample(6, 250, 0x18081808), 3);
});

import { ContestState } from './state.ts';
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
  assert.equal(predict.sample(100, measure([], 0.5)), 2);
  assert.equal(predict.sample(120, measure([face, face], 0.5)), 4);
  assert.equal(predict.sample(140, eyes), 0);
  assert.equal(predict.sample(160, 0x50035003), 1);
  predict.sample(190, eyes);
  assert.equal(predict.progress & 7, 1);
  predict.correct(8);
  assert.equal(predict.progress & 7, 1);
  predict.correct(0);
  assert.equal(predict.progress, 0);
  assert.equal(predict.sample(250, 0x18081808), 3);
  predict.sample(300, eyes);
  assert.equal(predict.sample(320, 0x50035014), 5);
  predict.sample(350, eyes);
  assert.equal(predict.sample(1100, 0x50145003), 6);
  predict.sample(1150, eyes);
  predict.sample(1500, 0x50035003);
  predict.sample(1550, eyes);
  predict.sample(2300, eyes);
  assert.equal(predict.progress & 7, 3);
  predict.sample(2320, eyes);
  assert.equal(predict.progress, 4);
});

test('state requires a baseline and applies only complete ordered changes', () => {
  const view = new ContestState();
  assert.equal(view.apply(Uint8Array.of(0, 7)), false);
  assert.equal(view.apply(Uint8Array.of(255, 1)), false);
  assert.equal(view.apply(Uint8Array.of(255, 16, 48, 0, 0, 0, 0, 0)), true);
  assert.equal(view.apply(Uint8Array.of(0, 52)), true);
  assert.equal(view.apply(Uint8Array.of(0, 0, 8, 1)), false);
  assert.equal(view.apply(Uint8Array.of(0, 0, 0, 1)), false);
  assert.deepEqual(view.fields, Uint8Array.of(52, 48, 0, 0, 0, 0, 0));
  assert.equal(view.apply(Uint8Array.of(1, 0, 2, 7)), true);
  assert.deepEqual(view.fields, Uint8Array.of(52, 0, 7, 0, 0, 0, 0));
});

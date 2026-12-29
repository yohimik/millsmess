import test from 'node:test';
import assert from 'node:assert/strict';
import { WasmSessionRunner } from '../dist/index.js';

test('prediction is immediate, retransmits inputs and reconciles a private ack', () => {
  const values: number[] = [];
  let committed = 0;
  const state = WasmSessionRunner.collection(1, (input, record) => {
    record.setUint8(0,input.getUint8(0)+1);
    return input.getUint8(0) !== 0;
  }, (changes, tail, reset) => {
    if (reset) committed = 0;
    values.length = committed;
    for (const change of changes) values.push(change.getUint8(0));
    committed = values.length;
    for (const pending of tail) values.push(pending.getUint8(0));
  });
  const update = (first: number, ack: number, ...records: number[]) =>
    new DataView(Uint8Array.of(3,0,0,0,5,0,0,0,first,0,0,0,ack,...records).buffer);
  assert.throws(() => WasmSessionRunner.collection(0,()=>true,()=>{}));
  assert.equal(state.predict(Uint8Array.of(1)),false);
  state.reset(5);
  assert.equal(state.predict(Uint8Array.of(0)),false);
  assert.equal(state.predict(Uint8Array.of(1,2)),false);
  state.predict(Uint8Array.of(1));
  state.predict(Uint8Array.of(2));
  assert.deepEqual(values,[2,3]);
  assert.deepEqual(state.inputFrame(),Uint8Array.of(4,0,0,0,5,0,0,0,1,1,2));
  state.reconcile(update(0,0,2,3),false);
  assert.deepEqual(values,[2,3]);
  state.reconcile(update(0,1,2),true);
  assert.deepEqual(values,[2,3]);
  assert.deepEqual(state.inputFrame(),Uint8Array.of(4,0,0,0,5,0,0,0,2,2));
  state.reconcile(update(1,2,4),true);
  assert.equal(state.inputFrame(),undefined);
  assert.deepEqual(values,[2,4]);
  state.reconcile(update(2,0,7),false);
  assert.deepEqual(values,[2,4,7]);
  state.reconcile(update(2,2,7),true);
  state.reconcile(update(2,2,8),true);
  state.reconcile(update(2,0,9),false);
  state.reconcile(update(3,3,9),true);
  state.reconcile(update(3,1,9),true);
  assert.deepEqual(values,[2,4,7]);
  state.reset(6);
  state.reconcile(update(0,0,4),true);
  state.reconcile(new DataView(new ArrayBuffer(1)),false);
  assert.deepEqual(values,[]);
  for(let i=0;i<1024;i++) state.predict(Uint8Array.of(1));
  assert.equal(state.predict(Uint8Array.of(1)),false);
});

// Run against a running Star Skiff Compose project.
import { readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';
import {
  type StateUpdate,
  type MillsClient,
  connect,
  issueGuestToken,
  roomRegion,
  WasmSessionRunner,
} from '../../clients/typescript/dist/node.js';

const us = 'http://127.0.0.1:' + (process.env.MME_US_PORT || 8080);
const eu = 'http://127.0.0.1:' + (process.env.MME_EU_PORT || 8081);
async function checkPages() {
  const assets = new Set<string>();
  for (const page of ['/index.html', '/demo.html']) {
    const html = await readFile('dist' + page, 'utf8');
    assert.match(html, page === '/index.html' ? /<canvas/ : /id="start"/);
    const files = Array.from(html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g), (match) => match[1]);
    assert.ok(files.some((file) => file.endsWith('.js')), 'Missing Vite entry for ' + page);
    for (const file of files) assets.add(file);
  }
  for (const path of assets) {
    assert.ok((await readFile('dist' + path)).byteLength > 0, path);
  }
}

const key = () => crypto.randomUUID();
await checkPages();
const binary = await readFile('dist/skiff.wasm');
const inspector = 'http://127.0.0.1:' + (process.env.MME_INSPECTOR_PORT || 8082);
const { token } = await issueGuestToken({ baseURL: inspector });
const join = (roomId: string): Parameters<MillsClient['joinRoom']>[0] => ({
  roomId,
  role: 'player',
  simulationEncodings: ['json'],
  idempotencyKey: key(),
});
for (const [region, baseURL, other] of [
  ['us', us, eu],
  ['eu', eu, us],
]) {
  const wasm = await WasmSessionRunner.load('data:application/wasm;base64,' + binary.toString('base64'));
  const state = Promise.withResolvers<StateUpdate>();
  const client = await connect(token, { baseURL, onState: (frame) => state.resolve(frame) });
  const foreign = await connect(token, { baseURL: other });
  try {
    const { roomId } = await client.createRoom({
      gameId: 'skiff',
      regionId: region,
      idempotencyKey: key(),
      settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
    });
    assert.equal(client.region, region);
    assert.equal(roomRegion(roomId), region);
    const { engineId } = await client.startSession({ roomId, idempotencyKey: key() });
    assert.equal(engineId, region + '-1');
    await assert.rejects(foreign.joinRoom(join(roomId)), /room-closed/);
    const { ticket, schemaHash } = await client.joinRoom(join(roomId));
    await client.attach({
      ticket,
      schemaHash,
      protocol: 1,
      supported: [1],
      clientBuild: 'web',
      simulationEncodings: ['json'],
      nextInputSequence: '1',
    });
    const timer = setTimeout(() => state.reject(Error('No snapshot')), 5000);
    const frame = await state.promise;
    clearTimeout(timer);
    const {
      Node,
      Players: [pilot],
    } = JSON.parse(atob(frame.data.payload));
    assert.equal(Node, engineId);
    wasm.reconcile(+frame.tick, 0, [pilot.X, pilot.Y]);
    wasm.predict(1, [pilot.X + 24, pilot.Y]);
    assert.equal(wasm.position?.[0], pilot.X + 8);
    console.log(region, Node, 'guest, placement, isolation, attach, snapshot and prediction passed');
  } finally {
    client.disconnect();
    foreign.disconnect();
  }
  await new Promise((resolve) => setTimeout(resolve, 200));
}

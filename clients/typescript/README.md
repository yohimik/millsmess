# @millsmess/client

Use `@millsmess/client/browser` in a browser and `@millsmess/client/node` in Node.js. The default `@millsmess/client` export keeps the browser API for existing callers. Both entry points share framing, request correlation, typed contracts and Wasm prediction.

## Socket messages

Each WebSocket text message is a two-item JSON array. The first item is a versioned name. The second is an object containing named fields, including `stream` for attachment traffic. The client correlates `messageId` and `requestId` and unwraps `createdRoom`, `joinedRoom` and `startedSession` for callers.

```json
["v1:socket.connect",{"token":"synthetic"}]
["v1:player.connected",{"region":"us","player":{"playerId":"guest1","connectionId":"c1"}}]
["v1:media.description",{"stream":2,"ticket":"synthetic","description":{"type":"offer","sdp":"v=0..."}}]
["v1:media.description",{"stream":2,"description":{"type":"answer","sdp":"v=0..."}}]
["v1:media.candidates",{"stream":2,"candidates":[{"candidate":"candidate:...","sdpMLineIndex":0}]}]
```

After setting the local description, call `client.offer(pc, ticket, stream, source)`. Omit `source` to publish. The client sends later ICE candidates on that stream. Use `onDescription` and `onCandidates` to apply incoming objects to the same peer. For manual signaling use `client.description` and `client.candidates`. Call `client.stopMedia(ticket, stream)` to release media.

## Node.js

Node has no page origin. Pass an absolute HTTP or HTTPS URL for guest issuance and connection. The [regional smoke test](../../tests/integration/smoke.ts) exercises this API against both shards.

```ts
import { connect, issueGuestToken } from '@millsmess/client/node';

const baseURL = 'http://127.0.0.1:8080';
const { token } = await issueGuestToken({ baseURL: 'http://127.0.0.1:8082' });
const client = await connect(token, { baseURL });
client.disconnect();
```

## Browser

This workspace package uses the generated [wire contracts](../../eventcatalog/generated/js/index.d.ts) for TypeScript checking. Its browser module uses native fetch, WebSocket and WebAssembly. The browser and Node entries expose `loadGameWasm` and `WasmSessionRunner` from [client WebAssembly support](../wasm/README.md). Star Skiff imports `@millsmess/client/browser` directly. Vite bundles the SDK and prediction runner for both pages. See [the guest example](../../examples/arena/demo.ts) for the full lifecycle and [the game](../../examples/arena/game.ts) for input and media.

```ts
import { issueGuestToken, MillsClient, WasmSessionRunner } from '@millsmess/client/browser';

const guest = await issueGuestToken();
const runner = await WasmSessionRunner.load('/skiff.wasm');
const client = await MillsClient.connect(guest.token, {
  onState(frame) {
    const snapshot = JSON.parse(atob(frame.data.payload));
    const me = snapshot.Players.find((p: { ID: string }) => p.ID === guest.playerId);
    if (me) runner.reconcile(Number(frame.tick), Number(frame.ack.ackInputSequence), [me.X, me.Y]);
  }
});
const key = () => crypto.randomUUID();
const { roomId } = await client.createRoom({
  gameId: 'skiff', regionId: client.region,
  settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
  idempotencyKey: key()
});
await client.startSession({ roomId, idempotencyKey: key() });
const { ticket, schemaHash } = await client.joinRoom({
  roomId, role: 'player', simulationEncodings: ['json'], idempotencyKey: key()
});
await client.attach({
  ticket, schemaHash, protocol: 1, supported: [1], clientBuild: 'web',
  simulationEncodings: ['json'], nextInputSequence: '1'
});
```

For an existing room, skip creation and session start. Use the invite's original browser origin. Both guest issuance and connection take an optional `baseURL` and `timeoutMs`. The default origin is the current page. Set `socketURL` to the exact WebSocket URL or path if it differs from `/`. Connection sends only the token and resolves on the private `v1:player.connected` event. Read `client.region` and `client.player` after connecting. Use `roomRegion(roomId)` to select a shard from an invitation before connecting. A rejected token closes the connection. Requests correlate by message ID and stream. Call `client.disconnect()` when leaving.

## Client prediction

Use `loadGameWasm` with a URL or an `ArrayBuffer` and the required function arities. For example, [Staring Contest](../../examples/staring-contest/vision.ts) loads a module with two functions.

```ts
import { loadGameWasm } from '@millsmess/client/browser';

type Rules = {
  classify(eyes: number): number;
  predict(state: number, tick: number, observation: number): number;
};
const rules = await loadGameWasm<Rules>('/blink.wasm', { classify: 1, predict: 3 });
const observation = rules.classify(0x50145014);
const progress = rules.predict(0, 1, observation);
```

For games with packed XY movement, `WasmSessionRunner` handles local replay. Use `client.input(frame)` and `runner.predict(sequence, [x, y])` on a new local target. Call `runner.predict(sequence)` on ticks with no new input. The movement ABI exports `step(x, y, targetX, targetY)` with a 32-bit result containing X in the high 16 bits and Y in the low 16 bits. The runner initializes the module, advances movement, discards old snapshots and replays pending inputs. The server remains authoritative.

Run `dispat run generate --package typescript-client --since all` from the repository root to regenerate the checked-in ESM and declarations. Run `dispat run tests --package typescript-client --since all` to check for stale artifacts and test both entry points. Run `dispat run tests --package wasm-engine --since all` for the Wasm runner.

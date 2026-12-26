# @millsmess/client

Use `@millsmess/client/browser` in a browser and `@millsmess/client/node` in Node.js. The default `@millsmess/client` export keeps the browser API for existing callers. Both entry points share framing, request correlation, typed contracts and Wasm prediction.

## Node.js

Node has no page origin. Pass an absolute HTTP or HTTPS URL for guest issuance and connection. The [regional smoke test](../../tests/integration/smoke.ts) exercises this API against both shards.

```ts
import { connect, issueGuestToken } from '@millsmess/client/node';

const baseURL = 'http://127.0.0.1:8080';
const { token } = await issueGuestToken({ baseURL });
const client = await connect(token, { baseURL });
client.disconnect();
```

## Browser

This workspace package uses the generated [wire contracts](../../eventcatalog/generated/js/index.d.ts) for TypeScript checking. Its browser module uses native fetch, WebSocket and WebAssembly. It re-exports `WasmSessionRunner` from the separate [Wasm engine](../../engine/wasm/README.md). Star Skiff serves the client at `/client.js` and maps `@millsmess/wasm-engine` to `/session.js` with a browser import map. See [the guest example](../../examples/arena/browser/demo.ts) for the full lifecycle and [the game](../../examples/arena/browser/game.ts) for input and media.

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
  gameId: 'skiff', regionId: await fetch('/region').then(r => r.text()),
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

For an existing room, skip creation and session start. Use the invite's original browser origin. Both guest issuance and connection take an optional `baseURL` and `timeoutMs`. The default origin is the current page. Connection sends only the token on the control stream and resolves after sending it. A rejected token closes the connection. Requests correlate by message ID and stream. Call `client.disconnect()` when leaving.

Use `client.input(frame)` and `runner.predict(sequence, [x, y])` on a new local target. Call `runner.predict(sequence)` on ticks with no new input. The movement ABI exports `step(x, y, targetX, targetY)` with a 32-bit result containing X in the high 16 bits and Y in the low 16 bits. The runner initializes the module, advances movement, discards old snapshots and replays pending inputs. The server remains authoritative.

Run `dispat run generate --package typescript-client --since all` from the repository root to regenerate the checked-in ESM and declarations. Run `dispat run tests --package typescript-client --since all` to check for stale artifacts and test both entry points. Run `dispat run tests --package wasm-engine --since all` for the Wasm runner.

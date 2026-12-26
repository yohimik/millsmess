# Star Skiff

Collect stars in a six-player room. Steer with the arrow keys, WASD, or by dragging across the arena. Each star adds one to the current game score. Leaving clears the score. No account or persistent points are created.

## Regional Compose game

From this directory run

```sh
docker compose up -d --build --wait
docker compose ps
node smoke.ts
```

The [Dockerfile](Dockerfile) builds three non-root images with a shared Go binary and distinct service entry points. The [Compose project](compose.yaml) starts seven containers. Only the two Socket HTTP ports are published, both on loopback. Change them with `MME_US_PORT` and `MME_EU_PORT` before starting Compose and running the smoke test.

| Local shard | Browser | Minimal client | Kafka engine inbox |
| --- | --- | --- | --- |
| US | [Play](http://127.0.0.1:8080/) | [Demo](http://127.0.0.1:8080/demo) | `mme.us.engine.node-1` |
| EU | [Play](http://127.0.0.1:8081/) | [Demo](http://127.0.0.1:8081/demo) | `mme.eu.engine.node-1` |

The shards simulate two regions on a single Docker host. Each has one Socket and one Engine. Both use a shared Inspector, Redis instance and single-node Kafka broker. Inspector issues guest tokens through GraphQL and verifies them on the private placement endpoint. The token can be used in either region. Use the invite URL from the correct Socket to reach the original room.

Inspector publishes `PlaceSession` and `SyncRoomMember` to the regional Kafka topic in session order. Engine validates those messages and writes the placement index and temporary admission to Redis. The index expires ten minutes after placement or the last admission. The gateway opens a private Engine stream for that connection. Live inputs and snapshots use WebSocket. The smoke test uses Node 24 and checks both regional routes, cross-region guest verification, room isolation, attachment and prediction.

This development topology uses plaintext internal transports and ephemeral state. It has no multi-host failover or durable recovery. Restarting Inspector invalidates outstanding guest tokens. Use `docker compose down` to stop the game. Other games can define their own images, services and private networks beside their own source.

## Client prediction

The compiled [game module](web/skiff.wasm), [Wasm session runner](../../engine/wasm/README.md) and [TypeScript client](../../clients/typescript/README.md) ship with the example. The native server and TinyGo module compile the same [movement, bounds, star and pickup rules](game/game.go). The client runs movement locally at 30 Hz. Each snapshot replaces the predicted position and the runner replays up to 32 unacknowledged movement steps. The server owns pickups and scores.

Edit [the game](browser/game.ts) and [the guest demo](browser/demo.ts) in TypeScript. Run `pnpm build:web` at the repository root before rebuilding the Go binary or Docker images. Both embed the compiled modules from `web/`.

From the repository root, `pnpm build:client` rebuilds the browser client. `pnpm build:wasm` compiles the game with a pinned TinyGo Docker image on linux/amd64. Override `TINYGO_IMAGE` to choose another compatible image. Run `go test ./examples/arena/game` with Node installed to compare 600 native and Wasm ticks. Rebuild the containers after changing embedded files.

## Local game with optional video

The Compose game runs without video. To try the WebRTC relay and local multi-worker migration, use Go 1.26 or newer. From the repository root run

```sh
go run ./examples/arena -listen 127.0.0.1:8090 -engines 2 -video
```

1. Open [Star Skiff](http://127.0.0.1:8090). Inspector issues a temporary guest token. The browser connects to Socket with that token, creates an unlisted room, starts a session and attaches to Engine.
2. Select **Copy invite** and open the link in another browser tab. Each tab gets its own guest token.
3. Select **Start video chat** in both tabs and grant camera and microphone access. **Leave video chat** keeps the game running. Omit `-video` at startup to disable signaling and hide the control.

Media uses Pion WebRTC. Each participating player sends one VP8/Opus stream to Engine, which forwards packets to interested room peers. No recording is enabled. Use localhost for this demo. Remote browsers require HTTPS and secure WebSockets for camera access, and some networks need TURN. This example has no TURN configuration.

## How rooms scale

`-engines` starts 1–64 independent Kit Engine workers inside one process. Each worker has a 30 Hz loop and a budget of 12 units. A room costs one unit plus one per joined pilot. Inspector places new sessions on the least loaded eligible worker. A growing room that reaches its worker's limit moves as a unit under the room lock, retaining its session, pilots, game state and streams. A stale worker skips the room. When no worker fits, the join fails. Each player has one pending snapshot slot so a slow connection cannot block simulation.

The [lobby](lobby.go), [gateway](control.go), [simulation](simulation.go) and [media relay](media.go) implement the playable subset of the [service contracts](../../services/README.md). Workers share memory. This example demonstrates local placement and migration only. Restarting clears all rooms and invalidates the ephemeral signing key.

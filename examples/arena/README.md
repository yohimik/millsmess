# Star Skiff

Collect stars in a six-player room. Steer with the arrow keys, WASD, or by dragging across the arena. Each star adds one to the current game score. Leaving clears the score. No account or persistent points are created.

## One-file backend

[main.go](main.go) implements the [session interface](../../pkg/session/session.go) and registers a new session factory with [Engine](../../services/engine/server.go). Each room has its own ships and stars. [game/game.go](game/game.go) contains the deterministic rules shared with the Wasm prediction build.

1. Set the ID, build, schema hash, player limit and tick rate in the registration. The build exports [profile.json](profile.json) from that registration for Inspector. Regenerate it with `dispat run generate --package star-skiff --since all` after changing those values.
2. Initialize the session in `Init`, create a ship on `OnJoin` and release its seat on `OnLeave`. Engine calls `End` when the room closes.
3. Decode the latest input for each seat in `OnInput`. Advance the game in `Tick`. Return a snapshot in `Commit`. Engine supplies the roster, camera IDs, worker ID and owner epoch to the [session runner](../../pkg/sessionengine/runner.go). The runner calls the game callbacks in order.
4. Build the game image. Reuse the stock Inspector and Socket images across games. The [Compose file](compose.yaml) selects the game package through `GAME_DIR` and mounts the exported profile and browser files read-only.

This example implements the native JSON session path and browser movement prediction. The full [game module contract](../../specs/mme/SPEC.md#1114-game-module-interface) also describes snapshot restore, upgrades and portable server runners.

## Regional Compose game

From the repository root, after installing the workspace dependencies, run

```sh
dispat run build --package inspector,socket,star-skiff --since all
dispat run start --since all
dispat run smoke --since all
```

The [shared Dockerfile](../../services/Dockerfile) builds two stock images and one game image. Once the stock images are available, use `dispat run build --package star-skiff --since all` for game changes. The [Compose project](compose.yaml) starts seven containers. Only the two Socket HTTP ports are published, both on loopback. Change them with `MME_US_PORT` and `MME_EU_PORT` before starting Compose and running the smoke test.

| Local shard | Browser | Minimal client | Kafka engine inbox |
| --- | --- | --- | --- |
| US | [Play](http://127.0.0.1:8080/) | [Demo](http://127.0.0.1:8080/demo) | `mme.us.engine.node-1` |
| EU | [Play](http://127.0.0.1:8081/) | [Demo](http://127.0.0.1:8081/demo) | `mme.eu.engine.node-1` |

The shards simulate two regions on a single Docker host. Each has one Socket, one Inspector, one Engine and one private Redis instance. The two Inspectors share a signing key and a single-node Kafka broker. Inspector issues guest tokens through GraphQL and verifies them on the private placement endpoint. The token can be used in either region. Use the invite URL from the correct Socket to reach the original room.

Each Engine reads `MILLSMESS_ENGINE_MAX_SESSIONS` at startup. For example, set it to `2` before starting Compose to allow two concurrent sessions **per region** in this topology. The example uses the small class, with a default and ceiling of 64. Recreate the Engine containers to apply a changed environment value. Inspector reads the declared limit from the regional Engine over private HTTP and skips full targets. Engine also enforces the limit locally. Existing sessions can still accept players within their seat and load budgets.

Inspector publishes `PlaceSession` and `SyncRoomMember` to the regional Kafka topic in session order. Engine validates those messages and writes the placement index and temporary admission to Redis. The index expires ten minutes after placement or the last admission. The gateway opens a private Engine stream for that connection. Live inputs and snapshots use WebSocket. The smoke test uses Node 26 and checks both regional routes, cross-region guest verification, room isolation, attachment and prediction.

This development topology uses plaintext internal transports and ephemeral state. It has no multi-host failover or durable recovery. Restarting Inspector invalidates outstanding guest tokens. Use `dispat run stop --since all` to stop the game. Other games can define their own images, services and private networks beside their own source.

## WebSocket driver

Star Skiff defaults to `WS_DRIVER=coder`. To use [dgrr WebSocket](../../pkg/adapters/dgrrws) for the public Socket endpoint and private Engine link on both shards, run the following after building the images.

```sh
WS_DRIVER=dgrr dispat run start --since all
dispat run smoke --since all
```

For the in-process game, run `WS_DRIVER=dgrr dispat run video --since all`. Clients use the same guest token, URLs and `mme.v1` subprotocol with either driver. Star Skiff keeps native TCP and UDP listeners disabled.

## Google Cloud Pub/Sub

The default stack uses Kafka. The [Pub/Sub overlay](compose.pubsub.yaml) removes Kafka from startup and selects the [Google Cloud adapter](../../pkg/adapters/gcpubsub) for Inspector and both Engines. The regional routes, Redis handoff and Socket clients stay the same.

1. Provision the topics `mme.us.engine.node-1` and `mme.eu.engine.node-1`. Give each topic a pull subscription with the identical ID and message ordering enabled. The adapter checks these resources at readiness and never creates them.
2. Set `GOOGLE_CLOUD_PROJECT` and make Application Default Credentials available inside the containers. Inspector needs topic lookup and publish access. Each Engine needs lookup and consume access on its subscription. For an emulator, set `PUBSUB_EMULATOR_HOST` to a host and port reachable from the containers.
3. Use Docker Compose with support for `!override`. Stop the default stack before switching drivers. From the repository root use the following commands with the same environment for startup and shutdown. Compose resolves the two files from the game directory.

```sh
export COMPOSE_FILE=compose.yaml:compose.pubsub.yaml
dispat run config --since all
dispat run start --since all
dispat run smoke --since all
dispat run stop --since all
```

Inspector uses the session ID as the Kafka record key or Pub/Sub ordering key. Engine commits Kafka offsets after processing the batch. Pub/Sub acknowledges completed commands and negatively acknowledges transient failures. Both transports can redeliver. The integration suite runs both regional pairs against local Kafka and Pub/Sub test servers without cloud credentials.

## Vite frontend

The [game](index.html) and [guest demo](demo.html) share this [Vite project](vite.config.ts). Each imports the workspace client in TypeScript. With Compose running, start the development server from the repository root in another terminal.

```sh
dispat run frontend --package star-skiff --since all
```

Open [the game](http://127.0.0.1:5173/) or [the demo](http://127.0.0.1:5173/demo). Edit [game.ts](game.ts), [demo.ts](demo.ts) or [style.css](style.css) for live updates. Vite proxies `/graphql`, `/region` and `/ws` to the US Socket on port 8080 by default. Set `MME_SOCKET_URL=http://127.0.0.1:8081` before starting Vite to use the EU shard, or use port 8090 with the local video game.

Run `dispat run generate --package star-skiff --since all` to type-check the frontend, bundle both pages into `dist/` and export the game profile. Compose mounts that directory read-only into both Socket containers. The build copies [the compiled prediction module](public/skiff.wasm) to `/skiff.wasm`.

## Client prediction

The compiled [game module](public/skiff.wasm), [Wasm session runner](../../engine/wasm/README.md) and [TypeScript client](../../clients/typescript/README.md) ship with the example. The native server and TinyGo module compile the same [movement, bounds, star and pickup rules](game/game.go). The client runs movement locally at 30 Hz. Each snapshot replaces the predicted position and the runner replays up to 32 unacknowledged movement steps. The server owns pickups and scores.

From the repository root, `dispat run generate --package typescript-client --since all` rebuilds the browser client. `dispat run build --package wasm-engine --since all` compiles the game with a pinned TinyGo Docker image on linux/amd64. Override `TINYGO_IMAGE` to choose another compatible image. Run `dispat run tests --package wasm-engine --since all` with Node installed to compare 600 native and Wasm ticks. Regenerate Star Skiff after changing either dependency to refresh the Vite bundle.

## Local game with optional video

The Compose game runs without video. To try the WebRTC relay and local multi-worker migration, use Go 1.27.5. From the repository root run

```sh
dispat run video --since all
```

1. Open [Star Skiff](http://127.0.0.1:8090). Inspector issues a temporary guest token. The browser connects to Socket with that token, creates an unlisted room, starts a session and attaches to Engine.
2. Select **Copy invite** and open the link in another browser tab. Each tab gets its own guest token.
3. Select **Start video chat** in both tabs and grant camera and microphone access. **Leave video chat** keeps the game running. Omit `-video` at startup to disable signaling and hide the control.

Media uses Pion WebRTC. Each participating player sends one VP8/Opus stream to Engine, which forwards packets to interested room peers. No recording is enabled. Use localhost for this demo. Remote browsers require HTTPS and secure WebSockets for camera access, and some networks need TURN. This example has no TURN configuration.

## How rooms scale

The `mme_dev` build links all three services in one process. `MILLSMESS_ENGINE_MAX_SESSIONS` applies separately to each worker. `-engines` starts 1–64 independent Kit Engine workers inside one process. Each worker has a 30 Hz loop and a budget of 12 units. A room costs one unit plus one per joined pilot. Inspector places new sessions on the least loaded eligible worker. A growing room that reaches its worker's limit moves as a unit under the room lock, retaining its session, pilots, game state and streams. A stale worker skips the room. When no worker fits, the join fails. Each player has one pending snapshot slot so a slow connection cannot block simulation.

The [Inspector lobby](../../services/inspector/lobby.go), [Socket gateway](../../services/socket/control.go), [simulation loop](../../services/engine/simulation.go) and [media relay](../../services/engine/media.go) implement the playable subset of the [service contracts](../../services/README.md). Workers share memory. This example demonstrates local placement and migration only. Restarting clears all rooms and invalidates the ephemeral signing key.

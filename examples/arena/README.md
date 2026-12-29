# Star Skiff

Collect stars in a six-player room. Steer with the arrow keys, WASD, or by dragging across the arena. Each star adds one to the current game score. After two minutes without new steering input, Engine disconnects that player. Pings and voice chat do not extend the timer. Leaving clears the score. No account or persistent points are created.

[Play online](https://arena.millsmess.dev/). Choose US or Europe, select a gameplay transport and join. A cold regional server can take a minute to start. Choose **Cancel** in the browser or press **Esc** on desktop to leave while connecting. Players waiting in the same region share one VM. When the last player cancels before startup completes, Inspector requests shutdown immediately. Send a friend the invite link to play in the same room.

On a phone, tap or drag to steer. Rotate to landscape for a wider field with controls beside the arena. Tap the latency button to show or hide server and protocol choices. Browsers start with unordered WebRTC and desktop terminals start with UDP.

The lobby measures round trips to Notary and each regional Socket. Once attached, the client displays round trips over each available gameplay transport. A dash means no reply yet. Only the selected transport carries gameplay. Socket stays open for authentication and room control.

| Client | Ordered default | Unordered default | Other choices |
| --- | --- | --- | --- |
| Browser | WebSocket | WebRTC unordered | WebRTC ordered |
| Native desktop or mobile | TCP | UDP | WebSocket and both WebRTC modes |

Use `sessionTransport(platform, ordered)` in [TypeScript](../../clients/typescript/src/session.ts) or `client.Select(platform, ordered)` in [Go](../../clients/go/session.go). To pin a transport, pass its name explicitly. Native sockets require the Go client.

## Desktop

The [terminal client](desktop/main.go) requires no JavaScript. From the repository root, build the Windows x64, Linux x64, macOS Intel (`darwin-amd64`) and macOS Apple Silicon (`darwin-arm64`) executables with Go.

```sh
dispat run desktop --since all --package arena
.dispat/arena/arena-darwin-arm64 -region eu -protocol udp
```

Choose U or E and keys 1–5, then Enter. Steer with WASD, arrows or a click. Esc quits. Pass `-room ID` to join a friend. Use `-smoke` to exit after a confirmed input and RTT. For local Compose, add `-server http://127.0.0.1:5173` with Vite running. Room voice and video are browser features.

The browser and terminal advance the ship at 30 Hz using the same game rules. They retain up to 96 predicted steps and match each acknowledged destination to the confirmed position. A late snapshot can confirm part of a course without restarting it. The browser runs the compiled `hit` rule locally and immediately previews each pickup once. Replacement star coordinates clear the preview, and an unconfirmed pickup expires after a second. Engine owns the final score and membership. The terminal draws at 60 Hz and uses Braille dots for finer motion when the font supports them. Arrows and WASD set a course that persists across gaps in terminal key repeat. Press Space to brake, or click a destination.

Ping displays refresh every second. The browser times an uncached HEAD on each regional Socket path after warmup. The desktop lobby times WebSocket control frames after connection setup. Neither probe creates a player. In a room the transport figures show round trips to the game session. The browser also shows the selected ICE protocol and network RTT when available. Chrome and native Pion can select different routes to the same Engine.

Star Skiff sends sealed UDP records directly to the shared [kcp-go](https://github.com/xtaci/kcp-go) listener. It uses the same path for pings and input. This avoids the stream handshake and transmit queue for compact frames. The standard native profile still supports KCP out-of-band packets. Joining starts the selected transport first while comparison paths open in the background.

## One-file backend

[main.go](main.go) implements the [session interface](../../pkg/session/session.go) and registers a new session factory with [Engine](../../services/engine/server.go). Each room has its own ships and stars. [game/game.go](game/game.go) contains the deterministic rules shared with the Wasm prediction build.

1. Set the ID, build, schema hash, player limit and tick rate in the registration. The build exports [profile.json](profile.json) from that registration for Inspector. Regenerate it with `dispat run generate --package arena --since all` after changing those values.
2. Initialize the session in `Init`, create a ship on `OnJoin` and release its seat on `OnLeave`. Engine calls `End` when the room closes.
3. Decode the latest input for each seat in `OnInput`. Advance the game in `Tick`. Return a snapshot in `Commit`. Engine supplies the roster, camera IDs, worker ID and owner epoch to the [session runner](../../pkg/sessionengine/runner.go). The runner calls the game callbacks in order.
4. Build the game image. Reuse the stock Notary, Inspector and Socket images across games. The [Compose file](compose.yaml) selects the game package through `GAME_DIR` and mounts the exported profile and browser files read-only.

This example uses binary simulation with an explicitly negotiated gameplay path. The browser decodes the same board as the Go client. The first state contains packed positions, the roster, camera IDs and scores. Later packets identify the tick they depend on and only carry changed runs. A gap causes a baseline request. A duplicate or old input cannot override the latest target. Unacknowledged taps retry after 150 ms. WebSocket wraps the binary payload in the catalog envelope. TCP, UDP and WebRTC carry the direct binary frames documented in the [Arena profile](../../specs/mme/SPEC.md#arena-transport-selection). The full [game module contract](../../specs/mme/SPEC.md#1114-game-module-interface) also describes snapshot restore, upgrades and portable server runners.

## Regional Compose game

After [setting up the workspace](../../README.md#setup) and [selecting published or local service images](../../README.md#play-star-skiff), run from the root

```sh
dispat run build --package arena --since all
dispat run start --since all
dispat run smoke --since all
dispat run frontend --package arena --since all
```

The [game Dockerfile](Dockerfile) builds only Star Skiff with Engine. The [Compose project](compose.yaml) pulls Notary, Inspector and Socket independently. Vite serves both pages and proxies the regional WebSockets on loopback ports 8080 and 8081 and Notary on 8082. Set `MME_US_PORT`, `MME_EU_PORT` and `MME_NOTARY_PORT` to change those ports.

| Local shard | Browser | Minimal client | Kafka engine inbox |
| --- | --- | --- | --- |
| US | [Play](http://127.0.0.1:5173/) | [Demo](http://127.0.0.1:5173/demo.html) | `mme.us.engine.node-1` |
| EU | [Play](http://127.0.0.1:5173/?region=eu) | [Demo](http://127.0.0.1:5173/demo.html?region=eu) | `mme.eu.engine.node-1` |

The shards simulate two regions on a single Docker host. Each has one Socket, one Inspector, one Engine and one private Redis instance. Both regions share one Notary and one Kafka broker. Notary publishes the default region, issues guest tokens through GraphQL and verifies them privately for Socket. The token can be used in either region. Invites use the complete room ID. The client selects US for `00` and Europe for `01`.

Each Engine reads `MILLSMESS_ENGINE_MAX_SESSIONS` at startup. For example, set it to `2` before starting Compose to allow two concurrent sessions **per region** in this topology. The example uses the small class, with a default and ceiling of 64. Recreate the Engine containers to apply a changed environment value. Inspector reads the declared limit from the regional Engine over private HTTP and skips full targets. Engine also enforces the limit locally. Existing sessions can still accept players within their seat and load budgets.

Inspector publishes `PlaceSession` and `SyncRoomMember` to the regional Kafka topic in session order. Engine validates those messages and writes the placement index and temporary admission to Redis. The index expires ten minutes after placement or the last admission. The gateway opens a private Engine stream for that connection. The Node 26 smoke test uses WebSocket and checks both regional routes, cross-region guest verification, room isolation, attachment and prediction. The desktop smoke test checks compact UDP input acknowledgement and ping.

This development topology uses plaintext internal transports and ephemeral state. It has no multi-host failover or durable recovery. Restarting Notary closes active admission streams. Use `dispat run stop --since all` to stop the game. Other games can define their own images, services and private networks beside their own source.

## WebSocket driver

Both shards use [dgrr WebSocket](../../pkg/adapters/dgrrws) for the public Socket endpoint and private Engine link. Leave `WS_DRIVER` unset or set it to `dgrr`. Clients connect with a guest token and the `mme.v1` subprotocol. Engine accepts framed TCP and UDP gameplay on port 42201 in the US and 42101 in Europe under Compose. Pion multiplexes ICE on 42200 and 42100 respectively.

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
dispat run frontend --package arena --since all
```

Open [the game](http://127.0.0.1:5173/) or [the demo](http://127.0.0.1:5173/demo.html). Edit [game.ts](game.ts), [demo.ts](demo.ts) or [style.css](style.css) for live updates. Vite sends `/graphql` and `/regions` to Notary. It strips the `/us` or `/eu` routing prefix when forwarding upgrades to the Socket root `/`.

Run `dispat run generate --package arena --since all` to type-check the frontend, bundle both pages into `dist/` and export the game profile. Vite serves both pages. The build copies [the compiled prediction module](public/skiff.wasm) to `/skiff.wasm`.

## Client prediction

The compiled [game module](public/skiff.wasm), [Wasm session runner](../../clients/wasm/README.md) and [TypeScript client](../../clients/typescript/README.md) ship with the example. The native server and TinyGo module compile the same [movement, bounds, star and pickup rules](game/game.go). The browser runs the compiled Wasm module at 30 Hz. The desktop client links the same step function directly. The web client interpolates between consecutive Wasm steps using the fraction of a tick elapsed at draw time. A delayed packet cannot move a frame already being drawn. Acknowledgements for superseded destinations still update the board, while the local ship follows the latest course. During movement, the client applies up to one world unit of position correction per tick and stops at the requested target. The server owns pickups and scores.

From the repository root, `dispat run generate --package typescript --since all` rebuilds the browser client. `dispat run wasm --package arena --since all` compiles the game with a pinned TinyGo Docker image on linux/amd64. Override `TINYGO_IMAGE` to choose another compatible image. Run `dispat run test:unit --package arena --since all` with Node installed to compare 600 native and Wasm ticks. Regenerate Star Skiff after changing either dependency to refresh the Vite bundle.

## Local game with optional video

Room audio starts muted. Click **Unmute** to request microphone access and **Mute** to stop capture. Camera access is separate. Only players in the same room receive published tracks. To try the local multi-worker setup, use Go 1.27.5. From the repository root run

```sh
dispat run video --since all
```

1. Open [Star Skiff](http://127.0.0.1:8090). Notary issues a temporary guest token. The browser connects to Socket with that token, creates an unlisted room, starts a session and attaches to Engine.
2. Select **Copy invite** and open the link in another browser tab. Each tab gets its own guest token.
3. Select **Camera** in both tabs and grant camera access. Use **Unmute** for voice. **Camera off** keeps the game running. Omit `-video` at startup to disable signaling and hide the control.

Media uses Pion WebRTC. Each participating player sends one VP8/Opus stream to Engine, which forwards packets to interested room peers. No recording is enabled. Use localhost for this demo. Remote browsers require HTTPS and secure WebSockets for camera access, and some networks need TURN. This example has no TURN configuration.

## How rooms scale

In the [cloud deployment](../../infra/README.md), each region starts with one Swarm manager running rooms. Sustained CPU or RAM pressure starts a worker. Each node hosts up to 32 rooms, and Inspector reserves every room’s six seats before the first pilot joins. New rooms can use the other node. Existing pilots stay together on the original node as their room fills.

The `mme_dev` build links all four services in one process. `MILLSMESS_ENGINE_MAX_SESSIONS` applies separately to each worker. `-engines` starts 1–64 independent Kit Engine workers inside one process. Each worker has a 30 Hz loop and a budget of 12 units. A room costs one unit plus one per joined pilot. Inspector places new sessions on the least loaded eligible worker. A growing room that reaches its worker's limit moves as a unit under the room lock, retaining its session, pilots, game state and streams. A stale worker skips the room. When no worker fits, the join fails. Each player has one pending snapshot slot so a slow connection cannot block simulation.

The [Inspector lobby](../../services/inspector/lobby.go), [Socket gateway](../../services/socket/control.go), [simulation loop](../../services/engine/simulation.go) and [media relay](../../services/engine/media.go) implement the playable subset of the [service contracts](../../services/README.md). In the single-process demo workers share memory, enabling local migration. The cloud deployment keeps room state on its original VM. Restarting clears all rooms and invalidates the ephemeral signing key.

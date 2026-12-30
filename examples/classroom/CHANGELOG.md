# Changelog

## classroom/v1.0.0-rc.8 (2026-12-30)

### Dependencies

- engine: 1.0.0-rc.11 -> 1.0.0-rc.12


## classroom/v1.0.0-rc.7 (2026-12-30)

### Dependencies

- engine: 1.0.0-rc.10 -> 1.0.0-rc.11
- infra: 1.0.0-rc.9 -> 1.0.0-rc.10
- pion: 1.0.0-rc.5 -> 1.0.0-rc.6


## classroom/v1.0.0-rc.6 (2026-12-30)

### Fixes

- release inactive video streams and configure black playback

### Dependencies

- engine: 1.0.0-rc.9 -> 1.0.0-rc.10
- infra: 1.0.0-rc.7 -> 1.0.0-rc.8


## classroom/v1.0.0-rc.5 (2026-12-30)

### Features

- export older encrypted console downloads and document direct playback

### Dependencies

- engine: 1.0.0-rc.8 -> 1.0.0-rc.9
- infra: 1.0.0-rc.6 -> 1.0.0-rc.7
- objectstore: 1.0.0-rc.1 -> 1.0.0-rc.2
- pion: 1.0.0-rc.4 -> 1.0.0-rc.5
- inspector: 1.0.0-rc.7 -> 1.0.0-rc.8
- socket: 1.0.0-rc.8 -> 1.0.0-rc.9
- notary: 1.0.0-rc.7 -> 1.0.0-rc.8
- typescript: 1.0.0-rc.5 -> 1.0.0-rc.6


## classroom/v1.0.0-rc.4 (2026-12-30)

### Features

- disclose deployed recording and support operator playback with Cloud KMS

### Dependencies

- engine: 1.0.0-rc.7 -> 1.0.0-rc.8
- infra: 1.0.0-rc.5 -> 1.0.0-rc.6
- objectstore: 1.0.0-rc.0 -> 1.0.0-rc.1


## classroom/v1.0.0-rc.3 (2026-12-29)

### Features

- archive unlocked main-room media and inspect lesson history offline

### Dependencies

- engine: 1.0.0-rc.6 -> 1.0.0-rc.7
- objectstore: 0.0.0 -> 1.0.0-rc.0
- pion: 1.0.0-rc.2 -> 1.0.0-rc.3
- inspector: 1.0.0-rc.5 -> 1.0.0-rc.6
- socket: 1.0.0-rc.6 -> 1.0.0-rc.7
- notary: 1.0.0-rc.5 -> 1.0.0-rc.6
- typescript: 1.0.0-rc.3 -> 1.0.0-rc.4


## classroom/v1.0.0-rc.2 (2026-12-29)

### Dependencies

- engine: 1.0.0-rc.5 -> 1.0.0-rc.6
- inspector: 1.0.0-rc.4 -> 1.0.0-rc.5
- socket: 1.0.0-rc.5 -> 1.0.0-rc.6
- notary: 1.0.0-rc.4 -> 1.0.0-rc.5


## classroom/v1.0.0-rc.1 (2026-12-29)

### Fixes

- align WebRTC media IDs when students resume video


## classroom/v1.0.0-rc.0 (2026-12-29)

### Features

- launch regional classrooms with predicted boards and moderated media

- ship mobile Star Skiff with unordered binary deltas and client prediction

- ship Arena transports, desktop clients, room audio and typed service contracts

- generate typed queue APIs and route service lifecycles, HTTP and GraphQL through static Kit pools

- split Notary from Inspector and require tokens at the Socket gateway

- move WASM prediction into clients and shrink game modules with TinyGo
  Expose a typed game loader for browser and Node clients. Build each game with TinyGo and wasm-opt through Dispat and ship the optimized prediction modules.

- split service and game images and route regional rooms over one Socket endpoint
  Move shared runtime code into Go modules. Serve discovery from Inspector, emit a private player.connected event after admission, and prefix room IDs with stable region codes. Update contracts, clients, builds and integration coverage.

- generate static Kit middleware and repository bindings for all three services
  Wire lifecycle hooks, verified client admission, graceful shutdown and regional Redis repositories. Remove core text chat and the Coder WebSocket adapter. Regenerate contracts and update tests and documentation.

- generate typed Kit pubsub clients and coordinate socket rooms globally
  Generate publish and subscribe methods from EventCatalog. Isolate service and socket pools, order room membership changes, and use the default Inspector to replace the oldest connection at the global user limit.

- version message names and use keyed WebSocket tuples
  Replace the public binary stream prefix with JSON text tuples. Split signaling into structured SDP descriptions, ICE candidate batches and a media stop command. Update the catalog, generated bindings, services, clients, examples and contributing rules.

  The previous Socket format is incompatible. Roll out clients and services together.

- stream compact WebRTC state changes and scale regional games on demand
  Document change-only delivery in the specs and EventCatalog. Send per-client patches, recover on request and verify the protocol in Staring Contest.

  Route players through regional Inspectors, coordinate cold starts and retire idle Engine instances. Track independent package RCs and verify GitHub release pages.

- release the regional staring contest and automate package delivery

- split host responsibilities and enforce per-engine session limits
  Run concurrent games through pkg/sessionengine. Keep admission in Inspector and public connections in Socket. Move end-to-end tests to tests/integration and document instance isolation and capacity settings.

- register game sessions and reuse stock Inspector and Socket images
  Move admission, simulation scheduling and transports into the shared host. Export Inspector metadata from the game registration, test with a second session implementation and document the one-file backend.

- add tcpserver and dgrr WebSocket adapters

- split Go adapters and add ordered Pub/Sub delivery
  Give each adapter its own Go module and Dispat package. Separate Node and browser entry points, centralize tasks in Dispat, and pin Node 26.15.1 and Go 1.27.5.

- implement Socket, Inspector and Engine with regional Star Skiff
  Generate typed Go services and client contracts from the three-service EventCatalog. Add the TypeScript SDK, Wasm prediction, regional Compose example, tests and TypeScript build tooling.

### Fixes

- build and release Engine, Inspector and Socket as separate Go modules

### Dependencies

- engine: 1.0.0-rc.4 -> 1.0.0-rc.5
- infra: 1.0.0-rc.3 -> 1.0.0-rc.4
- inspector: 1.0.0-rc.3 -> 1.0.0-rc.4
- notary: 1.0.0-rc.3 -> 1.0.0-rc.4
- pion: 1.0.0-rc.1 -> 1.0.0-rc.2
- session: 1.0.0-rc.2 -> 1.0.0-rc.3
- socket: 1.0.0-rc.4 -> 1.0.0-rc.5
- typescript: 1.0.0-rc.2 -> 1.0.0-rc.3
- wasm: 1.0.0-rc.2 -> 1.0.0-rc.3

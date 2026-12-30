# Changelog

## services/engine/v1.0.0-rc.12 (2026-12-30)

### Fixes

- advertise direct UDP for both native game profiles

### Dependencies

- native: 1.0.0-rc.6 -> 1.0.0-rc.7


## services/engine/v1.0.0-rc.11 (2026-12-30)

### Fixes

- preserve muted intervals when transcoding Opus with video

### Dependencies

- pion: 1.0.0-rc.5 -> 1.0.0-rc.6


## services/engine/v1.0.0-rc.10 (2026-12-30)

### Fixes

- render black frames during camera gaps in transcoded recordings


## services/engine/v1.0.0-rc.9 (2026-12-30)

### Features

- make recording encryption optional for media and history

### Dependencies

- objectstore: 1.0.0-rc.1 -> 1.0.0-rc.2
- notary: 1.0.0-rc.7 -> 1.0.0-rc.8
- inspector: 1.0.0-rc.7 -> 1.0.0-rc.8
- socket: 1.0.0-rc.8 -> 1.0.0-rc.9
- contracts: 1.0.0-rc.4 -> 1.0.0-rc.5
- bus: 1.0.0-rc.5 -> 1.0.0-rc.6
- ports: 1.0.0-rc.4 -> 1.0.0-rc.5
- queue: 1.0.0-rc.4 -> 1.0.0-rc.5
- redisstore: 1.0.0-rc.5 -> 1.0.0-rc.6
- dgrrws: 1.0.0-rc.5 -> 1.0.0-rc.6
- pion: 1.0.0-rc.4 -> 1.0.0-rc.5
- native: 1.0.0-rc.5 -> 1.0.0-rc.6
- tcpserver: 1.0.0-rc.4 -> 1.0.0-rc.5


## services/engine/v1.0.0-rc.8 (2026-12-30)

### Features

- publish ready and failed recording events after media processing

### Dependencies

- objectstore: 1.0.0-rc.0 -> 1.0.0-rc.1
- notary: 1.0.0-rc.6 -> 1.0.0-rc.7
- inspector: 1.0.0-rc.6 -> 1.0.0-rc.7
- socket: 1.0.0-rc.7 -> 1.0.0-rc.8
- contracts: 1.0.0-rc.3 -> 1.0.0-rc.4
- bus: 1.0.0-rc.4 -> 1.0.0-rc.5
- ports: 1.0.0-rc.3 -> 1.0.0-rc.4
- queue: 1.0.0-rc.3 -> 1.0.0-rc.4
- redisstore: 1.0.0-rc.4 -> 1.0.0-rc.5
- dgrrws: 1.0.0-rc.4 -> 1.0.0-rc.5
- pion: 1.0.0-rc.3 -> 1.0.0-rc.4
- native: 1.0.0-rc.4 -> 1.0.0-rc.5
- tcpserver: 1.0.0-rc.3 -> 1.0.0-rc.4


## services/engine/v1.0.0-rc.7 (2026-12-29)

### Features

- queue and encrypt session history with optional FFmpeg transcoding

### Dependencies

- objectstore: 0.0.0 -> 1.0.0-rc.0
- pion: 1.0.0-rc.2 -> 1.0.0-rc.3
- notary: 1.0.0-rc.5 -> 1.0.0-rc.6
- inspector: 1.0.0-rc.5 -> 1.0.0-rc.6
- socket: 1.0.0-rc.6 -> 1.0.0-rc.7
- contracts: 1.0.0-rc.2 -> 1.0.0-rc.3
- bus: 1.0.0-rc.3 -> 1.0.0-rc.4
- ports: 1.0.0-rc.2 -> 1.0.0-rc.3
- queue: 1.0.0-rc.2 -> 1.0.0-rc.3
- redisstore: 1.0.0-rc.3 -> 1.0.0-rc.4
- dgrrws: 1.0.0-rc.3 -> 1.0.0-rc.4
- native: 1.0.0-rc.3 -> 1.0.0-rc.4
- tcpserver: 1.0.0-rc.2 -> 1.0.0-rc.3


## services/engine/v1.0.0-rc.6 (2026-12-29)

### Dependencies

- bus: 1.0.0-rc.2 -> 1.0.0-rc.3
- notary: 1.0.0-rc.4 -> 1.0.0-rc.5
- inspector: 1.0.0-rc.4 -> 1.0.0-rc.5
- socket: 1.0.0-rc.5 -> 1.0.0-rc.6
- dgrrws: 1.0.0-rc.2 -> 1.0.0-rc.3


## services/engine/v1.0.0-rc.5 (2026-12-29)

### Features

- deliver private game events and enforce per-player media rules

### Dependencies

- inspector: 1.0.0-rc.3 -> 1.0.0-rc.4
- notary: 1.0.0-rc.3 -> 1.0.0-rc.4
- pion: 1.0.0-rc.1 -> 1.0.0-rc.2
- ports: 1.0.0-rc.1 -> 1.0.0-rc.2
- session: 1.0.0-rc.2 -> 1.0.0-rc.3
- sessionengine: 1.0.0-rc.2 -> 1.0.0-rc.3
- socket: 1.0.0-rc.4 -> 1.0.0-rc.5
- contracts: 1.0.0-rc.1 -> 1.0.0-rc.2
- bus: 1.0.0-rc.1 -> 1.0.0-rc.2
- queue: 1.0.0-rc.1 -> 1.0.0-rc.2
- redisstore: 1.0.0-rc.2 -> 1.0.0-rc.3
- dgrrws: 1.0.0-rc.1 -> 1.0.0-rc.2
- native: 1.0.0-rc.2 -> 1.0.0-rc.3
- tcpserver: 1.0.0-rc.1 -> 1.0.0-rc.2


## services/engine/v1.0.0-rc.4 (2026-12-29)

### Fixes

- expire inactive seats independently of pings and input retries

- scale adjacent Swarm nodes on sustained CPU or memory pressure

### Dependencies

- gce: 1.0.0-rc.3 -> 1.0.0-rc.4
- inspector: 1.0.0-rc.2 -> 1.0.0-rc.3
- queue: 1.0.0-rc.0 -> 1.0.0-rc.1
- redisstore: 1.0.0-rc.1 -> 1.0.0-rc.2
- session: 1.0.0-rc.1 -> 1.0.0-rc.2
- socket: 1.0.0-rc.3 -> 1.0.0-rc.4
- notary: 1.0.0-rc.2 -> 1.0.0-rc.3
- sessionengine: 1.0.0-rc.1 -> 1.0.0-rc.2


## services/engine/v1.0.0-rc.3 (2026-12-29)

### Fixes

- check the regional target before opening adapters during boot

### Dependencies

- gce: 1.0.0-rc.2 -> 1.0.0-rc.3
- inspector: 1.0.0-rc.1 -> 1.0.0-rc.2
- notary: 1.0.0-rc.1 -> 1.0.0-rc.2
- socket: 1.0.0-rc.2 -> 1.0.0-rc.3


## services/engine/v1.0.0-rc.2 (2026-12-29)

### Dependencies

- gce: 1.0.0-rc.1 -> 1.0.0-rc.2
- inspector: 1.0.0-rc.0 -> 1.0.0-rc.1
- notary: 1.0.0-rc.0 -> 1.0.0-rc.1
- socket: 1.0.0-rc.1 -> 1.0.0-rc.2


## services/engine/v1.0.0-rc.1 (2026-12-29)

### Fixes

- negotiate KCP with native clients on the existing UDP port

### Dependencies

- native: 1.0.0-rc.1 -> 1.0.0-rc.2
- socket: 1.0.0-rc.0 -> 1.0.0-rc.1


## services/engine/v1.0.0-rc.0 (2026-12-29)

### Features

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

- notary: 0.0.0 -> 1.0.0-rc.0
- inspector: 0.0.0 -> 1.0.0-rc.0
- socket: 0.0.0 -> 1.0.0-rc.0
- go-server: 0.0.0 -> 1.0.0-rc.0
- adapter-gce: 1.0.0-rc.0 -> 1.0.0-rc.1
- contracts-go: 1.0.0-rc.0 -> 1.0.0-rc.1
- go-bus: 1.0.0-rc.0 -> 1.0.0-rc.1
- go-ports: 1.0.0-rc.0 -> 1.0.0-rc.1
- go-queue: 0.0.0 -> 1.0.0-rc.0
- adapter-redisstore: 1.0.0-rc.0 -> 1.0.0-rc.1
- adapter-dgrrws: 1.0.0-rc.0 -> 1.0.0-rc.1
- go-session: 1.0.0-rc.0 -> 1.0.0-rc.1
- go-sessionengine: 1.0.0-rc.0 -> 1.0.0-rc.1
- adapter-pion: 1.0.0-rc.0 -> 1.0.0-rc.1
- adapter-native: 1.0.0-rc.0 -> 1.0.0-rc.1
- adapter-tcpserver: 1.0.0-rc.0 -> 1.0.0-rc.1


## engine/v1.0.0-rc.0 (2026-12-27)

### Features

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

### Dependencies

- contracts-go: 0.0.0 -> 1.0.0-rc.0
- go-bus: 0.0.0 -> 1.0.0-rc.0
- go-ports: 0.0.0 -> 1.0.0-rc.0
- adapter-kafka: 0.0.0 -> 1.0.0-rc.0
- adapter-gcpubsub: 0.0.0 -> 1.0.0-rc.0
- adapter-redisstore: 0.0.0 -> 1.0.0-rc.0
- adapter-ws: 0.0.0 -> 1.0.0-rc.0
- adapter-dgrrws: 0.0.0 -> 1.0.0-rc.0
- go-session: 0.0.0 -> 1.0.0-rc.0
- go-sessionengine: 0.0.0 -> 1.0.0-rc.0
- adapter-pion: 0.0.0 -> 1.0.0-rc.0
- adapter-native: 0.0.0 -> 1.0.0-rc.0
- adapter-tcpserver: 0.0.0 -> 1.0.0-rc.0

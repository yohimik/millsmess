# Changelog

## star-skiff/v1.0.0-rc.0 (2026-12-27)

### Features

- release the regional staring contest and automate package delivery

- consolidate the game and guest demo into one Vite project
  Bundle both TypeScript entries with the browser SDK, serve the compiled Wasm module, and verify frontend assets on both regional shards.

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

- engine: 0.0.0 -> 1.0.0-rc.0
- inspector: 0.0.0 -> 1.0.0-rc.0
- socket: 0.0.0 -> 1.0.0-rc.0
- go-session: 0.0.0 -> 1.0.0-rc.0
- adapter-pion: 0.0.0 -> 1.0.0-rc.0
- typescript-client: 0.0.0 -> 1.0.0-rc.0
- wasm-engine: 0.0.0 -> 1.0.0-rc.0

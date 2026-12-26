# Wasm session engine

The `wasm-engine` Dispat package builds the browser [session runner](src/index.ts) and the portable [Star Skiff session](../../examples/arena/game/wasm/main.go). The browser client re-exports the runner. The game supplies its own compiled rules.

Run `dispat run build --package wasm-engine --since all` or `pnpm build:wasm` from the repository root. The [TinyGo build](build.ts) compiles the game in a pinned, network-disabled container. It checks the module imports and runs a movement step before replacing [skiff.wasm](../../examples/arena/web/skiff.wasm).

Use `dispat run tests --package wasm-engine --since all` to check the JS artifacts, test prediction and replay 600 ticks against the native server. The game uses one prediction step per tick and reconciles unacknowledged input against the authoritative snapshot.

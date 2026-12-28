# Client WebAssembly support

Each game ships one portable prediction module. Each client SDK supplies its own wrapper for that module. The [TypeScript client](../typescript/README.md) exposes the [browser and Node wrapper](src/index.ts) as `loadGameWasm`. The [Go session runner](../../pkg/sessionengine) drives the authoritative session inside Engine.

## Build the modules

Run these commands from the repository root with Docker available.

```sh
dispat run wasm --package star-skiff,staring-contest --since all
dispat run tests --package wasm-engine,typescript-client,star-skiff,staring-contest --since all
```

The [build script](build.ts) accepts a Go package, output path and required export names from each game's Dispat entry. The pinned TinyGo image runs without network access. TinyGo uses `-target=wasm-unknown -opt=z -panic=trap -no-debug -scheduler=none`. Its bundled `wasm-opt` runs size optimization to convergence and strips metadata. The script checks imports, required functions and initialization before replacing the output. A custom `TINYGO_IMAGE` must include `/tinygo/bin/wasm-opt`.

## SDK wrapper contract

Create a private instance for each local session. The sample modules are standalone and accept no host imports. Check the game exports and call `_initialize` once before the first prediction. Pass packed values as 32-bit integers. Release the instance on session end or trap. Authoritative updates from Engine determine how the game reconciles predictions.

| Game | Module | Functions |
| --- | --- | --- |
| Star Skiff | [skiff.wasm](../../examples/arena/public/skiff.wasm) | `step(x, y, tx, ty)` returns packed XY. `star(index)` and `hit(x, y, sx, sy)` support deterministic replay. |
| Staring Contest | [blink.wasm](../../examples/staring-contest/public/blink.wasm) | `classify(eyes)` returns an observation. `predict(state, tick, observation)` returns packed verification progress. |

The browser and Node entry points share one implementation. Future C and Godot wrappers can use a runtime supported by their platform and consume the same game binaries. The engine protocol and SDK transport stay outside the prediction module.

<img src="eventcatalog/public/logo.svg" alt="Mills Mess" width="96" align="right" />

# Mills Mess Engine

This repository contains the [draft specification](specs/mme/README.md), [EventCatalog documentation](eventcatalog/domains/MME/index.mdx) and generated wire types. The catalog covers guest play with Socket, Inspector and Engine. The [Go service packages](services/README.md) use Kit and generated subscribers. [Star Skiff](examples/arena/README.md) runs all three in Docker or in one local process.

| Service | Responsibility |
| --- | --- |
| [Socket](eventcatalog/content/Socket.md) | Accept token-only WebSocket connections and REST calls, relay room updates and carry gateway traffic. |
| [Inspector](eventcatalog/content/Inspector.md) | Sign and verify guest tokens, check access and place sessions. |
| [Engine](eventcatalog/content/Engine.md) | Run the simulation, attach players, route media, record when enabled and move growing sessions. |

Only [Profiles](specs/mme/profiles.graphql) registers guests and members. The [full credential flows](specs/mme/SPEC.md#47-credential-issuance) show how Profiles obtains signed tokens from Inspector.

When Profiles is absent or unreachable, request [temporary guest access](eventcatalog/flows/GuestToken/index.mdx) from [Inspector](eventcatalog/contracts/inspector.graphql) without registration. Use the returned token to [connect to Socket](eventcatalog/flows/VerifyConnection/index.mdx). The [three-service diagrams](eventcatalog/domains/MME/index.mdx#sequence-diagrams) cover guest access, admission, gameplay and recovery. Engine can upload [recording files](eventcatalog/containers/RecordingObjects/index.mdx) to object storage. The optional [Statistics service](specs/mme/SPEC.md#16-statistics-service) owns the match history database and can use ClickHouse.

HTTP calls appear as queries, including writes. The [DeleteAccount flow](eventcatalog/flows/AccountDeletion/index.mdx) shows how Inspector removes the verified guest’s data and closes active connections.

## Play Star Skiff

Each game owns its Compose project. To launch the [Star Skiff stack](examples/arena/compose.yaml) with two regional Socket and Engine pairs, shared Inspector, Redis and Kafka, run

```sh
cd examples/arena
docker compose up --build -d --wait
node smoke.ts
```

Open [US](http://127.0.0.1:8080/) or [EU](http://127.0.0.1:8081/). Both shards run locally. [The small web demo](http://127.0.0.1:8080/demo) uses the same [TypeScript client](clients/typescript/README.md) as the game. Stop this stack with `docker compose down` from the same directory.

For opt-in video chat, run `go run ./examples/arena -listen 127.0.0.1:8090 -engines 2 -video` from the repository root and open [the single-process game](http://127.0.0.1:8090). See [implementation status](services/README.md) for what works today.

## Run EventCatalog

Use [Node 24.18.0](.nvmrc), pnpm 11.15.0 and Go 1.26 or newer. The workspace pins EventCatalog 5.25.0. Run these commands from the repository root.

```sh
pnpm install --frozen-lockfile
pnpm dev
```

Open the address printed by EventCatalog and select **Mills Mess Engine** under **Domains**. To build the static catalog in `eventcatalog/dist`, run `pnpm build` and then `pnpm preview`.

## TypeScript scripts

Node 24 runs the TypeScript scripts directly. Run `pnpm typecheck` to check the generators, build tools, browser examples and tests in strict mode. The [game](examples/arena/browser/game.ts) and [guest demo](examples/arena/browser/demo.ts) compile with `pnpm build:web`. Run `pnpm check` to detect stale generated files.

Edit the TypeScript sources for scripts and the [EventCatalog configuration](eventcatalog/eventcatalog.config.ts). The JavaScript files are generated for browsers, EventCatalog and package consumers.

## Build and test with Dispat

[dispat.yaml](dispat.yaml) defines one fixed release group for all 12 packages. The first target is `1.0.0-rc.0`. The catalog wire version stays `1.0.0`. The `0.0.0` initials describe the state before any releases. Dispat reads the RC channel from the `chore(*)%rc` intent in Git history. Changing initials alone does not select a channel.

Install the CLI used by CI with `go install github.com/yohimik/dispat/services/dispat@v1.11.0-rc.19`. Make sure the Go bin directory is on your PATH. From the repository root, after installing the pnpm workspace, run

```sh
dispat compute --check
dispat status --strict
dispat run tests --since all
dispat run build --since all
```

Local commands use pretty logs. The [CI workflow](.github/workflows/catalog.yml) requests JSON explicitly. The full build uses Docker for TinyGo and the game images. The release guard keeps publication disabled.

| Dispat packages | Responsibility |
| --- | --- |
| `eventcatalog` | Validate the model and build the documentation site |
| `generator-go`, `generator-js`, `generator-services` | Generate [Go contracts](pkg/contracts), [JS contracts](eventcatalog/generated/js) and [concrete service bindings](eventcatalog/generators/services) |
| `contracts-js`, `typescript-client` | Validate the JS wire package and build the [browser SDK](clients/typescript) |
| `wasm-engine` | Compile the [session runner](engine/wasm) and game module and compare 600 ticks with the native game |
| `go-libraries` | Build and test shared [Go packages](pkg) including the generated Kit bus |
| `engine`, `inspector`, `socket` | Build and test the three [service packages](services) |
| `star-skiff` | Test the integrated game and build its three Docker images |

To refresh the catalog and its three generators, use `dispat run generate --since all`. Add `--package generator-services` to refresh only the bus and service subscribers. `pnpm generate` also rebuilds the TypeScript artifacts. `pnpm check` verifies generated outputs without changing them. See the [contributor guide](eventcatalog/README.md) for individual generator commands.

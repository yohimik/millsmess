<img src="eventcatalog/public/logo.svg" alt="Mills Mess" width="96" align="right" />

# Mills Mess Engine

[![Combined coverage](https://img.shields.io/badge/coverage-96.74%25-brightgreen)](services/README.md#test-and-measure-coverage)

This repository contains the [draft specification](specs/mme/README.md), [EventCatalog documentation](eventcatalog/domains/MME/index.mdx) and generated wire types. The catalog covers guest play with Notary, Socket, Inspector and Engine. The [Go service packages](services/README.md) use Kit and generated subscribers. [Star Skiff](examples/arena/README.md) runs all four services in Docker or in one local process.

| Service | Responsibility |
| --- | --- |
| [Notary](eventcatalog/content/Notary.md) | Publish regions and one default, register users with Profiles, issue and verify credentials, enforce global connection limits. |
| [Socket](eventcatalog/content/Socket.md) | Accept token-only WebSocket connections, relay room updates and carry gateway traffic. |
| [Inspector](eventcatalog/content/Inspector.md) | Control rooms, permissions, placement and growing-room moves. |
| [Engine](eventcatalog/content/Engine.md) | Run the simulation, attach players, route media, record when enabled and move growing sessions. |

[Notary](specs/mme/notary.graphql) handles registration and sign-in. Optional Profiles supplies durable identity storage. See the [credential flows](specs/mme/SPEC.md#47-credential-issuance).

When Profiles is absent or unreachable, request [temporary guest access](eventcatalog/flows/GuestToken/index.mdx) from [Notary](eventcatalog/contracts/notary.graphql) without registration. Use the returned token to [connect to Socket](eventcatalog/flows/VerifyConnection/index.mdx). The [four-service diagrams](eventcatalog/domains/MME/index.mdx#sequence-diagrams) cover guest access, admission, gameplay and recovery. Engine can upload [recording files](eventcatalog/containers/RecordingObjects/index.mdx) to object storage. The optional [Statistics service](specs/mme/SPEC.md#16-statistics-service) owns the match history database and can use ClickHouse.

HTTP calls appear as queries, including writes. The [DeleteAccount flow](eventcatalog/flows/AccountDeletion/index.mdx) shows how Notary removes the verified guest’s data and closes active connections.

## Setup

Use [Node 26.15.1 LTS](.nvmrc), pnpm 11.15.0, [Go 1.27.5](go.mod) and Docker Compose. Install the same Dispat CLI as CI with `go install github.com/yohimik/dispat/services/dispat@v1.11.0-rc.19` and add the Go bin directory to your PATH.

Run `dispat run deps --since all` from the repository root. [Dispat](dispat.yaml) orchestrates the workspace. Its tasks call individual pnpm scripts, Go commands and Docker Compose.

## Build a game

Implement [session.Session](pkg/session/session.go) and register a profile and factory with [Engine](services/engine/server.go). The [Star Skiff backend](examples/arena/main.go) does both in one file. Notary manages guest access. Inspector manages rooms and placement. Socket handles the public connection. Engine runs each game through [the session runner](pkg/sessionengine). Only the Engine image links game code. Inspector reads the exported profile and Vite serves the browser files.

## Play Star Skiff

[Open Arena](https://arena.millsmess.dev/), [download the desktop clients](https://github.com/yohimik/millsmess/releases/tag/star-skiff/v1.0.0-rc.7) or [build the native terminal client](examples/arena/README.md#desktop). Choose the US or Europe and compare transport ping in your room. Browser voice starts muted.

Each game has an independent Dockerfile and Compose project. Compose builds just the game. Star Skiff and Staring Contest pull the stock Notary, Inspector and Socket images from Artifact Registry. Classroom uses local Inspector and Socket images for open rooms until compatible versions are published. Authenticate Docker for `us-central1-docker.pkg.dev` with access to the millsmess project.

All examples discover Socket endpoints with [`listRegions` and `regionSocket`](clients/typescript/src/index.ts). New connections use Notary’s default unless the player selects another region or follows an invitation. The two-digit room prefix takes precedence.

For **unpublished candidates**, run the following first in the same terminal. This uses local images for any game.

```sh
dispat run build --package notary,inspector,socket --since all
export MME_NOTARY_IMAGE=millsmess/notary:local
export MME_INSPECTOR_IMAGE=millsmess/inspector:local
export MME_SOCKET_IMAGE=millsmess/socket:local
```

To launch the [Star Skiff stack](examples/arena/compose.yaml) with a Socket, Inspector, Engine and Redis in each region and one shared Notary and Kafka broker, run

```sh
dispat run build --package arena --since all
dispat run start --package arena --since all
dispat run smoke --package arena --since all
dispat run frontend --package arena --since all
```

Open [US](http://127.0.0.1:5173/) or [EU](http://127.0.0.1:5173/?region=eu). Both shards run locally. [The small web demo](http://127.0.0.1:5173/demo.html) uses the same [TypeScript client](clients/typescript/README.md) as the game. Stop this stack with `dispat run stop --package arena --since all` from the same directory.

The [queue setup](examples/arena/README.md#google-cloud-pubsub) also supports Google Cloud Pub/Sub. See the [Go adapters](pkg/README.md) for the service interfaces.

For opt-in video chat, run `dispat run video --since all` from the repository root and open [the single-process game](http://127.0.0.1:8090). See [implementation status](services/README.md) for what works today.

## Run an online classroom

[Open the live classroom](https://classroom.millsmess.dev/) or run `dispat run play --package classroom --since all` and open [Chalkroom](http://127.0.0.1:8092/). Enter a name, choose US or Europe, create the room and open the copied invitation in another tab to join as a student. The [Classroom example](examples/classroom/README.md) shows how to send private events to one player or a whole team, page video and enforce teacher controls. [Record a lesson](examples/classroom/README.md#record-a-lesson) with encrypted media and session history on disk or in Google Cloud Storage.

## Play the staring contest

[Join the live game](https://staring-contest.millsmess.dev/) or [run it locally](examples/staring-contest/README.md). Select the same region on two devices. The game uses local MediaPipe detection, a shared Go and WebAssembly predictor and a Pion relay for video, audio and eye measurements. Recording is disabled.

## Build client prediction modules

Run `dispat run wasm --since all` to compile both game modules with TinyGo and its bundled optimizer. Each game owns its exported functions and ships one portable binary. The [TypeScript client](clients/typescript/README.md#client-prediction) loads the module in browsers and Node. See the [wrapper contract](clients/wasm/README.md) for additional client platforms.

## Run EventCatalog

Start EventCatalog 5.25.0 from the repository root.

```sh
dispat run dev --since all
```

Open the address printed by EventCatalog and select **Mills Mess Engine** under **Domains**. To build the static catalog in `eventcatalog/dist`, run `dispat run build --package eventcatalog --since all` and then `dispat run preview --since all`.

## TypeScript scripts

Node 26 runs the TypeScript scripts directly. Run `dispat run typecheck --since all` to check the generators, build tools, browser examples and tests in strict mode. [Star Skiff](examples/arena) is one Vite project with TypeScript entries for [the game](examples/arena/game.ts) and [the guest demo](examples/arena/demo.ts). With the stack running, use `dispat run frontend --package arena --since all` for [local development](examples/arena/README.md#vite-frontend). Build both pages with `dispat run generate --package arena --since all`. Run `dispat run check --since all` to detect stale generated files.

Edit the TypeScript sources for scripts and the [EventCatalog configuration](eventcatalog/eventcatalog.config.ts). The JavaScript files are generated for browsers, EventCatalog and package consumers.

## Build and test with Dispat

See [Contributing](CONTRIBUTING.md) for module isolation and test conventions. Run `dispat run integration --since all` for the [cross-service suite](tests/integration).

[dispat.yaml](dispat.yaml) puts all packages, including the specification and infrastructure, in one `fixedMajorMinor` group. Major and minor releases move the group together. Packages have independent RC counters and can ship independent patches and each gets a GitHub release under its own tag. The catalog wire version stays `1.0.0`. The `0.0.0` initials describe the state before any releases. Dispat reads the RC channel from the `chore(*)%rc` intent in Git history. Changing initials alone does not select a channel.

The [root config](dispat.yaml) registers six spaces and four standalone packages. Each space keeps its shared scripts and release rules in its own `dispat.yaml`. Each package documents its dependencies and any overrides in the same file beside its code. Use `--space services` for the four services and `--package services` for their generator. Folder names select packages. Staring Contest uses `staring-contest/v{version}` from the 1.0.0-rc.1 baseline. Existing bare tags still point to the earlier releases.

Run these commands from the repository root. The preparation step uses jq to create a local Go overlay so the workspace can build against modules whose release tags do not exist yet. Regenerate it after changing module dependencies.

```sh
dispat run deps --since all
export GOFLAGS="-overlay=$PWD/.dispat/workspace/overlay.json"
dispat compute --check
dispat status --strict
dispat run tests --since all
dispat run build --since all
```

Run `dispat run test:coverage --since all` to refresh the [combined coverage badge](services/README.md#test-and-measure-coverage). It counts covered Go statements and TypeScript lines across the measured packages.

Local commands use pretty logs. The [CI workflow](.github/workflows/catalog.yml) runs [parallel checks](.github/workflows/verify.yml) for packages selected by `HEAD~1` and their consumers with JSON logs. Unit, integration, coverage, both games, build and Terraform checks run on separate workers. Docker builds the game images and TinyGo modules.

The manual [Release workflow](.github/workflows/release.yml) checks the Dispat plan on main. An empty plan skips every later job. Otherwise the same checks run with `--since all`. One job releases the tested revision with `dispat release`, tags the Go modules under their import paths, publishes separate GitHub prereleases and deploys [both games](infra/README.md). The job runs `dispat exec verify-releases` and fails if any package tag created since the tested commit lacks a published GitHub release. The JavaScript packages use exact versions and ship as release archives. They remain private on npm.

Each package writes its changelog and pushes its own tagged commit before dependents build. Go modules run `go mod tidy` during `syncLock` and test with the workspace disabled so missing tags fail the release. The final commit updates shared files such as the root Go pins and pnpm lockfile.

| Dispat packages | Responsibility |
| --- | --- |
| `eventcatalog` | Validate the model and build the documentation site |
| `go`, `javascript`, `services` | Generate [Go contracts](pkg/contracts), [JS contracts](eventcatalog/generated/js) and [concrete service bindings](eventcatalog/generators/services) |
| `contracts-js`, `typescript` | Validate the JS wire package and build the [Node and browser SDK](clients/typescript) |
| `wasm` | Build the [client WebAssembly wrapper](clients/wasm) for browser and Node prediction |
| `contracts` | Build and test the [Go wire types and schema](pkg/contracts) |
| `bus` | Build and test the generated [in-process Kit dispatcher](pkg/bus) |
| `ports` | Compile the [service and adapter interfaces](pkg/ports) |
| `queue`, `regions`, `server` | Select queue adapters, resolve regional endpoints and run HTTP listeners |
| `--space adapters` | Build and test each of the eleven [adapter modules](pkg/README.md#go-adapters) independently |
| `specs` | Validate and version the [specification](specs/mme) |
| `engine`, `notary`, `inspector`, `socket` | Build and test the four [service packages](services) |
| `session` | Define the [session interface and game profile](pkg/session) |
| `sessionengine` | Drive [one game session](pkg/sessionengine/runner.go) through its callbacks and return each committed snapshot |
| `staring-contest` | Build and test the [staring contest](examples/staring-contest) and blink predictor |
| `infra` | Plan and deploy the [Google Cloud sample](infra) |
| `classroom` | Test the [online classroom](examples/classroom), team events and private whiteboards |
| `arena` | Test the integrated game, export the profile and build the game Engine image |

To refresh the catalog and its three generators, use `dispat run generate --since all`. Add `--package services` to refresh only the bus, message clients and service bindings. Full generation also rebuilds the TypeScript artifacts. `dispat run check --since all` verifies generated outputs without changing them. See the [contributor guide](eventcatalog/README.md) for individual generator commands.

# Go services

The packages use [Kit](https://github.com/yohimik/kit) service lifecycles and private pub/sub pools. Each instance has its own subscriptions and cancellation context. The `bus` package is a library linked into Socket, Inspector and Engine. It dispatches callbacks inside one process. It has no listener, image or database. Each production image links one service. The [development build](engine/local.go) links all three for in-process play.

All public message methods use concrete Go types. For example, `ConnectTopic.Publish` takes a `*contracts.Connect`. The generator emits the decoder, topic, subscription callback and route registration for each inbound message. No type parameters are needed.

## Register a game

Implement [session.Session](../pkg/session/session.go) and pass a profile and a factory to [engine.Register](engine/server.go). The entry point calls `engine.Main` with that registration. See [Star Skiff](../examples/arena/main.go) for a complete example. A factory must return a fresh object on every call. Engine creates and initializes it once on allocation, verifies the ticket before joining a seat, and retains the instance during local worker migration.

[Inspector](inspector/cmd/inspector/main.go) and [Socket](socket/cmd/socket/main.go) have independent stock commands and [image targets](Dockerfile). Inspector reads a generated profile at startup. Socket serves static files from `WEB_DIR`. The `/demo` route serves `demo.html` in that directory unless `DEMO_PAGE` overrides it. The Engine target builds the main package selected by `GAME_DIR`. Both stock binaries are independent of game code.

[Staring Contest](../examples/staring-contest) opts into public two-seat pairing with `matchPairs`. Game profiles default to binary. Engine sends changes from a fixed-width game view over ordered WebRTC and accepts a one-byte snapshot request. The separate unordered channel carries inputs. Star Skiff opts into `simulationEncoding` set to `json` for its WebSocket demo. Inspector can load an exported profile from `MILLSMESS_PROFILE` when a mounted file is unavailable. A configured regional VM starts on authenticated demand. Rooms return `engine-starting` until the private occupancy probe succeeds. The game retries on the existing connection.

Each regional Socket and Inspector reads `REGION` and the same JSON `REGION_DIRECTORY`. The [Compose example](../examples/staring-contest/compose.yaml) configures the public Socket addresses, private Inspector addresses, revision and default. The default regional Inspector also serves central discovery. Socket serves the public projection at `GET /regions` and sends placement to its own region. Only Inspectors receive the shared 32-byte hex `AUTH_SIGNING_KEY`. The checked-in key is for local development only.

## Embed a service

Use each service’s `NewServer` constructor with its own context and configuration. The returned server implements `http.Handler`. Call `Close` when that instance stops. The command entry points read environment variables and install signal handlers. Embedding applications can construct the configuration directly. See the [two-region integration test](../tests/integration/cluster_test.go).

Engine owns the [worker pool](engine/pool.go), [tick scheduling](engine/simulation.go), [attachment streams](engine/stream.go) and [WebRTC relay](engine/media.go). It creates one [session runner](../pkg/sessionengine/runner.go) per allocation. The runner applies input in roster order, calls the game’s tick and commit callbacks and returns the snapshot. Engine encodes and sends that snapshot to connected players.

Set `engine.Config.MaxSessions` in an embedding application or `MILLSMESS_ENGINE_MAX_SESSIONS` in the image. Each worker accepts up to that many concurrent sessions, subject to the capacity class and remaining resource budgets. A slow room can have only one tick in flight. Other rooms keep ticking.

## Generate and extend a service

Use Node 26.15.1 LTS, pnpm 11.15 and Go 1.27.5. From the repository root run `dispat run deps --since all` and `dispat run generate --since all`. The [service generator](../eventcatalog/generators/services/index.ts) reads the inbound hops in the [catalog model](../eventcatalog/contracts/core.ts). It writes `services/<name>/service_gen.go` and [pkg/bus/bus_gen.go](../pkg/bus/bus_gen.go). Edit the [bus template](../eventcatalog/generators/services/bus.go.tmpl) to change shared dispatch behavior. Use `dispat run generate --package generator-services --since all` to refresh those files alone. Run `dispat run check --since all` to detect drift.

Embed the generated `EmptyHandlers` in a separate Go file. Override the operations your application supports. This example demonstrates a typed subscriber for an internal consumer.

```go
package app

import (
    "context"

    c "github.com/yohimik/millsmess/pkg/contracts"
    "github.com/yohimik/millsmess/services/engine"
)

type simulation struct {
    engine.EmptyHandlers
    apply func(context.Context, *c.InputFrame) error
}

func (s *simulation) InputFrame(ctx context.Context, frame *c.InputFrame) error {
    return s.apply(ctx, frame)
}

func start(ctx context.Context, apply func(context.Context, *c.InputFrame) error) (*engine.Service, error) {
    return engine.New(ctx, &simulation{apply: apply})
}
```

- Call `defer svc.Stop()` after successful construction. Passing `nil` for the handlers installs empty callbacks.
- Use `svc.Receive(ctx, "client", "Simulation", raw)` for a frame from an authenticated client. The listener supplies the trusted sender and channel. The receiver checks the route and embedded JSON Schema before decoding. The application still checks credentials, permissions and session state. Allowlist implemented operations at public endpoints because empty handlers return success.
- For trusted in-process messages use `svc.InputFrame.Publish(ctx, frame)`. Publication runs subscribers synchronously and skips wire validation. `unsubscribe := svc.InputFrame.Subscribe(handler)` attaches another typed handler. Call `unsubscribe()` when finished.
- Inspector uses concrete methods such as `svc.VerifyToken.Call(ctx, req)` and `ReplyVerifyToken(ctx, principal)` for a single inline result. See the [guest handlers](inspector/guest.go).

## Adapter boundaries

Implement the [Go interfaces](../pkg/ports) and select drivers at startup. Each service wires its own transports. The generated Kit dispatcher remains in process.

- Inspector publishes typed [Engine commands](inspector/commands.go) through a publisher and waits for placement through a separate confirmation interface. The GraphQL adapter calls Inspector for guest access.
- [Engine](engine/inbox.go) checks the trusted inbox route and catalog schema. Permanent rejections complete delivery. Storage errors request redelivery. A native listener accepts a frame handler and the Engine lifetime context.
- Socket accepts a stream upgrader. The proxy uses a placement client and a private stream dialer. Session code sees only stream IDs and payloads.

## Implementation status

| Package | Working paths |
| --- | --- |
| [Inspector](inspector/guest.go) | Temporary guest GraphQL issuance, throttling, signing, private token verification, rooms and placement. A zero key generates a new process key. |
| [Socket](socket/gateway.go) | Same-origin WebSocket upgrade, protocol selection and bounded JSON text tuples. The example requires a token before room controls. |
| [Engine](engine/native.go) | Opt-in TCP records with gnet or tcpserver, plus UDP datagrams with gnet. See [transport selection](../pkg/README.md#transport-selection). Engine manages worker capacity and migration, verifies attachment tickets, schedules the simulation and routes media. |

The default handlers for other catalog operations are scaffolding. The Compose example uses Kafka or Google Cloud Pub/Sub for placement and membership and one isolated Redis per region for temporary Engine handoffs. Only Engine requires `REDIS_ADDR`. Inspector uses `ENGINE_HTTP_US` and `ENGINE_HTTP_EU` for private `GET /{region}/capacity` and `POST /{region}/placements/{message}` requests. Only a confirmed placement permits admission. Socket reaches the regional Engine through `ENGINE_URL`. REST, durable recovery, recording uploads and optional services remain outside this implementation. TCP and UDP are framing adapters. Keep them private until a secure transport and admission layer is configured. The game opens neither native listener.

## Test and measure coverage

The [integration suite](../tests/integration) checks each adapter against the shared interfaces at compile time and exercises the generated bus across the three services.

Run `dispat run tests --since all` from the root with local networking available. It checks generated files, tests the generator against a temporary directory, and runs the Go tests under the race detector. Integration tests use ephemeral ports for GraphQL, WebSocket, TCP, UDP and WebRTC. The media test sends synthetic packets and checks delivery and keyframe feedback without hardware.

CI requires at least 95% lines, branches and functions in the service generator, plus 95% Go statement coverage **in each package** under `pkg/`, `internal/`, `services/` and `examples/`. The final table merges hits from every test binary by source block. Go's earlier per-binary percentages use the combined package set as their denominator. Browser assets and JS wire declarations are outside the Go metric. The same suite verifies the client, contract types and Wasm runner. The client also has 95% thresholds on lines, functions and branches.

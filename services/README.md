# Go services

The packages use [Kit](https://github.com/yohimik/kit) service lifecycles and private pub/sub pools. Each instance has its own subscriptions and cancellation context. The `bus` package is a library linked into Notary, Socket, Inspector and Engine. It dispatches callbacks inside one process. It has no listener, image or database. Each production image links one service. The [development build](engine/local.go) links all four for in-process play.

Engine, Notary, Inspector and Socket each have their own `go.mod` and `go.sum`. Release tags follow the module directory, for example `services/engine/v1.0.0-rc.0`. After [preparing the workspace](../README.md#build-and-test-with-dispat), run `go test github.com/yohimik/millsmess/services/...` from the repository root to test all four modules. The relative pattern `./services/...` stops at their module boundaries.

All public message methods use concrete Go types. For example, `ConnectTopic.Publish` takes a `*contracts.Connect`. The generator emits the decoder, topic, subscription callback and route registration for each inbound message. No type parameters are needed.

## Environment configuration

Service startup uses Kit’s `config.EnvBinding` to read the declared variables for each instance. The field names in `config.Fields` map to uppercase environment variables. An absent variable keeps its default. An explicitly empty connection or session limit fails validation. Both limits use decimal notation, so `08` means eight. Explicit Notary options take precedence over environment values.

## Send a Socket notice

Notary limits active connections for each verified user across all regions combined. Configure `MILLSMESS_NOTARY_CONNECTIONS_PER_PRINCIPAL` in the images or pass `notary.WithConnectionsPerPrincipal(n)` to the embedded Notary. The default is 2 and the supported range is 1–16. Each new connection at capacity displaces the oldest. Each Socket opens one private admission stream to Notary through `PlayerConnects`. A `PlayerDisconnects` event or a lost stream closes that specific connection. Keep a single active default admission authority.

Set `socket.Config.OnConnect` to receive the service and its authenticated socket. The callback runs synchronously after both automatic memberships are ready. Keep it short. Each socket and room implements the generated `socket.Target` interface and owns its own Kit event pool. `socket.TriggerEvents()` lists the available event names.

```go
func drain(ctx context.Context, target socket.Target, deadline contracts.Timestamp) error {
    return target.TriggerSocketDraining(ctx, contracts.SocketDrainingData{Deadline: deadline})
}
```

Pass the socket itself, `svc.ByID(sock.ID())` for one connection, or `svc.ByUserID(sock.UserID())` for every local connection of that verified player. The service generator builds the event constructors from Socket’s outbound control routes. Connection tickets and credential expiry notices require an individual connection. Check the recipient’s room membership before sending a room projection.

Use `room := svc.Room(id)` for a custom delivery group. `room.Join(sock)` and `room.Leave(sock)` return true only when membership changes. Each room uses a bounded Vyukov-style ring to order changes and take a snapshot for each trigger. Callbacks and writes run outside the ring. Leaving and rejoining during a broadcast cannot add the new membership to that broadcast.

Attach a typed handler with `off := target.OnSocketDraining(handler)`. Call `off()` to unsubscribe. A room handler runs once per broadcast, then each member’s own handlers run before its write. A handler error stops delivery on that target. The room still attempts the remaining members after a member failure. Concurrent triggers may invoke the same handler concurrently.

Disconnect removes the socket from every local group. Release retained socket references when `sock.Done()` closes. A player’s other connections remain subscribed. These selectors have no effect on game membership or Engine traffic.

## Register a game

Implement [session.Session](../pkg/session/session.go) and pass a profile and a factory to [engine.Register](engine/server.go). The entry point calls `engine.Main` with that registration. See [Star Skiff](../examples/arena/main.go) for a complete example. A factory must return a fresh object on every call. Engine creates and initializes it once on allocation, verifies the ticket before joining a seat, and retains the instance during local worker migration.

Each service owns its Dockerfile. [Notary](notary/Dockerfile) runs independently of the game, broker and Engine. [Inspector](inspector/Dockerfile) reads the generated game profile at startup. [Socket](socket/Dockerfile) exposes only the exact WebSocket upgrade route `WS_PATH`, default `/`. A browser can time an uncached `HEAD` on that same path without establishing a player connection. The health check probes the WebSocket upgrade and closes before authentication. [Engine](engine/Dockerfile) accepts a `GAME_DIR` build argument for a registered game. [Star Skiff](../examples/arena/Dockerfile) and [Staring Contest](../examples/staring-contest/Dockerfile) each own a self-contained game build and Compose project.

After successful token verification and admission, Socket sends only the newly connected client `["v1:player.connected",{"region":"us","player":{"playerId":"guest1","connectionId":"c1"}}]`. New room IDs start with `00` for US or `01` for Europe, immediately followed by eight uppercase Base32 characters.

[Classroom](../examples/classroom) sets `maxPlayers` to zero in its game profile and room. Inspector and Engine check positive limits independently. An open session grows with actual participants and sends only the attaching seat in AttachAck. Games implementing [session.Channels](../pkg/session/session.go) resolve teams on the server and use `PrivateEvents.Player` for one player or `PrivateEvents.Team` for current teammates. Both support ordered and unordered WebRTC. The Engine media relay checks the current session policy on every forwarded packet.

[Staring Contest](../examples/staring-contest) opts into public two-seat pairing with `matchPairs`. Game profiles default to binary. Engine sends changes from a fixed-width game view over ordered WebRTC and accepts a one-byte snapshot request. The separate unordered channel carries inputs. Star Skiff opts into `simulationEncoding` set to `json` for its WebSocket demo. Inspector can load an exported profile from `MILLSMESS_PROFILE` when a mounted file is unavailable. A configured regional VM starts on authenticated demand. Rooms return `engine-starting` until the private occupancy probe succeeds. The game retries on the existing connection.

Only Notary reads `AUTH_SIGNING_KEY` and `REGION_DIRECTORY`. The [Compose example](../examples/staring-contest/compose.yaml) configures the public Socket addresses, a positive revision and exactly one default. Notary exposes `GET /regions` and `POST /graphql`. Supply `notary.WithProfiles(repository)` to enable registration, sign-in, member access and renewal through [ports.Profiles](../pkg/ports/profiles.go). The examples issue temporary guest tokens without creating accounts.

Each Socket requires `NOTARY_URL`, regional `INSPECTOR_URL` and `ENGINE_URL`. Only Connect with an access token can open the gateway. Socket verifies the token through Notary, sends Inspector the verified ID and expiry, then obtains the global admission stream from Notary. The private calls must stay on trusted networks or use authenticated service identities. Compose uses a development signing key and binds its local Notary port to loopback.

## Embed a service

Use each service’s `NewServer` constructor with its own context and configuration. Call `Serve(ctx, listener)` to run the fasthttp server. The same routes implement `http.Handler` for embedding. WebSocket upgrades preserve buffered frames. Register one-way streams such as Notary’s admission watch with `HandleStream` so disconnects cancel their request context. Call `Close` when that instance stops. The command entry points read environment variables and install signal handlers. Embedding applications can construct the configuration directly. See the [two-region integration test](../tests/integration/cluster_test.go).

Engine owns the [worker pool](engine/pool.go), [tick scheduling](engine/simulation.go), [attachment streams](engine/stream.go) and [WebRTC relay](engine/media.go). It creates one [session runner](../pkg/sessionengine/runner.go) per allocation. The runner applies input in roster order, calls the game’s tick and commit callbacks and returns the snapshot. Engine encodes and sends that snapshot to connected players.

Set `engine.Config.MaxSessions` in an embedding application or `MILLSMESS_ENGINE_MAX_SESSIONS` in the image. Each worker accepts up to that many concurrent sessions, subject to the capacity class and remaining resource budgets. A slow room can have only one tick in flight. Other rooms keep ticking.

## Generate and extend a service

Use Node 26.15.1 LTS, pnpm 11.15 and Go 1.27.5. From the repository root run `dispat run deps --since all` and `dispat run generate --since all`. The [service generator](../eventcatalog/generators/services/index.ts) reads the inbound and outbound hops in the [catalog model](../eventcatalog/contracts/core.ts). It writes `services/<name>/service_gen.go`, `services/<name>/messages_gen.go` and [pkg/bus/bus_gen.go](../pkg/bus/bus_gen.go). Edit the [bus template](../eventcatalog/generators/services/bus.go.tmpl) to change shared dispatch behavior. Use `dispat run generate --package services --since all` to refresh those files alone. Run `dispat run check --since all` to detect drift.

### Publish and subscribe

Each service exposes `svc.Messages`. Use `engine.NewMessages(ctx)`, `notary.NewMessages(ctx)`, `inspector.NewMessages(ctx)` or `socket.NewMessages(ctx)` for a standalone client. Call `SoftStop()` on the owner when finished. Each client owns separate inbound and outbound Kit static pools. `Start()` freezes both before startup handlers run. For a standalone client, register listeners before the first publication in each direction or call `Start()` to freeze both explicitly.

- `SubscribeX(handler)` registers an inbound handler. Both inbound and outbound subscriptions return `false` after the pool freezes. Service subscriptions last for the instance lifetime.
- `svc.X.Use(handler)` registers typed middleware for the message. It returns an updated context and an error. Each handler receives the previous context, and the first error stops delivery.
- `PublishX(ctx, event)` sends an event produced by this service to its outbound adapters. Queries keep their existing request and reply semantics.
- `Outbound.SubscribeX(handler)` attaches a transport adapter or an in-process consumer. Delivery is synchronous. The first handler error reaches the publisher. With no subscribers, publication succeeds without sending anything.

This example links Engine to Inspector in one process. A network adapter would subscribe at the same outbound boundary and route the message to the destination.

```go
func forward(ctx context.Context, source *engine.Messages, sink *inspector.Messages,
    event *contracts.PlacementReply, handle func(context.Context, *contracts.PlacementReply) error) error {
    if !sink.SubscribePlacementReply(handle) ||
        !source.Outbound.SubscribePlacementReply(sink.PlacementReply.Publish) {
        return errors.New("register before startup")
    }
    return source.PublishPlacementReply(ctx, event)
}
```

### Register handlers at startup

Each service composes a Kit service with instance-local static pools. Choose `New(ctx)` for a completely empty service or `NewDefault(ctx, handlers, register...)` for catalog bindings, default listeners and optional middleware. A nil handler set installs `EmptyHandlers`. Both constructors leave registration open until `Start()`. The ready-to-use server entry points call `Start()` for you and accept `engine.Config.Hooks`, `socket.Config.Hooks`, `inspector.WithHooks(...)` and `notary.WithHooks(...)`.

- `SystemEventsPool.BeforeStart` runs before `OnStart` opens dependencies and starts workers. `AfterStart` completes before readiness. Startup failure triggers `HardStop()`.
- `OnClient` receives verified connection and player IDs. Inspector checks admission before recording presence, Socket before room membership and Engine before seat allocation.
- `server.Shutdown(ctx)` stops accepting requests, drains active HTTP and upgraded connections, then calls `SoftStop()`. `BeforeSoftStop` and `AfterSoftStop` surround graceful cleanup. A failed drain or timeout forces `HardStop()`, with `BeforeHardStop` and `AfterHardStop`. The binaries allow five seconds to drain. `OnClose` registers Kit pubsub listeners that run once in reverse order, including on startup failure.
- Kit seals each route pool on its first trigger. Startup triggers the pools before readiness, so registration closes even when no requests have arrived.
- Attach `svc.HTTP.Before("POST /graphql", middleware)` and `svc.HTTP.After("POST /graphql", observer)` around HTTP dispatch. Notary also supports `svc.GraphQL.Before("Mutation.issueGuestToken", middleware)` and the matching `After` hook. Middleware returns a derived context and an error. Observers receive the context and dispatch error, including rejection. Aliases and operation names cannot change the schema field key.

Notary uses [guestapi](../pkg/adapters/guestapi) for YarQL execution. The adapter borrows a separate schema per concurrent request, accepts a single JSON operation envelope up to 8 KiB and returns no credential data on errors. Use `GraphQL.Handler` with the service middleware or `GraphQL.FastHandler` for a standalone fasthttp listener.

### Queue, query and command methods

Each generated service embeds its message client. Methods are available directly on the service. Inspector calls `svc.PublishEngineInbox(message, ctx)`. Attach a transport with `svc.Outbound.SubscribeEngineInbox(handler)`. Engine can register `svc.SubscribeEngineInbox(handler)` for all validated messages on that queue and `svc.SubscribePlaceSession(handler)` for one command. Notary receives the verification query through `svc.SubscribeVerifyToken(handler)`. Handlers take the context followed by the typed message and return an error.

`svc.BindChannel("us.engine.inbox", "EngineInbox")` maps a configured queue name to the catalog decoder. `svc.Receive(ctx, "Inspector", "us.engine.inbox", raw)` dispatches through the independent `MessagingPool`. Supply the sender from the transport. The generated decoder verifies the sender, message name and schema before calling typed handlers. Use `MessagingPool.Subscribe(queue, handler)` for a custom raw delivery adapter. The queue publisher invokes local outbound subscribers synchronously. A transport subscriber performs broker I/O.

Socket and room listeners keep their separate `OnX` unsubscribe API. Changing listeners replaces only that target's static pool snapshot. Joining or leaving a room changes no handler registrations.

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
    svc, err := engine.NewDefault(ctx, &simulation{apply: apply})
    if err != nil { return nil, err }
    if err := svc.Start(); err != nil { return nil, err }
    return svc, nil
}
```

- Call `svc.SoftStop()` when done and `svc.HardStop()` if graceful shutdown fails.
- Use `svc.Receive(ctx, "client", "Simulation", raw)` for a frame from an authenticated client. The listener supplies the trusted sender and channel. The receiver checks the route and embedded JSON Schema before decoding. The application still checks credentials, permissions and session state. Allowlist implemented operations at public endpoints because empty handlers return success.
- For trusted in-process messages use `svc.InputFrame.Publish(ctx, frame)`. Publication runs subscribers synchronously and skips wire validation. Register additional handlers with `svc.Messages.SubscribeInputFrame(handler)` during construction.
- Notary uses concrete methods such as `svc.VerifyToken.Call(ctx, req)` and `ReplyVerifyToken(ctx, principal)` for a single inline result. See the [guest handlers](notary/guest.go).

## Adapter boundaries

Implement the [Go interfaces](../pkg/ports) and select drivers at startup. Each service wires its own transports. The generated Kit dispatcher remains in process.

The [catalog stores](../eventcatalog/contracts/stores.json) declare the repository interfaces for each service. Socket resolves live delivery rooms in memory. Notary orders connections in memory. Engine injects [placement and admission repositories](../pkg/ports/repositories.go) into its worker. Their [Redis implementation](../pkg/adapters/redisstore/handoff.go) shares one regional pool and owns keys, expiry, transactions and membership encoding. An embedded Engine accepts caller-owned implementations through `cfg.Backends.Repositories`. Leave this unset to open and close Redis with the server.

- Inspector publishes typed [Engine commands](inspector/commands.go) through a publisher and waits for placement through a separate confirmation interface. The GraphQL adapter calls Notary for guest access.
- [Engine](engine/inbox.go) checks the trusted inbox route and catalog schema. Permanent rejections complete delivery. Storage errors request redelivery. A native listener accepts a frame handler and the Engine lifetime context.
- Socket accepts a stream upgrader. The proxy uses a placement client and a private stream dialer. Session code sees only stream IDs and payloads.

## Implementation status

| Package | Working paths |
| --- | --- |
| [Notary](notary/server.go) | Region discovery, temporary guests, token verification, global admission and guest deletion. Registration, member sign-in and renewal require an injected Profiles repository. Grants and guest revocations live in memory in the sample. |
| [Inspector](inspector/lobby.go) | Room creation, pairing, joins, per-user seat checks, session placement and growing-room coordination. |
| [Socket](socket/gateway.go) | Same-origin WebSocket upgrade, protocol selection and bounded JSON text tuples. A verified token is required before forwarding room or account requests. |
| [Engine](engine/native.go) | Opt-in TCP records with gnet or tcpserver, plus gnet UDP framing and standard-library UDP datagrams for native game sessions. See [transport selection](../pkg/README.md#transport-selection). Engine manages worker capacity and migration, verifies attachment tickets, schedules the simulation and routes media. |

The default handlers for other catalog operations are scaffolding. The Compose example uses Kafka or Google Cloud Pub/Sub for placement and membership and one isolated Redis per region for temporary Engine handoffs. Only Engine requires `REDIS_ADDR`. Inspector uses `ENGINE_HTTP` for private `GET /{region}/capacity` and `POST /{region}/placements/{message}` requests. Only a confirmed placement permits admission. Socket reaches the regional Engine through `ENGINE_URL`. Engine supports [opt-in classroom recording](../examples/classroom/README.md#record-a-lesson) with encrypted Google Cloud Storage or filesystem uploads. Durable crash recovery and optional services remain outside this implementation. TCP and UDP are framing adapters. Keep them private until a secure transport and admission layer is configured. The game opens neither native listener.

## Test and measure coverage

The [integration suite](../tests/integration) checks each adapter against the shared interfaces at compile time and exercises the generated bus across all four services.

Run `dispat run tests --since all` from the root with local networking available. It checks generated files, tests the generator against a temporary directory, and runs the Go tests under the race detector. Integration tests use ephemeral ports for GraphQL, WebSocket, TCP, UDP and WebRTC. The media test sends synthetic packets and checks delivery and keyframe feedback without hardware.

Run `dispat run test:coverage --since all` from the repository root to regenerate the README badge. The [Dispat tasks](../dispat.yaml) write the Go profile and Node LCOV report to `.dispat/coverage/`. Run `dispat exec coverage-report` to print the totals again without running the tests.

The badge combines Go statements under `pkg/`, `services/` and `examples/` with executable lines in the TypeScript client, WASM wrapper and service generator. It divides the total covered count by the total measured count. A Go statement counts once even when both unit and integration tests reach it. Browser game scripts, generated wire declarations and Docker smoke tests are outside the badge.

CI still requires 95% statement coverage in each Go package and 95% line, branch and function coverage in each measured TypeScript package. The combined percentage cannot override a failing package.

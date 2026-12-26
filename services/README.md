# Go services

The packages use [Kit](https://github.com/yohimik/kit) service lifecycles and private pub/sub pools. Each instance has its own subscriptions and cancellation context. The `bus` package is a library linked into Socket, Inspector and Engine. It dispatches callbacks inside one process. It has no listener, image or database. [Star Skiff](../examples/arena/README.md) provides separate Compose and in-process adapters.

All public message methods use concrete Go types. For example, `ConnectTopic.Publish` takes a `*contracts.Connect`. The generator emits the decoder, topic, subscription callback and route registration for each inbound message. No type parameters are needed.

## Generate and extend a service

Use Node 24.18, pnpm 11.15 and Go 1.26 or newer. From the repository root run `pnpm install --frozen-lockfile` and `pnpm generate`. The [service generator](../eventcatalog/generators/services/index.ts) reads the inbound hops in the [catalog model](../eventcatalog/contracts/core.ts). It writes `services/<name>/service_gen.go` and [pkg/bus/bus_gen.go](../pkg/bus/bus_gen.go). Edit the [bus template](../eventcatalog/generators/services/bus.go.tmpl) to change shared dispatch behavior. Use `pnpm generate:services` to refresh those files alone. Run `pnpm check` to detect drift.

Embed the generated `EmptyHandlers` in a separate Go file. Override the operations your application supports. This example demonstrates a typed subscriber for an internal consumer.

```go
package app

import (
    "context"

    c "github.com/staringfun/millsmess/pkg/contracts"
    "github.com/staringfun/millsmess/services/engine"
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

## Implementation status

| Package | Working paths |
| --- | --- |
| [Inspector](inspector/guest.go) | Temporary guest GraphQL issuance, throttling, signing and private token verification. A zero key generates a new process key. |
| [Socket](socket/gateway.go) | Same-origin WebSocket upgrade, protocol selection and bounded binary frames. The example requires a token before room controls. |
| [Engine](engine/native.go) | Opt-in gnet TCP records and UDP datagrams. The example implements placement, attachment, simulation and WebRTC handlers. |

The default handlers for other catalog operations are scaffolding. The Compose example uses Kafka for placement and membership and Redis for temporary handoff state. REST, durable recovery, recording uploads and optional services remain outside this implementation. TCP and UDP are framing adapters. Keep them private until a secure transport and admission layer is configured. The game opens neither native listener.

## Test and measure coverage

Run `pnpm test:services` from the root with local networking available. It checks generated files, tests the generator against a temporary directory, and runs the Go tests under the race detector. Integration tests use ephemeral ports for GraphQL, WebSocket, TCP, UDP and WebRTC. The media test sends synthetic packets and checks delivery and keyframe feedback without hardware.

CI requires at least 95% lines, branches and functions in the service generator, plus 95% Go statement coverage **in each package** under `pkg/`, `services/` and `examples/`. The final table merges hits from every test binary by source block. Go's earlier per-binary percentages use the combined package set as their denominator. Browser assets and JS wire declarations are outside the Go metric. Run `pnpm test`, `pnpm --dir eventcatalog test:types` and `pnpm test:go` for the client and contract checks. `pnpm test:client` verifies the compiled client and tests it separately with a 95% threshold on lines, functions and branches.

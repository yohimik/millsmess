# Shared Go libraries

Every Go package under `pkg/` has its own `go.mod` and Dispat package. The [workspace](../go.work) links them for development. Each module pins internal dependencies by version. CI uses the checked-out modules through `go.work`. A generated Go overlay omits only local module requirements during candidate tests so the first RC can build before its tags exist. The published manifests retain the exact requirements. From the repository root, run `dispat run tests --package go-bus --since all` to test a single module.

- [`contracts-go`](contracts/go.mod) contains generated wire structs, constants, an embedded JSON Schema and round-trip tests. Refresh it with `dispat run generate --package generator-go --since all`.
- [`go-bus`](bus/go.mod) contains the Kit dispatcher generated from the [service generator template](../eventcatalog/generators/services/bus.go.tmpl). Refresh it and all three services with `dispat run generate --package generator-services --since all`. The bus runs inside each service process.
- [`go-ports`](ports/go.mod) defines the interfaces used by the services and the game. It depends only on the Go contracts and the standard library.
- [`go-session`](session/session.go) defines the game session callbacks and profile. It uses only the standard library. The [Star Skiff backend](../examples/arena/main.go) shows how to implement it.
- [`go-sessionengine`](sessionengine/runner.go) drives a single `session.Session` from initialization through shutdown. The caller supplies the roster and advances one tick with `Step`. Its only module dependency is `go-session`.

## Go adapters

The [three services](../services) supply concrete implementations of the [interfaces](ports). To test one adapter, run `dispat run tests --package adapter-gcpubsub --since all` from the repository root.

| Dispat package | Interface | Implementation |
| --- | --- | --- |
| `adapter-kafka` | Publisher, Subscriber | [Kafka with franz-go](adapters/kafka) |
| `adapter-gcpubsub` | Publisher, Subscriber | [Google Cloud Pub/Sub v2](adapters/gcpubsub) |
| `adapter-redisstore` | Confirmations, Handoff | [Redis](adapters/redisstore) |
| `adapter-ws` | Acceptor, Dialer, Stream | [coder WebSocket](adapters/ws) |
| `adapter-dgrrws` | Acceptor, Dialer, Stream | [dgrr WebSocket](adapters/dgrrws) |
| `adapter-native` | Native | [gnet TCP and UDP](adapters/native) |
| `adapter-tcpserver` | Native | [maurice2k TCP](adapters/tcpserver) |
| `adapter-placement` | Placement, Confirmations and regional capacity lookup | [Private HTTP](adapters/placement) |
| `adapter-guestapi` | GuestAPI | [GraphQL](adapters/guestapi) |
| `adapter-gce` | Inspector power controller | [Regional Compute Engine start and stop](adapters/gce) |
| `adapter-pion` | Media, Publication | [Pion WebRTC](adapters/pion) |

See the [game setup](../examples/arena/README.md#google-cloud-pubsub) for queue selection and subscription names.

## Transport selection

Pass `dgrrws.Transport{Text: true}` to `Socket.Gateway` or use it to dial the private Engine link. The adapter uses [dgrr/websocket](https://github.com/dgrr/websocket) for frame encoding, decoding and masking. [gobwas/ws](https://github.com/gobwas/ws) handles the HTTP handshake, subprotocol negotiation and buffered data. Both WebSocket adapters negotiate `mme.v1`. Public frames are text tuples with a `stream` field. The private Engine link keeps binary stream IDs. See [Star Skiff](../examples/arena/README.md#websocket-driver) for runtime selection.

For private TCP endpoints, inject the [tcpserver adapter](adapters/tcpserver/tcpserver.go) into the Engine instance. The frame handler receives the peer address, stream byte and payload. Copy any bytes you retain after the callback returns.

```go
err := engineService.ListenNative(tcpserver.Native{}, receive, "tcp://127.0.0.1:9100")
```

The adapter uses [maurice2k/tcpserver](https://github.com/maurice2k/tcpserver) connections and request handlers. It owns the listener and waits for active handlers on cancellation to avoid concurrent access to the upstream v1.2.0 shutdown flag. If you already manage a server, install the same handler with `server.SetRequestHandler(tcpserver.Handler(ctx, receive))`.

Both TCP drivers accept a four-byte big-endian record length followed by a stream byte (0 or 1) and 1 to 262144 payload bytes. The length includes the stream byte. Only gnet accepts UDP. These listeners provide framing only. Keep them private and add transport security and admission before exposing them.

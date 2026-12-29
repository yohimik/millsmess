# Shared Go libraries

Every Go package under `pkg/` has its own `go.mod` and Dispat package. The [workspace](../go.work) links them for development. Each module pins internal dependencies by version. CI uses the checked-out modules through `go.work`. A generated Go overlay omits only local module requirements during candidate tests so the first RC can build before its tags exist. The published manifests retain the exact requirements. From the repository root, run `dispat run tests --package bus --since all` to test a single module.

- [`contracts`](contracts/go.mod) contains generated wire structs, constants, an embedded JSON Schema and round-trip tests. Refresh it with `dispat run generate --package go --since all`.
- [`bus`](bus/go.mod) contains the Kit dispatcher generated from the [service generator template](../eventcatalog/generators/services/bus.go.tmpl). Refresh it and all four services with `dispat run generate --package services --since all`. The bus runs inside each service process.
- [`ports`](ports/go.mod) defines the interfaces used by the services and the game. It depends only on the Go contracts and the standard library.
- [`server`](server) owns the HTTP lifecycle, probes and graceful shutdown.
- [`regions`](regions) validates the directory and produces its public projection.
- [`queue`](queue) selects a Kafka or Pub/Sub adapter and builds regional inbox names.
- [`session`](session/session.go) defines the game session callbacks and profile. It uses only the standard library. The [Star Skiff backend](../examples/arena/main.go) shows how to implement it.
- [`sessionengine`](sessionengine/runner.go) drives a single `session.Session` from initialization through shutdown. The caller supplies the roster and advances one tick with `Step`. Its only module dependency is `session`.

## Go adapters

The [four services](../services) supply concrete implementations of the [interfaces](ports). To test one adapter, run `dispat run tests --package gcpubsub --since all` from the repository root.

| Dispat package | Interface | Implementation |
| --- | --- | --- |
| `kafka` | Publisher, Subscriber | [Kafka with franz-go](adapters/kafka) |
| `gcpubsub` | Publisher, Subscriber | [Google Cloud Pub/Sub v2](adapters/gcpubsub) |
| `redisstore` | PlacementRepository, AdmissionRepository, Confirmations | [Regional Redis repositories](adapters/redisstore) |
| `dgrrws` | Acceptor, Dialer, Stream | [dgrr WebSocket](adapters/dgrrws) |
| `native` | Native | [gnet TCP and UDP plus native KCP game sessions](adapters/native) |
| `tcpserver` | Native | [maurice2k TCP](adapters/tcpserver) |
| `placement` | Notary verification, admission and account calls, placement confirmations and regional capacity lookup | [Private HTTP](adapters/placement) |
| `guestapi` | Notary GraphQL and registration | [YarQL on fasthttp](adapters/guestapi) |
| `gce` | Inspector power controller | [Regional Compute Engine start and stop](adapters/gce) |
| `objectstore` | Store | [Google Cloud Storage and confined filesystem](adapters/objectstore) for encrypted recordings |
| `pion` | Media, Publication | [Pion WebRTC](adapters/pion), codec negotiation and native recording writers |

See the [game setup](../examples/arena/README.md#google-cloud-pubsub) for queue selection and subscription names.

## Transport selection

Use `dgrrws.Transport{Text: true}` for the public Socket endpoint and `dgrrws.Transport{}` for the private Engine link. The adapter uses [dgrr/websocket](https://github.com/dgrr/websocket) for frame encoding, decoding and masking. [gobwas/ws](https://github.com/gobwas/ws) handles the HTTP handshake, `mme.v1` negotiation and buffered data. Public frames are text tuples with a `stream` field. The private Engine link keeps binary stream IDs.

For private TCP endpoints, inject the [tcpserver adapter](adapters/tcpserver/tcpserver.go) into the Engine instance. The frame handler receives the peer address, stream byte and payload. Copy any bytes you retain after the callback returns.

```go
err := engineService.ListenNative(tcpserver.Native{}, receive, "tcp://127.0.0.1:9100")
```

The adapter uses [maurice2k/tcpserver](https://github.com/maurice2k/tcpserver) connections and request handlers. It owns the listener and waits for active handlers on cancellation to avoid concurrent access to the upstream v1.2.0 shutdown flag. If you already manage a server, install the same handler with `server.SetRequestHandler(tcpserver.Handler(ctx, receive))`.

Both TCP drivers accept a four-byte big-endian record length followed by a stream byte (0 or 1) and 1 to 262144 payload bytes. The length includes the stream byte. The gnet driver also accepts UDP. These listeners provide framing only. Keep them private and add transport security and admission before exposing them.

For authenticated native game sessions, Engine uses `native.UDP` with [kcp-go](https://github.com/xtaci/kcp-go). A sealed probe opens the session. Subsequent probes, movement and snapshots use unordered out-of-band datagrams. Engine authenticates each record and the session runner discards stale movement.

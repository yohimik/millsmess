# Shared Go libraries

The `go-libraries` package owns the [shared Go module](go.mod) for contracts, the bus and service interfaces. Run `dispat run tests --package go-libraries --since all` from the root.

- [contracts](contracts) contains generated wire structs, constants, an embedded JSON Schema and round-trip tests. Refresh it with `dispat run generate --package generator-go --since all`.
- [bus](bus) contains the Kit dispatcher generated from the [service generator template](../eventcatalog/generators/services/bus.go.tmpl). Refresh it and all three services with `dispat run generate --package generator-services --since all`. The bus runs inside each service process.

## Go adapters

[Ports](ports) define the small interfaces used by the services and the game. [Local wiring](../examples/arena/main.go) and [cluster wiring](../examples/arena/cluster.go) supply the concrete implementations.

Each adapter has its own `go.mod` and Dispat package. The [Go workspace](../go.work) links the modules for development. Dispat runs each module's build, race tests and dependency checks with `GOWORK=off` so missing dependencies fail in isolation. To test one adapter, run `dispat run tests --package adapter-gcpubsub --since all` from the repository root.

| Dispat package | Interface | Implementation |
| --- | --- | --- |
| `adapter-kafka` | Publisher, Subscriber | [Kafka with franz-go](adapters/kafka) |
| `adapter-gcpubsub` | Publisher, Subscriber | [Google Cloud Pub/Sub v2](adapters/gcpubsub) |
| `adapter-redisstore` | Confirmations, Handoff | [Redis](adapters/redisstore) |
| `adapter-ws` | Acceptor, Dialer, Stream | [coder WebSocket](adapters/ws) |
| `adapter-dgrrws` | Acceptor, Dialer, Stream | [dgrr WebSocket](adapters/dgrrws) |
| `adapter-native` | Native | [gnet TCP and UDP](adapters/native) |
| `adapter-tcpserver` | Native | [maurice2k TCP](adapters/tcpserver) |
| `adapter-placement` | Placement | [Private HTTP](adapters/placement) |
| `adapter-guestapi` | GuestAPI | [GraphQL](adapters/guestapi) |
| `adapter-pion` | Media, Publication | [Pion WebRTC](adapters/pion) |

See the [game setup](../examples/arena/README.md#google-cloud-pubsub) for queue selection and subscription names.

## Transport selection

Pass `dgrrws.Transport{}` to `Socket.Gateway` or use it to dial the private Engine link. The adapter uses [dgrr/websocket](https://github.com/dgrr/websocket) for frame encoding, decoding and masking. [gobwas/ws](https://github.com/gobwas/ws) handles the HTTP handshake, subprotocol negotiation and buffered data. Both WebSocket adapters use the same binary stream IDs and `mme.v1` protocol. See [Star Skiff](../examples/arena/README.md#websocket-driver) for runtime selection.

For private TCP endpoints, inject the [tcpserver adapter](adapters/tcpserver/tcpserver.go) into the Engine instance. The frame handler receives the peer address, stream byte and payload. Copy any bytes you retain after the callback returns.

```go
err := engineService.ListenNative(tcpserver.Native{}, receive, "tcp://127.0.0.1:9100")
```

The adapter uses [maurice2k/tcpserver](https://github.com/maurice2k/tcpserver) connections and request handlers. It owns the listener and waits for active handlers on cancellation to avoid concurrent access to the upstream v1.2.0 shutdown flag. If you already manage a server, install the same handler with `server.SetRequestHandler(tcpserver.Handler(ctx, receive))`.

Both TCP drivers accept a four-byte big-endian record length followed by a stream byte (0 or 1) and 1 to 262144 payload bytes. The length includes the stream byte. Only gnet accepts UDP. These listeners provide framing only. Keep them private and add transport security and admission before exposing them.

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
| `adapter-ws` | Acceptor, Dialer, Stream | [WebSocket](adapters/ws) |
| `adapter-native` | Native | [gnet TCP and UDP](adapters/native) |
| `adapter-placement` | Placement | [Private HTTP](adapters/placement) |
| `adapter-guestapi` | GuestAPI | [GraphQL](adapters/guestapi) |
| `adapter-pion` | Media, Publication | [Pion WebRTC](adapters/pion) |

See the [game setup](../examples/arena/README.md#google-cloud-pubsub) for queue selection and subscription names.

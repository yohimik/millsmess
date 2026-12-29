# Mills Mess Engine specification

This package contains the Mills Mess Engine specification under GPL-3.0-or-later. [SPEC.md](./SPEC.md) defines the architecture of a clustered, session-based multiplayer game engine: its entities, services, protocols, failure behavior, budgets and conformance obligations.

The specification defines service boundaries and protocols independently of implementation language. The [Go service architecture](./SPEC.md#service-events-and-middleware) uses static Kit pubsub events and ordered middleware. Every service accesses external databases through [repository interfaces](./SPEC.md#241-scope). The catalog in `eventcatalog/` covers the four required services. This specification also describes the optional services.

## Building a game

Implement the [session interface](../../pkg/session/session.go) and [register its profile and factory](../../services/engine/server.go) with Engine. The [Star Skiff backend](../../examples/arena/main.go) fits in a single file and shares the movement rules with the Wasm client. Its [Compose project](../../examples/arena/compose.yaml) builds one game image and uses stock Notary, Inspector and Socket images. See the [developer surface](./SPEC.md#292-game-developer-surface) for the full contract and the [example](../../examples/arena/README.md) for the implemented subset.

## What it specifies

The [service diagram](./SPEC.md#23-deployment-profiles) shows which services are required, what each one owns and how they exchange data.

- Four mandatory services, Notary, Socket, Inspector and Engine, and seven optional services, Profiles, Statistics, Payment, Inventory, Theater, Social and Feed. The Minimal profile runs guest-only games with audio, video, teams, observers, restart survival and horizontal scaling, and writes nothing to disk in traceless mode.
- [Notary](./notary.graphql) controls the region directory and its single default, registration, sign-in and global connections. It alone signs and verifies credentials. Optional Profiles stores account data. When Profiles is absent or unreachable, only temporary guest access is available.
- Socket has one configurable WebSocket path, default `/`. After Notary verifies the token and admits a player, Socket sends `v1:player.connected` to that connection only. Notary serves `/regions` and `/graphql`.
- Users and rooms share one Profile entity. The permission matrix distinguishes read and write access. Durable bans require Profiles. Without it, an operator can enable a temporary Notary ban list that clears on restart.
- With Profiles and Statistics configured, Statistics calculates guest and member points and transfers guest points on registration. Otherwise points are unavailable.
- A room ID starts with two region digits (`00` for US, `01` for Europe) followed immediately by eight uppercase Base32 characters, for example `01ABCDEFGH`.
- A region selects the Socket and Engine for play. Profiles, quotas, statistics, inventory and other user data span regions. Payment prices and subscriptions use a billing region and currency independent of the connection.
- Sessions with players, spectators, observers, dynamic groups and a server-enforced mute matrix.
- [Database ownership and key layout](./SPEC.md#101-store-contract-and-routing-tags) for Socket connections, Notary identities and grants, Inspector rooms, and Engine session recovery. The [EventCatalog storage matrix](../../eventcatalog/domains/MME/index.mdx#data-stores) links to database options, entities, keys and retention rules.
- [Database replicas](./SPEC.md#251-topology-of-an-installation) and [queue replicas](./SPEC.md#259-topics-and-queues-per-profile) cover regional placement, writer failover, stale reads and the delivery guarantees of each queue adapter.
- A RAM-authoritative Engine at up to 128 ticks per second with offload to its recovery database, planned restart with connection preservation per transport, and crash re-adoption.
- When a growing room exceeds Engine capacity, its session can move as a whole. If no Engine can take it, existing players continue and new admissions receive a retry hint.
- Transport adapters for WebSocket, TCP, secure UDP, WebRTC data channels and WebRTC media, an embedded optional TURN relay, and a generated binary codec as the primary simulation-plane format with JSON selectable per game profile; JSON for the client API and the service channel.
- A portable session object that runs as the server runner, as the client-side predicted session or as custom client code, with client prediction and state synchronization protocols.
- Optional Social and Feed services: friends with online status and last seen, user-to-user chats and room invites persisted in a git-backed versioned journal store, and per-user feed items built from achievement and leaderboard updates.
- A service channel whose reference adapter is command-style RPC over HTTP carrying the generated contract messages, a catalog of every cross-service interaction with its pattern, and progression (saved statistics, levels and save data) carried into new sessions.
- Engine reads `recording.enabled` at startup. Changing it requires an Engine restart. When enabled, Engine uploads encrypted audio, video and gameplay event files to object storage using a configurable template. The default media path is `/roomid/sessionid/userid/playerid-startTime.container`. There is no recording-start notification.
- An optional Theater service for viewer scaling: the Engine streams selected video, audio and game events to Theater, which serves read-only viewers without adding Engine players or one Engine stream per viewer. Recording and Theater are independent.
- [Statistics](./SPEC.md#164-session-history-record) owns the cross-region match history database and playback access. When using ClickHouse, deploy at least one replica of every shard in each region. Engine has no history database. Without Statistics, recording files enable no match listing or playback API.
- An A/B testing tool: an endpoint that validates a JSON object against an experiment definition and emits a structured log record, collected by any structured logger and analyzed over recent days with the installation's internal log analysis tools.
- A traceless mode with a formal definition and conformance tests, an integration bus for optional services, repository contracts for persistence, clustering and deployment runbooks, logging levels, performance budgets, a testing strategy and acceptance gates.

## Status and versioning

The draft specification joins the same major and minor release group as the services, clients and examples. It has independent patches and its own GitHub releases. The handshake protocol integer is `1` and the catalog label is `1.0.0`, independent of the document version.

## Distribution and verification

The package keeps its own tag format, `specs/mme/v{version}`, in [dispat.yaml](./dispat.yaml). Native auto-versioning rewrites `VERSION` and the two version declarations in `SPEC.md` and nothing else.

```sh
dispat run check --package specs --since all
dispat run test:unit --package specs --since all
```

Node 26 runs both TypeScript scripts directly. The verifier checks the version declarations, the license material, every relative link and every table-of-contents entry, and refuses symlinked inputs. During a build it also checks `DISPAT_NEW_VERSION`. The test suite runs the verifier against the committed folder and against disposable fixtures that must pass or fail.

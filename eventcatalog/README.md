# Editing the EventCatalog docs

Start with [the domain overview](content/Architecture.md) and [the flow index](domains/MME/index.mdx#sequence-diagrams). This catalog documents Notary, Socket, Inspector and Engine. The [full specification](../specs/mme/SPEC.md) also covers registration at Notary with Profiles configured. This four-service catalog covers play without registration.

## Session paths

Notary serves `GET /ping` for HTTP timing. After admission, select the gameplay path in [Attach](contracts/examples/Attach.json). [PingSession](contracts/examples/PingSession.json) measures a Socket round trip by request ID. Direct probes use the [Arena transport profile](../specs/mme/SPEC.md#arena-transport-selection). Room control and media signaling stay on the authenticated socket.

## Guest access

[Notary’s public schema](contracts/notary.graphql) defines temporary guest token issuance at HTTPS `POST /graphql` when registration is unavailable. The [IssueGuestToken example](contracts/examples/IssueGuestToken.json) has no arguments. The client sends only the resulting guest token in `Connect.data`. Socket forwards it to Notary through the private `VerifyToken` call.

Guest identities can own rooms and join as players or viewers. `SetRoomRole` and `RoomMemberChanged` refer to participation in one room. Room roles do not change a guest’s identity.

## Message names and payloads

Use `vN:entity.actionName` as the global wire name. The catalog ID stays a stable symbol for documentation links and generated types. The [contributing rules](../CONTRIBUTING.md#message-names-and-socket-payloads) describe versioning and named payload fields. Public WebSocket messages use `[name, fields]`. Internal envelopes carry that name in `type` or `kind`. GraphQL documents keep the operation name.

The [description](events/MediaDescription/index.mdx) and [candidate batch](events/MediaCandidates/index.mdx) pages show the WebSocket tuple and service envelope for each route. In the generated schema, `definitions` holds the public tuples and `$defs` holds service envelopes and their component types.

## Identifier types

Declare identifiers in [core.ts](contracts/core.ts) and reference them with `identifier('RoomID')`, including inside arrays and optional fields. Share types by entity. For example, `profileId` and `ownerProfileId` both use `ProfileID`. Keep codes and labels separate from entity IDs.

Go generates distinct named types. TypeScript uses compile-time brands that accept ordinary strings but reject assignments between different typed identifiers. JSON values and the GraphQL `ID` scalar stay unchanged. In Go, replace uses of the old `contracts.ID` with the appropriate type and use `contracts.MessageSchemaID(name)` to look up a schema by wire name.

The [Go generator](generators/go/index.ts) writes YarQL `gq` tags alongside `json` tags. It preserves catalog field names such as `playerId`, marks scalar ID references with `,id` and keeps `omitempty` specific to JSON. It also reads [Notary’s schema](contracts/notary.graphql) for GraphQL inputs, arguments, enums and results. Shared types such as `GuestAccess` keep their named Go fields.

## Message kinds

- Queries cover HTTP request–response calls, including writes. A relay keeps one operation name across both hops. Each query documents its inline result. The GraphQL document for token issuance remains a mutation.
- Commands ask a queue consumer or a connected peer to act. Events carry state changes, signaling and simulation frames.
- [DeleteAccount](queries/DeleteAccount/index.mdx) is a Notary write query. The [deletion flow](flows/AccountDeletion/index.mdx) shows how the caller is verified and disconnected.
- One message can support related actions on the same route. Each action has a closed payload schema. The JS validator checks it and TypeScript narrows by `action`. In Go, fields absent from some actions use pointers. Validate the selected action against its schema at the boundary.

## Data stores

Notary owns the region directory and its single default. [Room discovery](flows/RoomDiscovery/index.mdx) shows how a client chooses a regional Socket from the configured directory. The [deployment specification](../specs/mme/SPEC.md#252-region-directory-and-discovery) defines the default, revisions and failure behavior.

The four-service examples run one standalone Redis per region. Only Engine connects to it. Notary, Socket and Inspector keep their own state in memory. The cloud example stops Redis with its Engine VM.

Each service owns its logical database. The [access matrix](domains/MME/index.mdx#data-stores) links to candidate databases, entity keys, fields, indexes and expiry rules.

- [Socket connections](containers/SocketDatabase/index.mdx) are an expiring projection of live transports.
- [Notary access](containers/NotaryDatabase/index.mdx) holds global admissions and credentials.
- [Inspector rooms](containers/InspectorDatabase/index.mdx) hold regional membership and placement state.
- [Engine recovery](containers/EngineDatabase/index.mdx) holds snapshots, seats and journals. Optional [recording files](containers/RecordingObjects/index.mdx) go directly to object storage. Engine has no history database. [Statistics](../specs/mme/SPEC.md#16-statistics-service) owns match history and can use ClickHouse.
- [Placement and fencing](containers/CoordinationStore/index.mdx) expose only the operations Inspector and Engine need across databases. [Service queues](containers/ServiceStreams/index.mdx) carry messages.

Edit [stores.json](contracts/stores.json) to change ownership and access. Each record lists the entity, key, fields and lifetime. The generator derives the service read and write links from these entries.

## Change a contract

1. Edit [core.ts](contracts/core.ts) for service descriptions, entities, fields, routes and handling rules. A trailing `?` makes a field optional. Use named references for nested records. Each hop lists the sender, receiver and channel in order.
2. Update [channels](contracts/channels.json) or [storage](contracts/stores.json) if the route changes. Clients and operators are external participants. Only Notary, Socket, Inspector and Engine have service pages.
3. Edit [flows.ts](contracts/flows.ts) for interactions. Each step becomes a linked workflow step and a Mermaid arrow. Use a null message and a short note for a store operation or a response. Every query hop needs a corresponding response in reverse order. Source and Target represent two Engine instances. Every route must appear in at least one flow.
4. Edit [the Markdown sources](content/) for the overview and service pages. Run the following from the repository root.

```sh
dispat run generate --since all
dispat run check --since all
dispat run tests --since all
dispat run build --package eventcatalog --since all
```

The four catalog generation commands own separate outputs. Each can run from the repository root. Replace `generate` with `check` to compare files without writing them.

| Command | Source | Outputs |
| --- | --- | --- |
| `dispat run generate --package eventcatalog --since all` | [Catalog generator](scripts/generate.ts) | [Site config](eventcatalog.config.ts), MDX, examples, schemas, registry, routes and [catalog inventory](generated/files.json) |
| `dispat run generate --package go --since all` | [Go generator](generators/go/index.ts) | [Go contracts](../pkg/contracts), embedded schema and round-trip fixtures |
| `dispat run generate --package javascript --since all` | [JS generator](generators/javascript/index.ts) | [ESM validators, schema and types](generated/js) |
| `dispat run generate --package services --since all` | [Service generator](generators/services/index.ts) | [Kit bus](../pkg/bus), typed inbound subscriptions, outbound event publishers and per-service message clients |

The binding generators read the [shared model](scripts/model.ts). Only the catalog generator removes obsolete inventory entries. The service generator preserves handwritten handlers. See [the Go service guide](../services/README.md) for examples.

## Read the diagrams

A solid arrow names a control message or a simulation frame. An open arrow names queued work. A dashed arrow describes an unnamed response or state change. Each message page lists the routes, handling rules, an example and its schema.

* A protected request starts at Socket. Notary verifies the credential. Inspector authorizes the operation and owns the membership decision.
* A queue delivery can repeat or arrive early. The Engine checks the committed player fence and the current owner epoch. A placement reply references the original request.
* Inspector sends one `DeliverProjection` to an addressed Socket. Socket unwraps the client message, checks the audience and forwards over control. The inner message keeps its own service envelope until Socket emits the public tuple.
* An Engine move preserves the session ID and advances the owner epoch. If placement fails, the current Engine keeps existing seats and refuses new admissions until capacity returns.

## Use the bindings

The [service generator](generators/services/index.ts) builds static Kit pools, typed subscriptions, middleware and publishers from the declared hops. Every service embeds its generated client. Queue producers expose methods such as `PublishEngineInbox(message, ctx)`. Consumers expose `SubscribeEngineInbox(handler)` and individual query and command methods such as `SubscribeVerifyToken(handler)` and `SubscribePlaceSession(handler)`. The Go generator derives queue membership from the same hops. The `repositories` entries in [stores.json](contracts/stores.json) map each service's fields to database-independent interfaces. The generator verifies store access and emits those dependencies in the corresponding service package. Constructors supply the implementations. See [service registration](../services/README.md#register-handlers-at-startup) for lifecycle and admission hooks. These hooks stay local to each instance.

The private [JavaScript package](generated/js/) exports ESM validators, route metadata and TypeScript declarations. Pass the receiving channel to restrict dispatch. The caller still checks the sender, lease, expiry and current state. Socket delegates access token verification to Inspector.

```ts
import { parseMessage } from '@millsmess/contracts';

const work = parseMessage(receivedText, 'EngineInbox');
if ('type' in work && work.type === 'v1:room.syncMember' && work.data.action === 'join') {
  await checkMembership(work.data.playerId, work.fence, work.ownerEpoch);
}
```

For public WebSocket traffic, use the generated `SocketPacket` union and `validateSocketPacket` before dispatch.

```ts
import { validateSocketPacket } from '@millsmess/contracts';

const packet: unknown = JSON.parse(receivedText);
if (validateSocketPacket(packet) && packet[0] === 'v1:media.candidates' && 'candidates' in packet[1]) {
  for (const candidate of packet[1].candidates) await peer.addIceCandidate(candidate);
}
```

[Go bindings](../pkg/contracts/contracts.go) provide JSON-tagged structs, enums and message constants. Validate input against the schema at trust boundaries. Go uses pointers for optional fields, so a missing seat differs from seat zero. Both languages preserve counters as decimal strings. The Go tests decode every example into its generated type and compare the resulting JSON with the original.

## Scope

The four services exchange messages with each other, clients and operators. The private [recording topic](channels/RecordingTopic/index.mdx) exports `v1:recording.ready` and `v1:recording.failed` to API integrations. Neither event has a built-in consumer. Engine reads `recording.enabled` only at startup. When recording is enabled, Engine can save audio, video and gameplay event files. Engine encrypts them unless `recording.encryption` is explicitly false. History and playback queries require Statistics and are outside this catalog. Experiments, optional service integrations, game extensions and process-local operator and handoff protocols are outside these flows.

Bindings cover the guest token request and result, control messages, queued work and simulation frames with a JSON representation. The [Engine transport notes](content/Engine.md) describe binary media packets. Transport adapters handle packet limits and WebRTC.

## CI

The [workspace configuration](../dispat.yaml) uses Dispat 1.11.0-rc.19 with pretty output locally. The [workflow](../.github/workflows/catalog.yml) requests JSON for CI and runs package tests before builds. `dispat run fixture --since all` exercises the RC plan, dependency graph, regeneration and tests in a disposable Git repository.

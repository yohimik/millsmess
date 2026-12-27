# Contributing

## Keep modules usable as libraries

Avoid global variables and package initialization side effects. Keep configuration, registrations, clients, caches, clocks and running workers on an instance. Pass dependencies through constructors or explicit parameters. Prefer constants for fixed values.

Read environment variables and command flags at the application boundary. Library callers must be able to supply configuration directly and start two independent instances in the same process. Give each instance its own cancellation and cleanup path. Closing one instance must leave the other running.

When adding state, test two instances with different settings, including concurrent use and shutdown. Tests should use fresh fixtures and avoid mutating shared state.

## Message names and Socket payloads

Give each installation-wide channel one entity and one action. Use separate channels such as `PlayerConnects` and `PlayerDisconnects`. Document the authority, recipients, delivery scope and behavior on disconnection. Keep regional placement and simulation traffic on their own routes.

Give every message one global wire name in the form `vN:entity.actionName`. Use a positive major version, a singular lower camel case entity and a lower camel case action. Keep that name across producers, consumers, queues and Socket. Use PascalCase only for code symbols, catalog IDs and GraphQL operation names. Register the mapping and payload in [the catalog source](eventcatalog/contracts/core.ts) and regenerate with `dispat run generate --since all`.

Send a public Socket event as one JSON text array of exactly two items. The first is the wire name. The second is always an object with named fields. Put each partial or full entity, and each collection, under a descriptive key. Prefer a key such as `updatedPlayer` or `updatedPlayers`. Keep lists inside the object and never use an unkeyed entity as the whole payload. This leaves room for optional sibling fields. Keep compatible additions on the same major and use a new major for incompatible changes.

```json
["v1:player.update",{"updatedPlayer":{"playerId":"p1","ready":true}}]
["v1:media.description",{"description":{"type":"offer","sdp":"v=0..."}}]
["v1:media.candidates",{"candidates":[{"candidate":"candidate:...","sdpMLineIndex":0}]}]
```

Descriptions are objects for both offers and answers. Candidates are a batch of objects. Use `stream` for multiplexing and `messageId` / `requestId` for correlation alongside the named fields. The first media offer also supplies a ticket. Keep compact binary gameplay on the negotiated WebRTC data channels. Test the exact wire shape and rejection of malformed input with both bindings.

## Verification

Run `dispat run tests --since all` from the repository root. Keep unit tests beside their packages and place cross-service integration and end-to-end tests in [tests/integration](tests/integration).

# Contributing

## Keep modules usable as libraries

Avoid global variables and package initialization side effects. Keep configuration, registrations, clients, caches, clocks and running workers on an instance. Pass dependencies through constructors or explicit parameters. Prefer constants for fixed values.

Read environment variables and command flags at the application boundary. Library callers must be able to supply configuration directly and start two independent instances in the same process. Give each instance its own cancellation and cleanup path. Closing one instance must leave the other running.

When adding state, test two instances with different settings, including concurrent use and shutdown. Tests should use fresh fixtures and avoid mutating shared state.

## Package and container layout

Keep `services/` limited to `engine/`, `notary/`, `inspector/`, `socket/`, the shared README and optional Dispat configuration. Put reusable logic under `pkg/` in the relevant Go module. Register new libraries in the Go workspace and Dispat.

Notary owns registration, credential verification, global admission and the region directory with exactly one default. Socket is the token-required WebSocket gateway. Protected routes use its verified connection context. Inspector receives room and placement requests without bearer tokens. Keep profile signing keys in Notary alone.

Each service maintains its own Dockerfile. Each game owns its Dockerfile and Compose project. Build only the game image in Compose and reference published Notary, Inspector and Socket images. For unreleased changes, select local candidates with `MME_NOTARY_IMAGE`, `MME_INSPECTOR_IMAGE` and `MME_SOCKET_IMAGE`.

## Service events and middleware

Compose each service with a Kit service instance. `New(ctx)` leaves every pool empty. `NewDefault(ctx, handlers, register...)` installs catalog bindings, defaults and middleware. Both return unstarted instances. Connect external dependencies and run listeners in `Start()`. Keep `SoftStop()` and `HardStop()` safe after partial startup and repeated requests.

Use separate instance-local [Kit static pools](https://github.com/yohimik/kit/tree/main/pkg/pubsub) for system events, queue names, typed inbound and outbound messages, HTTP patterns and GraphQL root fields. Register before startup. The first trigger freezes an entire pool. Use `BeforeStart`, `AfterStart`, `BeforeSoftStop`, `AfterSoftStop`, `BeforeHardStop` and `AfterHardStop` on `SystemEventsPool`. Run resource setup in `OnStart` and verified admission checks in `OnClient`. Chain handlers in order and pass the derived context forward. The first error stops the chain. Register unconditional cleanup with `OnClose`.

Route HTTP by method and pattern, and GraphQL by schema field, with `Before` and `After` listeners for each key. Generate queue methods using catalog names, such as `PublishEngineInbox(message, ctx)` and `SubscribeEngineInbox(handler)`. Keep queries and commands typed, such as `SubscribeVerifyToken(handler)` and `SubscribePlaceSession(handler)`. Bind physical queues from trusted configuration.

Keep hooks local to the service. Changes to live Socket room membership must leave the fixed handler list intact. Use generated `Publish` and `Subscribe` APIs for messages that cross service boundaries. See [service events](specs/mme/SPEC.md#service-events-and-middleware) for lifecycle and test requirements.

## Database repositories

Every service must access external databases through injected repository interfaces, including Redis, PostgreSQL, MongoDB and ClickHouse. Define the operations the caller needs. For example, expose a fenced lease renewal as one operation and keep Redis keys, scripts and expiry handling inside its implementation.

Implement adapters for repositories. Reuse driver setup and connection pools within the service instance. Avoid a new Redis wrapper for each feature or a generic database client exposed to handlers. Keep queries, transactions, error translation and driver types inside the repository adapter. Run the same [contract tests](specs/mme/SPEC.md#2411-repository-contract-test-suite) against the in-memory implementation and each supported database implementation.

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

## Release order

Scope a game fix to its Dispat package, for example `fix(arena)`. Use `chore` for repository tooling. A bumping scope of `*` requests a new version of every package. Check the full plan with `dispat status --strict`. To correct pending release metadata without rewriting Git history, add an `Edits: <commit SHA>` footer to a correction commit covering the affected scopes.

Keep `isBuildWaitingPublish: true` on providers. Each publish flow writes the package changelog and runs `dispat commit --tag --push` before dependent packages start. Keep archive creation and any deployment before those two steps. The GitHub release pages are verified against every new tag since the workflow's starting commit.

Go modules use `autoVersion.syncLock: [go-mod-tidy]` and run their release tests with `GOWORK=off` and an empty `GOFLAGS`. This checks the published dependency graph independently of the local workspace. Include the resulting `go.mod` and `go.sum` in the package commit. Use `dispat run tests:release --package engine --since all` to check a module against its pinned versions.

## Verification

Run `dispat run tests --since all` from the repository root. Keep unit tests beside their packages and place cross-service integration and end-to-end tests in [tests/integration](tests/integration).

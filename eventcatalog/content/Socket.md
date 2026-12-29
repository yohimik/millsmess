Socket exposes one exact WebSocket upgrade path over TLS. Configure `WS_PATH` to replace the default `/`. Probe the upgrade directly for readiness. Browsers can measure regional RTT with `HEAD` on the same path. It returns an uncached 204 without a player, room, or session. Only the configured game origin receives cross-origin timing access. Socket serves no assets. A guest presents an existing token. When registration is unavailable, the client can request a temporary token from Notary before connecting. Socket never registers an identity, signs a token or verifies a signature locally.

## Connection lifecycle

The WebSocket upgrade selects the control protocol. Each text message has two items, a versioned name and an object with named fields. The first application command is `v1:socket.connect`.

```json
["v1:socket.connect", {"token":"synthetic-token"}]
```

| Operation | Socket behavior |
| --- | --- |
| `v1:socket.connect` | Verify the token with Notary. Wait for regional `ReportPresence` at Inspector and global `AdmitConnection` before binding the guest and enabling access. |
| `v1:player.connected` | Send once to the newly admitted connection after local binding, for example `["v1:player.connected",{"region":"us","player":{"playerId":"guest1","connectionId":"c1"}}]`. |
| `v1:socket.disconnect` | Close gateway streams and report `closed` for this connection ID and generation. A lost transport or idle timeout triggers the same cleanup. |

Reject a missing or blank token and all extra fields, including usernames and caller IDs. Invalid, expired, revoked or unsupported tokens grant no access. If Notary cannot verify a token, close without creating presence. A reconnect always requires a valid guest token. A delayed close cannot end a newer connection.

## Local delivery

After regional presence and global admission succeed, Socket joins two local Kit pub/sub rooms. One uses the server-assigned connection ID and the other uses the verified player ID as the user ID. The namespaces are separate. Disconnect, token expiry and transport loss remove only the departing connection from both rooms.

Socket sends `v1:connection.admit` through `PlayerConnects` to Notary. At the global user limit, the oldest connection receives `v1:connection.superseded` through `PlayerDisconnects`. Its Socket closes only that connection and generation, including any active gateway relay. Loss of the private admission stream ends that connection’s grant.

Each socket and room owns an independent Kit pub/sub pool. The generator provides the same typed trigger and handler methods on both targets for every outbound control event. A room trigger visits its own handlers once and then dispatches to each active member’s socket pool. Join and leave are safe during a trigger. Connection tickets and credential expiry notices target one connection. Room projections still require membership. Subscriptions are private to each Socket instance and add no client messages.

## Signaling

Use the same nonzero stream number for a peer’s offer, answer and ICE batches. The offer binds the stream to an admission ticket. Socket forwards the structured fields to Engine. The peer exchanges gameplay and RTP directly with Engine for WebRTC-only games.

```json
["v1:media.description",{"stream":2,"ticket":"synthetic","description":{"type":"offer","sdp":"v=0..."}}]
["v1:media.description",{"stream":2,"description":{"type":"answer","sdp":"v=0..."}}]
["v1:media.candidates",{"stream":2,"candidates":[{"candidate":"candidate:...","sdpMLineIndex":0}]}]
```

## Discovery and gameplay

Before connecting, call `GET /regions` and `POST /graphql` directly on Notary. Select the Socket for the two-digit prefix in an invitation. Send `GetQuota` and `DeleteAccount` through the authenticated WebSocket. The latter requires an idempotency key. Neither query accepts a player ID.

The client declares simulation encodings with `JoinRoom` and `GetSessionTicket`. The default is binary only. The Engine negotiates the game protocol separately at `Attach`. An Engine ticket or resume token cannot authenticate a Socket connection.

WebSocket ping and pong detect idle peers. During maintenance Socket sends `SocketDraining` so clients can reconnect before the deadline. The Engine keeps the seat through the resume window. Clients can repair missed room updates with `GetRoom`.

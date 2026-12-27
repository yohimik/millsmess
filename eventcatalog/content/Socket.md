Socket exposes WebSocket and REST over TLS. A guest presents an existing token. When registration is unavailable, the client can request a temporary token from Inspector before connecting. Socket never registers an identity, signs a token or verifies a signature locally.

## Connection lifecycle

The WebSocket upgrade selects the control protocol. Each text message has two items, a versioned name and an object with named fields. The first application command is `v1:socket.connect`.

```json
["v1:socket.connect", {"token":"synthetic-token"}]
```

| Operation | Socket behavior |
| --- | --- |
| `v1:socket.connect` | Send the token to Inspector’s private `VerifyToken` endpoint. After verification, wait for an accepted `ReportPresence` with state `connected` before binding the guest and enabling access. |
| `v1:socket.disconnect` | Close gateway streams and report `closed` for this connection ID and generation. A lost transport or idle timeout triggers the same cleanup. |

Reject a missing or blank token and all extra fields, including usernames and caller IDs. Invalid, expired, revoked or unsupported tokens grant no access. If Inspector cannot verify a token, close without creating presence. A reconnect always requires a valid guest token. A delayed close cannot end a newer connection.

## Signaling

Use the same nonzero stream number for a peer’s offer, answer and ICE batches. The offer binds the stream to an admission ticket. Socket forwards the structured fields to Engine. The peer exchanges gameplay and RTP directly with Engine for WebRTC-only games.

```json
["v1:media.description",{"stream":2,"ticket":"synthetic","description":{"type":"offer","sdp":"v=0..."}}]
["v1:media.description",{"stream":2,"description":{"type":"answer","sdp":"v=0..."}}]
["v1:media.candidates",{"stream":2,"candidates":[{"candidate":"candidate:...","sdpMLineIndex":0}]}]
```

## REST and gameplay

Public discovery can run over REST before connection. For each protected REST request, forward the bearer token to Inspector. REST creates no connection generation. Never put tokens in URLs or logs.

`GET /quota` reads the caller’s limits through `GetQuota`. `POST /account/delete` sends the caller’s idempotency key to Inspector as `DeleteAccount`. Socket verifies the bearer token first. Neither query accepts a player ID.

The client declares simulation encodings with `JoinRoom` and `GetSessionTicket`. The default is binary only. The Engine negotiates the game protocol separately at `Attach`. An Engine ticket or resume token cannot authenticate a Socket connection.

WebSocket ping and pong detect idle peers. During maintenance Socket sends `SocketDraining` so clients can reconnect before the deadline. The Engine keeps the seat through the resume window. Clients can repair missed room updates with `GetRoom`.

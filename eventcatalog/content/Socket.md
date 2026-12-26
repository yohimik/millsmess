Socket exposes WebSocket and REST over TLS. A guest presents an existing token. When registration is unavailable, the client can request a temporary token from Inspector before connecting. Socket never registers an identity, signs a token or verifies a signature locally.

## Connection lifecycle

The WebSocket upgrade selects the control protocol. The first application command is `Connect`. Its data contains exactly one field.

```json
{ "token": "synthetic-token" }
```

| Operation | Socket behavior |
| --- | --- |
| `Connect` | Send the token to Inspector’s private `VerifyToken` endpoint. After verification, wait for an accepted `ReportPresence` with state `connected` before binding the guest and enabling access. |
| `Disconnect` | Close gateway streams and report `closed` for this connection ID and generation. A lost transport or idle timeout triggers the same cleanup. |

Reject a missing or blank token and all extra fields, including usernames and caller IDs. Invalid, expired, revoked or unsupported tokens grant no access. If Inspector cannot verify a token, close without creating presence. A reconnect always requires a valid guest token. A delayed close cannot end a newer connection.

## REST and gameplay

Public discovery can run over REST before connection. For each protected REST request, forward the bearer token to Inspector. REST creates no connection generation. Never put tokens in URLs or logs.

`GET /quota` reads the caller’s limits through `GetQuota`. `POST /account/delete` sends the caller’s idempotency key to Inspector as `DeleteAccount`. Socket verifies the bearer token first. Neither query accepts a player ID.

The client declares simulation encodings with `JoinRoom` and `GetSessionTicket`. The default is binary only. The Engine negotiates the game protocol separately at `Attach`. An Engine ticket or resume token cannot authenticate a Socket connection.

WebSocket ping and pong detect idle peers. During maintenance Socket sends `SocketDraining` so clients can reconnect before the deadline. The Engine keeps the seat through the resume window. Clients can repair missed room updates with `GetRoom`.

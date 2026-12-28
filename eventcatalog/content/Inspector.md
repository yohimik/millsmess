Inspector alone signs and verifies guest tokens. This three-service deployment supports temporary play without registration. The token works across regions.

## Global connection admission

The default Inspector orders active connections by verified player ID across all regions. Each connection counts as one player. Set `MILLSMESS_INSPECTOR_CONNECTIONS_PER_PRINCIPAL` from 1 to 16. The default is 2. At the limit the newest connection replaces the oldest.

The private `PlayerConnects` channel accepts `AdmitConnection`. Inspector verifies the token before changing the active list. The private `PlayerDisconnects` channel carries `ConnectionSuperseded` to the displaced connection’s Socket replica. Its generation prevents an old close from removing the replacement. Restarting the authority ends its streams. Clients must reconnect.

## Temporary guest access

When the registration service is absent or unreachable, a client can request temporary access at **`POST /graphql` over HTTPS**. Inspector checks the rate limit in memory and chooses a fresh player ID. Issuance creates no account, profile, presence or room membership.

```graphql
mutation IssueGuestToken {
  issueGuestToken {
    playerId
    token
    expiresAt
  }
}
```

The mutation takes no arguments. Copy `data.issueGuestToken.token` into `Connect.data.token`. Keep tokens out of URLs and logs. A new token request creates a different temporary identity. Use the existing token for reconnection until it expires. A failed registration or connection never triggers issuance automatically.

## Verify a guest

Socket calls Inspector’s private `VerifyToken` endpoint for each connection and reconnect. Inspector checks the guest token’s signature, purpose, expiry, revocation and applicable bans. A rejected token grants no access. Socket binds a verified guest after regional presence and global admission succeed. Connection and quota state expires with the guest token. This state supports play and does not register a user.

## Delete a guest account

`DeleteAccount` is a protected write query. Socket passes verified caller context and an idempotency key. Inspector deletes the caller’s guest data, preserves any claim redirect, revokes the token until expiry and returns confirmation. It closes the guest’s connections across regions. The request accepts no target ID. For an unregistered guest, only temporary state and access can be removed.

## Room identifiers

Inspector mints a ten-character room ID by default. Use two stable region digits (`00` US, `01` Europe) followed immediately by eight uppercase Base32 characters. Retry collisions. Keep the full ID in messages, storage and links such as `/01ABCDEFGH`. A changed default region never changes an invitation. Always verify admission separately.

## Admission

A read observes an authorized view. A write requires a separate grant. The room owner is the guest who created the room. Joining a room gives a guest a room role. The owner can change a participant’s role through `SetRoomRole`, which affects only that room.

Reserve quota against the verified guest across regions. Publish player work under a lock, write room membership, commit the saga and only then return a ticket. If publishing fails, create no membership. Retry with the same message ID and idempotency key.

The optional Inspector ban list is off by default. Each enabled instance keeps it in memory only and starts empty after restart. A room block ends with the room.

## Ownership

Choose a compatible Engine in the room’s region. Skip targets whose live and reserved sessions have reached the registered `engine.maxSessions` ceiling. Keep this check separate from seat and resource budgets. Check the current epoch before accepting a move or terminal result. When a growing session cannot fit anywhere, preserve existing seats and refuse new admissions with `capacity-exhausted`.

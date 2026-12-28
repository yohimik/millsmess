Notary owns registration and authentication. Profiles is the optional persistence provider for registered guests and members. Notary alone signs and verifies guest tokens. This four-service deployment supports temporary play without registration. The token works across regions.

## Region directory

Notary is required in every installation. It validates one configured default and a positive directory revision. GET /regions exposes the defaultId and Socket addresses. Changing the default leaves existing invitations and connections in their original regions. The directory is available while Engines are idle.

## Registration

When Profiles is configured, send registerGuest, registerMember, signIn and renewCredential to Notary. The private Profiles repository validates account data and stores renewal families. Notary signs the resulting credentials. When Profiles is absent or unavailable, explicitly request a temporary guest token. Member and renewal tokens cannot authenticate in this mode.

## Global connection admission

Notary orders active connections by verified player ID across all regions. Each connection counts as one player. Set `MILLSMESS_NOTARY_CONNECTIONS_PER_PRINCIPAL` from 1 to 16. The default is 2. At the limit the newest connection replaces the oldest.

The private `PlayerConnects` channel accepts `AdmitConnection`. Notary verifies the token before changing the active list. The private `PlayerDisconnects` channel carries `ConnectionSuperseded` to the displaced connection’s Socket replica. Its generation prevents an old close from removing the replacement. Restarting the authority ends its streams. Clients must reconnect.

## Temporary guest access

When the registration service is absent or unreachable, a client can request temporary access at **`POST /graphql` over HTTPS**. Notary checks the rate limit in memory and chooses a fresh player ID. Issuance creates no account, profile, presence or room membership.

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

Socket calls Notary’s private `VerifyToken` endpoint for each connection and reconnect. Notary checks the guest token’s signature, purpose, expiry, revocation and applicable bans. A rejected token grants no access. Socket binds a verified guest after regional presence and global admission succeed. Connection and quota state expires with the guest token. This state supports play and does not register a user.

## Delete a guest account

`DeleteAccount` is a protected write query. Socket passes verified caller context and an idempotency key. Notary deletes the caller’s guest data, preserves any claim redirect, revokes the token until expiry and returns confirmation. It closes the guest’s connections across regions. The request accepts no target ID. For an unregistered guest, only temporary state and access can be removed.

The optional Notary ban list starts disabled and clears on restart.

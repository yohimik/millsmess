This deployment supports temporary guests without registration. Request a guest token from **Notary** over GraphQL. Present the returned token to **Socket**, then use an admission ticket to attach to the **Engine** holding the session. A region selects the Socket and Engine for play. The token works across regions.

## Service responsibilities

```mermaid
flowchart TB
    C[Client] -->|Temporary guest token| N[Notary]
    C -->|GET /regions| N
    C -->|Connect with token| S[Socket]
    S -->|PlayerConnected to this socket| C
    S -->|Verify token| N
    S -->|Report presence and request room changes| I[Inspector]
    S -->|PlayerConnects| N
    N -->|PlayerDisconnects to displaced socket| S
    I -->|Room updates and redirects| S
    I -->|Place sessions and reserve seats| E[Engine]
    E -->|Report placement, moves and results| I
    C <-->|Attach and play| E
    S <-->|Gateway stream| E
```


| Decision | Owner |
| --- | --- |
| Accept a control frame, apply size and rate limits, route a request | Socket |
| Register users with Profiles, verify credentials and limit connections | Notary |
| Check room permissions and quota, place or migrate a session | Inspector |
| Accept a ticket, advance a tick, enforce media visibility and move a running session | Engine |

Room membership and attachment are separate. A room can have no active session. During play, the Engine verifies each committed membership change before applying it. A queue delivery alone cannot grant access.

## Database ownership

Each service owns a database. All instances of that service use the same authority for a given key. Sharing a host does not grant access to another service’s records.

```mermaid
flowchart TB
    S[Socket] -->|Project connections| SD[(Socket database)]
    N[Notary] -->|Credentials and global admission| ND[(Notary database)]
    I[Inspector] -->|Rooms and membership| ID[(Inspector database)]
    E[Engine] -->|Recover sessions| ED[(Engine database)]
    I <-->|Placement and admission| P[Scoped procedures]
    E <-->|Lease and fence checks| P
    P -->|Room and player checks, capacity| ID
    P -->|Session index and lease| ED
    I <-->|Publish and consume| Q[(Service queues)]
    E <-->|Publish and consume| Q
    Q -->|Deliver projections| S
    E -->|When enabled| H[(Private recording files)]
```

Placement and fencing procedures run against the original records. A single session operation can check the lease and commit recovery data atomically without exposing snapshot contents to Inspector. Queue readers consume and acknowledge their own deliveries. Only publishers have write access to topics.

In production, keep replicas of regional databases and service queues in separate failure domains within the same region. All Socket regions use the same Notary authority. The standalone development preset has no automatic failover. Each store page describes how it recovers.

All core keys expire. Traceless deployments keep them in memory with persistence disabled. In standard mode, Engine can upload audio, video and gameplay event files with encryption enabled by default. It has no history database. Searchable match history requires the optional Statistics service, which can use ClickHouse and sits outside this catalog. Engine reads `recording.enabled` only at startup. Changes require a restart.

## Reading the messages

The global name is `vN:entity.actionName`. Catalog IDs and generated type names are code symbols. The public WebSocket carries exactly `[name, fields]` as JSON text. A single entity or list belongs under a named key inside the fields object. Service envelopes carry the same name in `type`, and JSON simulation frames use `kind`. GraphQL retains its operation syntax.

```json
["v1:socket.connect",{"token":"synthetic"}]
["v1:player.connected",{"region":"us","player":{"playerId":"guest1","connectionId":"c1"}}]
["v1:media.description",{"stream":2,"description":{"type":"answer","sdp":"v=0..."}}]
["v1:media.candidates",{"stream":2,"candidates":[{"candidate":"candidate:...","sdpMLineIndex":0}]}]
```

A **query** is an HTTP request with an inline result or error. Socket keeps the same name when relaying the request from WebSocket. A **command** asks a queue consumer or a live connection to act. An **event** carries a change, signal or frame. Dashed arrows show replies and internal work without adding message types.

Access is checked separately. For example, `GetQuota` reads the caller’s limits and `DeleteAccount` requires write access. Inspector checks room quota and Notary handles deletion. The GraphQL token request remains a mutation on the wire.

## From temporary access to simulation

The diagram uses logical message names. Games default to compact binary layouts. In Staring Contest, Socket carries admission, attachment and WebRTC signaling. Engine and browser exchange game data directly over WebRTC. The browser sends eye measurements on the unordered `input` channel. The reliable ordered `state` channel carries a one-byte baseline request, an eight-byte reply and two bytes per changed field. A quiet view sends no update.

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Socket
    participant N as Notary
    participant I as Inspector
    participant E as Engine
    C->>N: ListRegions
    N-->>C: Public Socket addresses
    C->>N: IssueGuestToken over GraphQL
    N-->>C: Guest token and expiry
    C->>S: Connect (token only)
    S->>N: VerifyToken
    N-->>S: Verified guest
    S->>I: ReportPresence (connected)
    I-->>S: Control generation
    S->>N: AdmitConnection via PlayerConnects
    N-->>S: Global admission stream opened
    opt User already at the global limit
        N-->>S: ConnectionSuperseded via PlayerDisconnects to oldest connection
        Note over S: Close only that connection and generation
    end
    Note over S: Join connection and user delivery rooms
    S-->>C: PlayerConnected with region and player
    C->>S: CreateRoom
    S->>I: CreateRoom
    I-->>S: Region-prefixed room ID and revision
    S-->>C: Room created
    C->>S: StartSession
    S->>I: StartSession
    I-)E: PlaceSession
    E-)I: PlacementReply
    I-->>S: Session ID and placement status
    S-->>C: Session ready
    C->>S: JoinRoom
    S->>I: JoinRoom
    I-)E: SyncRoomMember (join)
    I-->>S: Ticket after commit
    S-->>C: Admission ticket
    C->>E: Attach
    E-->>C: AttachAck
    C->>E: InputFrame (request baseline)
    E-->>C: StateUpdate (requested snapshot)
    C->>E: InputFrame (game input)
    opt Visible values changed
        E-->>C: StateUpdate (changed fields only)
    end
    opt Client detects a missing baseline or network interruption
        C->>E: InputFrame (request resync)
        E-->>C: StateUpdate (requesting client only)
    end
    C->>S: Disconnect
    S->>I: ReportPresence (closed)
    I-->>S: Closure recorded
```

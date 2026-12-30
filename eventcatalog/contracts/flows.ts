import type { Flow, Step } from './types.ts';

// Named messages are checked against the route registry. Unnamed replies and
// store operations describe decisions without adding synthetic message types.
const request = (type: string, note?: string, actor = 'client'): Step[] => [[actor,'Socket',type,note],['Socket','Inspector',type]];
const reply = (result: string, actor = 'client'): Step[] => [['Inspector','Socket',null,result],['Socket',actor,null,result]];
const projection = (type: string, recipient = 'client'): Step[] => [['Inspector','Socket','DeliverProjection'],['Socket',recipient,type]];
const checkToken: Step[] = [['client','Socket','Connect','Token only'],['Socket','Notary','VerifyToken']];
const identity: Flow[] = [
  {
    id:'GuestToken', name:'Get a temporary guest token',
    summary:'When registration is unavailable, Notary signs a guest token without creating an account.',
    description:'The client explicitly requests temporary access. No username, proof or player ID is accepted. Notary assigns a fresh pseudonymous player ID. Only a later successful connection creates expiring presence and gameplay state.',
    steps:[
      ['client','Notary','IssueGuestToken'],
      ['Notary','Notary',null,'Check availability and rate limit'],
      ['Notary','Notary',null,'Choose temporary player ID and sign guest token'],
      ['Notary','client',null,'Return token, player ID and expiry']
    ]
  },
  {
    id:'GuestTokenRefused', name:'Refuse temporary access',
    summary:'Notary checks the issuance limit before signing a guest token.',
    description:'Wait before retrying after rate-limited. No token, account, connection or seat exists as a result of a refused request. A failed Connect never requests a replacement token automatically.',
    steps:[
      ['client','Notary','IssueGuestToken'],
      ['Notary','Notary',null,'Issuance limit reached'],
      ['Notary','client',null,'rate-limited, no token']
    ]
  },
  {
    id:'GuestConnection', name:'Connect and disconnect',
    summary:'The client supplies a guest token to Connect and ends the connection with Disconnect.',
    description:'Connect accepts only the guest token returned by Notary. A transport loss triggers the same cleanup as Disconnect. Closing a connection preserves a resumable seat.',
    steps:[['client','Socket','Connect'],['Socket','client','PlayerConnected'],['client','Socket','Disconnect']]
  },
  {
    id:'VerifyConnection', name:'Verify a guest and maintain presence',
    summary:'Socket checks the token with Notary before binding any principal.',
    description:'A valid token alone cannot bypass connection limits or a ban. Inspector must accept the connected report before Socket dispatches protected calls. Renewal keeps the binding alive. A delayed close cannot remove a newer generation.',
    steps:[
      ['Socket','Inspector','SocketHeartbeat','Announce private address'], ['Inspector','Socket',null,'Registration renewed'],
      ...checkToken, ['Notary','Notary',null,'Verify signature, purpose and expiry'], ['Notary','NotaryDatabase',null,'Check revocation'],
      ['Notary','Socket',null,'Verified guest identity'],
      ['Socket','Inspector','ReportPresence','Connected with verified player ID and expiry'],
      ['Inspector','InspectorDatabase',null,'Bind guest and advance generation'],
      ['Inspector','Socket',null,'Accept connection generation'],
      ['Socket','Notary','AdmitConnection','Open stream to Notary'],
      ['Notary','Socket',null,'Global admission accepted'],
      ['Socket','SocketDatabase',null,'Write expiring connection'],
      ['Socket','Socket',null,'Join connection and user delivery rooms'],
      ['Socket','client','PlayerConnected','Only the newly admitted socket'],
      ['Socket','Inspector','ReportPresence','Renew current generation'], ['Inspector','Socket',null,'Generation renewed'],
      ['Socket','SocketDatabase',null,'Refresh connection expiry'],
      ['client','Socket','Disconnect'], ['Socket','SocketDatabase',null,'Mark connection closed'],
      ['Socket','Inspector','ReportPresence','Closed'], ['Inspector','Socket',null,'Closure recorded']
    ]
  },
  {
    id:'GlobalConnectionLimit', name:'Replace the oldest connection across regions',
    summary:'A new verified connection displaces only the oldest when the global user limit is full.',
    description:'Each regional Socket holds a private stream to Notary. Admission is serialized for each verified player ID across all regions. The newest connection stays active. The old Socket removes both local subscriptions and reports only the displaced generation closed.',
    steps:[
      ...checkToken, ['Notary','Socket',null,'Verified guest identity'],
      ['Socket','Inspector','ReportPresence','New connection in Europe'],
      ['Inspector','Socket',null,'Regional generation accepted'],
      ['Socket','Notary','AdmitConnection','Europe to Notary'],
      ['Notary','Notary',null,'Verify identity and replace oldest connection atomically'],
      ['Notary','Socket',null,'Open the new European stream'],
      ['Socket','client','PlayerConnected','Only the new European connection'],
      ['Notary','Socket','ConnectionSuperseded','Target old US connection and generation'],
      ['Socket','client',null,'Close old US transport'],
      ['Socket','Inspector','ReportPresence','Close old generation only'],
      ['Inspector','Socket',null,'Old generation closed']
    ]
  },
  {
    id:'ConnectionRefused', name:'Refuse an invalid token',
    summary:'Socket closes the connection before creating presence.',
    description:'Socket rejects an absent token or unexpected data fields locally. Notary rejects an invalid signature, wrong purpose, expired token, revocation or ban. If Notary times out, Socket refuses access. None of these failures create a guest.',
    steps:[...checkToken,['Notary','Socket',null,'Reject token'],['Socket','client',null,'Close without a principal']]
  },
  {
    id:'TokenExpiry', name:'Expire a connection',
    summary:'Socket warns the client, then closes the connection at expiry.',
    description:'The client can disconnect and reconnect with a valid token before the deadline. If the deadline passes, Socket closes the gateway streams. An expired token cannot resume a connection.',
    steps:[
      ['Socket','client','CredentialExpiring'],['Socket','client',null,'Close at expiry'],
      ['Socket','Inspector','ReportPresence','Closed'], ['Inspector','Socket',null,'Closure recorded'], ...checkToken,
      ['Notary','Socket',null,'Token expired'],['Socket','client',null,'Reject reconnect']
    ]
  },
  {
    id:'AccountDeletion', name:'Delete a guest account',
    summary:'Notary removes the connected guest’s data and revokes the token across regions.',
    description:'The request carries an idempotency key and no target ID. Notary removes the guest’s expiring data, and preserves existing claim redirects. The client discards the token on success. A stale token fails verification before any deletion. Member profiles are outside this operation.',
    steps:[
      ['client','Socket','DeleteAccount','Authenticated control connection'],
      ['Socket','Notary','DeleteAccount','Verified caller only'],
      ['Notary','NotaryDatabase',null,'Revoke until expiry and remove guest data'],
      ['Notary','Socket',null,'Deletion confirmed'], ['Socket','client',null,'Deletion confirmed'],
      ['Notary','Socket','CloseConnections','Revoke active bindings'],
      ['Socket','Notary',null,'Close accepted'],
      ['Socket','client',null,'Close matching streams'],
      ['Socket','Inspector','ReportPresence','Closed'],
      ['Inspector','Socket',null,'Closure recorded'],
      ['Inspector','Engine','SyncRoomMember','leave if playing']
    ]
  }
];

const rooms: Flow[] = [
  {
    id:'RoomPlacement', name:'Open a room and start a session',
    summary:'Reserve one compatible owner for a room in the selected region.',
    description:'Ownership and membership are independent. If the Engine refuses placement, Inspector releases the reservation and clears the pending session.',
    steps:[
      ['client','Socket','CreateRoom'], ['Socket','Inspector','CreateRoom'],
      ['Inspector','InspectorDatabase',null,'Reserve quota and create the room'],
      ['Inspector','Socket',null,'Return room and revision'], ['Socket','client',null,'Return room ID'],
      ['client','Socket','StartSession'], ['Socket','Inspector','StartSession'],
      ['Inspector','InspectorDatabase',null,'Lock room for placement'],
      ['Inspector','CoordinationStore',null,'Reserve capacity and create placement'],
      ['Inspector','Engine','PlaceSession'], ['Engine','CoordinationStore',null,'Acquire owner lease'],
      ['Engine','Inspector','PlacementReply'], ...reply('Session ready'),
      ['Inspector','Socket','DeliverProjection'], ['Socket','client','RoomState']
    ]
  },
  {
    id:'JoinAndAttach', name:'Join and attach to a live session',
    summary:'A queued join announces intent. The committed fence grants the seat.',
    description:'If SyncRoomMember arrives before commit, the Engine parks the join. On timeout it refuses the attachment with saga-incomplete. The client can repeat the original request.',
    steps:[
      ['client','Socket','JoinRoom'], ['Socket','Inspector','JoinRoom'],
      ['Inspector','CoordinationStore',null,'Acquire player lock and fence'],
      ['Inspector','Engine','SyncRoomMember','join'], ['Inspector','InspectorDatabase',null,'Reserve quota and commit membership'],
      ['Inspector','CoordinationStore',null,'Commit saga and release player lock'],
      ['Inspector','Socket',null,'Issue ticket bound to the committed fence'], ['Socket','client',null,'Return ticket'],
      ['client','Engine','Attach'], ['Engine','CoordinationStore',null,'Check committed join, fence and lease'],
      ['Engine','client','AttachAck'], ['client','Engine','PingSession','Measure the authenticated WebSocket path'],
      ['Engine','client',null,'Echo requestId on the same stream'], ['client','Engine','InputFrame','Request initial baseline'], ['Engine','client','StateUpdate','Full visible baseline'],
      ['client','Engine','InputFrame','Input changes a visible value'], ['Engine','client','StateUpdate','Changed fields only'],
      ['Engine','Engine',null,'Unchanged view sends no packet']
    ]
  },
  {
    id:'RoomDiscovery', name:'Find a region and inspect a room',
    summary:'The client selects a regional Socket and checks the current room before joining.',
    description:'Notary serves the public directory. Use the room ID prefix for an invitation or select a listed region. Connect to the exact advertised WebSocket URL. Notary checks the current room on access.',
    steps:[
      ['client','Notary','ListRegions','GET /regions'],
      ['Notary','client',null,'Configured default, revision and public Socket addresses'],
      ['client','client',null,'Select another listed region'],
      ['client','Socket','Connect'],['Socket','client','PlayerConnected'],
      ...request('ListRooms','Selected regional Socket and Inspector'),
      ['Inspector','Socket',null,'Room directory'], ['Socket','client',null,'Room choices'],
      ...request('GetRoom'),
      ['Inspector','Socket',null,'Authorized room view'],['Socket','client',null,'Current revision']
    ]
  },
  {
    id:'RoomSettings', name:'Edit room settings and resolve a conflict',
    summary:'The owner refreshes a stale revision before making a new write.',
    description:'Read access allows the caller to inspect the room. A write requires owner permission. A stale revision leaves state unchanged. A retry of the original request retains its idempotency key. A revised edit uses a new key.',
    steps:[
      ...request('UpdateRoom','Old revision'), ['Inspector','Socket',null,'Revision conflict'],
      ['Socket','client',null,'Refresh the view'], ...request('GetRoom'),
      ['Inspector','Socket',null,'Current room'], ['Socket','client',null,'Latest revision'],
      ...request('UpdateRoom','New edit'), ['Inspector','InspectorDatabase',null,'Check write grant and revision'], ...reply('Updated revision'),
      ...projection('RoomState')
    ]
  },
  {
    id:'AdmissionRefused', name:'Reject a join before taking a seat',
    summary:'Inspector enforces quota and room policy before publishing work.',
    description:'A full quota, locked room, room block, unsupported simulation encoding or missing grant stops the join before a player lock. No ticket, seat or room quota is allocated. The client can retry after the condition changes.',
    steps:[
      ...request('GetQuota'),['Inspector','Socket',null,'Current counts and limits'],['Socket','client',null,'Show quota'],
      ...request('JoinRoom'),['Inspector','InspectorDatabase',null,'Read policy, capacity and memberships'],
      ['Inspector','Socket',null,'Quota exhausted'],['Socket','client',null,'Join refused']
    ]
  },
  {
    id:'PlacementRefused', name:'Recover from a refused placement',
    summary:'A failed allocation releases the reservation and reopens the room.',
    description:'A duplicate refusal cannot release a newer reservation. Inspector first verifies the placement request and epoch. If a reply is lost, the reconciler checks the Engine lease before compensating.',
    steps:[
      ...request('StartSession'),['Inspector','InspectorDatabase',null,'Lock room for placement'],
      ['Inspector','CoordinationStore',null,'Reserve capacity'],
      ['Inspector','Engine','PlaceSession'], ['Engine','Inspector','PlacementReply','Refused'],
      ['Inspector','CoordinationStore',null,'Release reservation'],
      ['Inspector','InspectorDatabase',null,'Clear pending session'], ...reply('Placement refused'),
      ...projection('RoomState')
    ]
  },
  {
    id:'RoomRole', name:'Change a player to a spectator',
    summary:'The room owner changes a role and the Engine applies the committed fence.',
    description:'A failed publish leaves the existing role in force. The Engine waits for commit and ignores repeated or older fences. Ordinary views exclude hidden observers.',
    steps:[
      ...request('SetRoomRole','Select spectator role','Owner'),
      ['Inspector','InspectorDatabase',null,'Check owner, revision and viewer capacity'],
      ['Inspector','Engine','SyncRoomMember','regroup'],['Inspector','InspectorDatabase',null,'Update role'],
      ['Inspector','CoordinationStore',null,'Commit regroup fence'], ...reply('Role updated','Owner'),
      ['Engine','CoordinationStore',null,'Read committed role'], ['Engine','Player','SessionRoster'],
      ...projection('RoomMemberChanged','Owner')
    ]
  },
  {
    id:'RoomBlock', name:'Block and unblock a participant',
    summary:'A room block removes membership and prevents a new join until cleared.',
    description:'A kick ends the active seat. The room block independently prevents re-entry. Clearing the block does not restore membership or consume quota. All room blocks end when the room closes.',
    steps:[
      ['Owner','Engine','Kick','Host ends the seat'],['Engine','Player','Detach'],
      ...request('SetRoomBlock','blocked = true','Owner'),['Inspector','Engine','SyncRoomMember','leave because blocked'],
      ['Inspector','InspectorDatabase',null,'Commit block and removal'], ...reply('Player blocked','Owner'),
      ...request('JoinRoom','Retry while blocked','Player'), ['Inspector','Socket',null,'Blocked'],
      ['Socket','Player',null,'Join refused'], ...request('SetRoomBlock','blocked = false','Owner'),
      ['Inspector','InspectorDatabase',null,'Remove room block'], ...reply('Block cleared','Owner')
    ]
  },
  {
    id:'RoomExit', name:'Leave a room and release ownership',
    summary:'Leaving ends membership. The owner can close the room after play ends.',
    description:'A voluntary leave releases the seat and membership quota. A stale leave cannot displace a later join. CloseRoom waits for the active session to finish before releasing the ownership reservation.',
    steps:[
      ...request('LeaveRoom',undefined,'Player'), ['Inspector','Engine','SyncRoomMember','leave'],
      ['Inspector','InspectorDatabase',null,'Commit leave and release quota'], ...reply('Membership ended','Player'),
      ['Engine','CoordinationStore',null,'Check removal fence'], ['Engine','Player','Detach'],
      ...projection('RoomMemberChanged','Owner'),
      ...request('CloseRoom','After the session ends','Owner'),
      ['Inspector','InspectorDatabase',null,'Close room and release ownership'], ...reply('Room closed','Owner'),
      ...projection('RoomState','Owner')
    ]
  }
];

const recovery: Flow[] = [
  {
    id:'ConnectionLoss', name:'Lose a connection while keeping a seat',
    summary:'Other guests in the room can see a disconnect while the seat remains reserved.',
    description:'A voluntary attachment detach and the loss of a control connection are separate events. Socket reports a dropped transport even when the client cannot send Disconnect. Only a committed leave or expiry releases the seat. A newer connection supersedes a delayed close.',
    steps:[
      ['Player','Engine','Detach','Suspend gameplay'],
      ['Player','Socket',null,'Transport lost'], ['Socket','SocketDatabase',null,'Mark connection closed'],
      ['Socket','Inspector','ReportPresence','Closed for this generation'],
      ['Inspector','InspectorDatabase',null,'Check generation and update presence'], ['Inspector','Socket',null,'Closure recorded'],
      ...projection('PresenceChanged','Peer')
    ]
  },
  {
    id:'GrowingRoom', name:'Move a growing session',
    summary:'A compatible target claims the whole session and restores its roster.',
    description:'The two Engine lifelines are different instances. The target must still fit at freeze. If no eligible target can take the session, keep the current owner and existing seats. New joins receive capacity-exhausted with a 30-second retry hint. CapacityAvailable triggers a fresh offer.',
    steps:[
      ['Source','CoordinationStore',null,'Record a ten-second offer'], ['Source','Target','SessionPressure'],
      ['Target','CoordinationStore',null,'Reserve projected capacity and win claim'],
      ['Target','Source','MigrationClaimed'], ['Target','CoordinationStore',null,'Mark ready'],
      ['Source','client','SessionMoving'], ['Source','EngineDatabase',null,'Freeze and commit fenced snapshot'],
      ['Source','CoordinationStore',null,'Hand over lease'],
      ['Target','CoordinationStore',null,'Acquire next epoch'],
      ['Target','EngineDatabase',null,'Restore snapshot and roster'],
      ['Target','Inspector','SessionMoved'], ['Inspector','Socket','DeliverProjection'],
      ['Socket','client','AttachRedirect'], ['client','Target','Attach'], ['Target','client','AttachAck']
    ]
  },
  {
    id:'ResumeSeat', name:'Resume an existing seat',
    summary:'A new control connection can recover a suspended attachment.',
    description:'A reconnect reuses the seat while its resume window remains open. On acceptance the Engine rotates the resume token and drops frames from the previous generation.',
    steps:[
      ['Socket','client','SocketDraining'], ['client','Socket','Disconnect'],
      ['Socket','Inspector','ReportPresence','Close the old generation'], ['Inspector','Socket',null,'Closure recorded'],
      ...checkToken, ['Notary','Socket',null,'Verified identity'],
      ['Socket','Inspector','ReportPresence','Register the new connection'], ['Inspector','Socket',null,'New generation accepted'],
      ['Socket','Notary','AdmitConnection'], ['Notary','Socket',null,'Admission accepted'],
      ['Inspector','Socket','DeliverProjection'], ['Socket','client','RoomState'],
      ['client','Engine','Attach','Present resume token'], ['Engine','client','AttachAck','Rotate generation and token']
    ]
  },
  {
    id:'CapacityWait', name:'Keep a growing room running at capacity',
    summary:'Existing players continue when no target can absorb the whole session.',
    description:'After three seconds Inspector can assign a compatible target on behalf of the fleet. If no target fits, new admissions receive capacity-exhausted with a 30-second retry hint. The source waits for capacity or retries after backoff.',
    steps:[
      ['Source','Inspector','SessionPressure','No compatible target'],
      ...request('JoinRoom'), ['Inspector','Socket',null,'capacity-exhausted'],
      ['Socket','client',null,'Retry after 30 seconds'],
      ['Inspector','Source','CapacityAvailable','Fleet notification'],
      ['Inspector','Inspector','CapacityAvailable','Wake other reconcilers'],
      ['Source','Inspector','SessionPressure','Fresh offer'],
      ['Inspector','CoordinationStore',null,'Reserve target and claim after delay'],
      ['Inspector','Target','ClaimAssigned'], ['Target','Source','MigrationClaimed']
    ]
  },
  {
    id:'MoveAborted', name:'Abort a move before handover',
    summary:'If the reservation no longer fits, the source keeps the lease and the roster.',
    description:'Recheck projected load, media and memory at freeze. A failed check releases the target reservation. An expired offer or late claim cannot move the session. If the lease has already changed, the old owner must stop.',
    steps:[
      ['Source','Target','SessionPressure'],['Target','Source','MigrationClaimed'],
      ['Target','CoordinationStore',null,'Projected load now exceeds reservation'],
      ['Target','CoordinationStore',null,'Release claim and reserved capacity'],
      ['Source','CoordinationStore',null,'Confirm current lease and epoch'],
      ['Source','client','StateUpdate','Continue at the same epoch']
    ]
  },
  {
    id:'LostRedirect', name:'Recover a missing redirect',
    summary:'A seated player can request a new ticket when the move notification is lost.',
    description:'After five seconds without AttachRedirect, call GetSessionTicket. While the move is pending, retry session-moving. After adoption, use the new ticket and resume token. An expired seat requires normal admission.',
    steps:[
      ['Source','client','SessionMoving'], ...request('GetSessionTicket','Redirect missing'),
      ['Inspector','Socket',null,'session-moving'], ['Socket','client',null,'Retry after placement'],
      ['Target','Inspector','SessionMoved'], ...request('GetSessionTicket'),
      ['Inspector','Target','SyncRoomMember','admit existing seat'],
      ['Inspector','CoordinationStore',null,'Commit admission fence'],
      ['Inspector','Socket',null,'Ticket for new epoch'],['Socket','client',null,'Return ticket'],
      ['client','Target','Attach'], ['Target','client','AttachAck']
    ]
  },
  {
    id:'EngineDrain', name:'Drain a retiring Engine',
    summary:'Inspector excludes the draining node before assigning a migration target.',
    description:'A planned shutdown either waits for completion or requests a fenced handover. When no target fits, the source continues under its existing lease. A claimed move follows the same freeze and recovery protocol as a growing room.',
    steps:[
      ['operator','Inspector','DrainEngine'],['Inspector','CoordinationStore',null,'Exclude node from placement'],
      ['Inspector','Source','Drain'],['Inspector','operator',null,'Drain accepted'],
      ['Source','Inspector','MigrateSession'],
      ['Inspector','CoordinationStore',null,'Reserve target and claim immediately'], ['Inspector','Source',null,'Migration accepted'],
      ['Inspector','Target','ClaimAssigned'], ['Target','Source','MigrationClaimed'],
      ['Source','client','SessionMoving'], ['Source','EngineDatabase',null,'Freeze and commit fenced snapshot'],
      ['Source','CoordinationStore',null,'Hand over lease'],
      ['Target','CoordinationStore',null,'Acquire next epoch'],
      ['Target','EngineDatabase',null,'Restore session'], ['Target','Inspector','SessionMoved']
    ]
  },
  {
    id:'EngineRecovery', name:'Recover after an Engine crash',
    summary:'An adopter restores committed state after the former lease expires.',
    description:'The adopter verifies the snapshot and journal before ticking. A failed restore releases the lease for reconciliation. A late report from the former owner cannot finish the recovered session.',
    steps:[
      ['Inspector','CoordinationStore',null,'Confirm expired lease and reserve adopter'],
      ['Inspector','Target','PlaceSession','Adopt'], ['Target','CoordinationStore',null,'Acquire lease at newer epoch'],
      ['Target','EngineDatabase',null,'Restore snapshot, seats and journal'],
      ['Target','Inspector','PlacementReply','Accepted at newer epoch'], ...projection('RoomState'),
      ['Source','Inspector','ReportSessionResult','Stale epoch'], ['Inspector','Source',null,'Reject stale result']
    ]
  }
];

const play: Flow[] = [
  {
    id:'FrameReassembly', name:'Reassemble an oversized frame',
    summary:'The receiver buffers one fragment group per attachment.',
    description:'These arrows show independent transfers over secure UDP. An incomplete older group is discarded when a newer one arrives. Repeated indexes do not append duplicate bytes. Validate the complete inner header before dispatch.',
    steps:[
      ['client','Engine','Fragment','First part of a reliable frame'],
      ['client','Engine','Fragment','Complete the client frame'],
      ['Engine','Engine',null,'Reassemble and check the inner frame'],
      ['Engine','client','Fragment','First part of a large response'],
      ['Engine','client','Fragment','Complete the response']
    ]
  },
  {
    id:'SessionGroups', name:'Change groups and transfer host controls',
    summary:'The Engine applies authorized host decisions at a tick boundary.',
    description:'Each command requires the matching host grant. The Engine refuses unauthorized requests before changing routing. Clients replay visible host events at the authoritative tick. Dissolving a group resets its routing.',
    steps:[
      ['Owner','Engine','CreateGroup'],['Owner','Engine','MoveToGroup','Move a participant'],
      ['Owner','Engine','SetVisibility','Restrict participant visibility'],
      ['Engine','Player','HostEvents'],['Engine','Player','SessionRoster'],
      ['Owner','Engine','DissolveGroup'],['Owner','Engine','TransferHost','Choose the next host'],
      ['Engine','Player','SessionRoster','Updated host']
    ]
  },
  {
    id:'PrivateSessionEvents', name:'Deliver private player and team events',
    summary:'The Engine sends a personal view to one attachment and shares live events only with the current team.',
    description:'Classroom uses a team per breakout room. Engine checks the sender’s drawing grant and board generation. Reliable player-specific updates repair missing strokes and carry the authorized roster. The ten-video page is independent of audio within a team. Neither the teacher nor students receive media outside their current team. These game packets use WebRTC after attachment.',
    steps:[
      ['Engine','Player','AttachAck','Own seat in an open session'],
      ['Player','Engine',null,'Join the lesson on the ordered data channel'],
      ['Engine','Player',null,'Private roster and current whiteboard'],
      ['Owner','Engine',null,'Grant drawing access to this player'],
      ['Player','Engine',null,'Unordered marker segment'],
      ['Engine','Engine',null,'Validate permission and resolve the current team'],
      ['Engine','Peer',null,'Live ink for a teammate'],
      ['Owner','Engine',null,'Move the player to another team'],
      ['Engine','Engine',null,'Revoke old media and discard queued old-room data'],
      ['Engine','Player',null,'New private roster and board history'],
      ['Engine','Peer',null,'Updated roster without the moved player']
    ]
  },
  {
    id:'SimulationRepair', name:'Recover a missing state baseline',
    summary:'A client requests a full update when a delta cannot be applied.',
    description:'On reconnect, an invalid patch or a missing baseline the client requests a fresh view. Only that client receives a full response. In Staring Contest the ordered WebRTC state channel carries the one-byte request and eight-byte reply. The standard envelope uses InputFrame.resync.',
    steps:[
      ['client','client',null,'Network recovers or baseline is invalid'],
      ['client','Engine','InputFrame','Request resync on the state channel (0xff)'],['Engine','client','StateUpdate','Replace the requesting client view atomically'],
      ['Engine','Engine',null,'No new visible values, no packet'],['Engine','client','StateUpdate','Next changed byte only (index and value)']
    ]
  },
  {
    id:'LockstepRepair', name:'Repair a divergent lockstep client',
    summary:'The Engine compares digests at the same tick and restores the client from a snapshot.',
    description:'Pause prediction on Desync. A large snapshot can travel as fragments in either direction on transports that support them. Reassemble and check the digest before replay. A late join can start at the snapshot step.',
    steps:[
      ['Engine','client','TickFrame'],['client','Engine','DigestReport'],
      ['Engine','client','Desync'], ['Engine','client','Fragment','Reassemble oversized snapshot'],
      ['Engine','client','SessionSnapshot','Decode restored inner frame'],
      ['Engine','client','TickFrame','Resume ordered input']
    ]
  },
  {
    id:'FinishSession', name:'End a match',
    summary:'Inspector accepts the final result once and makes the room available again.',
    description:'The same steps apply with recording enabled or disabled. If enabled at Engine startup, a background worker seals audio, video and gameplay events independently of the result. A repeated report cannot end the match twice.',
    steps:[
      ['client','Engine','EndSession'],['Engine','Inspector','ReportSessionResult'],
      ['Inspector','CoordinationStore',null,'Verify epoch'],
      ['Inspector','InspectorDatabase',null,'Clear active session'],
      ['Inspector','Engine',null,'Result accepted'],['Engine','client','SessionEnded'],
      ['Engine','client','Detach'], ['Engine','EngineDatabase',null,'Release lease and delete recovery keys atomically'],
      ...projection('RoomState')
    ]
  }
];
const media: Flow[] = [
  {
    id:'ArchiveMedia', name:'Save a recording file',
    summary:'Engine publishes a ready event for each final media object.',
    description:'The worker optionally transcodes media and applies the configured encryption policy. Acknowledged storage precedes publication on the private API topic.',
    steps:[
      ['Engine','RecordingObjects',null,'Save final media'],
      ['Engine','api','RecordingReady']
    ]
  },
  {
    id:'RecordingFailure', name:'Report a recording failure',
    summary:'Engine reports a terminal failure to the API topic.',
    description:'A worker reports the failed stage and a bounded reason code. The session continues.',
    steps:[['Engine','api','RecordingFailed']]
  },
  {
    id:'MediaSignaling', name:'Negotiate a WebRTC connection',
    summary:'Socket relays signaling while the Engine authorizes the peer.',
    description:'An invalid first ticket stops negotiation. Later candidates belong to the same signaling stream. Socket never logs descriptions or candidate addresses. Media packets flow between the client and the Engine.',
    steps:[
      ['client','Socket','MediaDescription','description with offer and ticket'],['Socket','Engine','MediaDescription','description'],
      ['Engine','Socket','MediaDescription','description with answer'],['Socket','client','MediaDescription','description'],
      ['client','Socket','MediaCandidates','candidate batch'],['Socket','Engine','MediaCandidates','candidate batch'],
      ['Engine','Socket','MediaCandidates','candidate batch'],['Socket','client','MediaCandidates','candidate batch'],
      ['client','Socket','StopMedia'],['Socket','Engine','StopMedia']
    ]
  },
  {
    id:'TrackLifecycle', name:'Publish, subscribe and remove a track',
    summary:'The Engine filters subscriptions against visibility, mute and bandwidth rules.',
    description:'A refused track produces a private notice. Other media and the simulation continue. Unpublishing ends every matching subscription and releases the budget.',
    steps:[
      ['Player','Engine','SetTrackPublication','publish'],['Peer','Engine','SetSubscriptions'],
      ['Engine','Peer','TrackChanged','added'],['Engine','Player','LayerRequest'],
      ['Owner','Engine','SetMute','Mute the publisher’s video'],['Engine','Player','MediaNotice','Video publication paused'],
      ['Player','Engine','SetTrackPublication','publish over quota'],['Engine','Player','MediaNotice','Track refused'],
      ['Player','Engine','SetTrackPublication','unpublish'],['Engine','Peer','TrackChanged','removed']
    ]
  },
  {
    id:'MediaLoss', name:'Recover video after packet loss',
    summary:'A receiver requests a fresh keyframe through the Engine.',
    description:'This path uses the binary media adapter. The Engine selects compatible codecs, checks the subscription and combines repeated requests. A receiver can respond to a client-originated or Engine-originated loss report.',
    steps:[
      ['Player','Engine','MediaCapabilities'],['Peer','Engine','MediaCapabilities'],
      ['Player','Engine','SetTrackPublication','publish'],['Peer','Engine','SetSubscriptions'],
      ['Engine','Peer','TrackChanged','added'], ['Peer','Engine','KeyframeRequest'],
      ['Engine','Player','KeyframeRequest'],['Player','Engine',null,'Send fresh video frame'],
      ['Engine','Peer',null,'Forward authorized video']
    ]
  }
];

const sections = {
  'Guest access': identity,
  'Rooms and admission': rooms,
  'Session and gameplay': play,
  'Capacity and recovery': recovery,
  'Media': media
};
export const flows = Object.entries(sections).flatMap(([section,items]) => items.map(flow => ({section,...flow})));

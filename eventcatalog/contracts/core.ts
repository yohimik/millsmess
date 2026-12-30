import type { Fields, Hop, Message, ObjectSchema, Schema } from './types.ts';

// The four-service profile. All wire objects are closed. A trailing ? denotes an optional field.
export const services: Record<string, string> = {
  Socket: 'Accepts connections on one configurable WebSocket path, routes calls and relays projections and game traffic.',
  Notary: 'Handles registration, signs and verifies credentials, publishes the region directory and controls global connections.',
  Inspector: 'Controls room membership, roles, quotas, session placement and growing-room moves.',
  Engine: 'Runs the authoritative simulation, manages attachments and media, and moves whole sessions under pressure.'
};
export const entities = {
  Room: 'Inspector keeps the lobby, its owner and membership across successive sessions. Membership alone does not grant a seat. A zero maxPlayers means no fixed cap when the game allows it.',
  Session: 'One run in a room. Exactly one Engine may advance the tick under the current lease and epoch. Private game events target one player or members of one team. The server resolves membership before sending.',
  SessionPlayer: 'An admitted player or viewer. Open sessions page membership outside the attachment acknowledgement. A reconnect replaces the attachment generation while preserving the seat.',
  GameProfile: 'Admission uses the declared simulation encoding, tick and send rates, capacity and move policy.',
};

const str = (maxLength: number, pattern?: string): Extract<Schema, {type: "string"}> => ({ type: 'string', minLength: 1, maxLength, ...(pattern && { pattern }) });
const literal = (value: string | number): Schema => typeof value === 'string'
  ? { type: 'string', const: value } : { type: 'integer', const: value };
const choice = (...values: string[]): Schema => ({ type: 'string', enum: values });
const int = (minimum: number, maximum: number): Schema => ({ type: 'integer', minimum, maximum });
const ref = (name: string) => ({ $ref: '#/$defs/' + name });
const list = (items: Schema, maxItems: number, minItems = 0): Schema => ({ type: 'array', items, minItems, maxItems });
function closed(fields: Fields): ObjectSchema {
  const properties: Fields = {}, required: string[] = [];
  for (const [field, value] of Object.entries(fields)) {
    const name = field.replace(/\?$/, '');
    if (name in properties) throw new Error('Duplicate field ' + name);
    properties[name] = value;
    if (field === name) required.push(name);
  }
  return { type: 'object', additionalProperties: false, properties, required };
}
// Generate the decimal upper bound without comparing rounded JavaScript numbers.
const maxCounter = '9223372036854775807';
const prefixes = Array.from(maxCounter, (digit, i) => {
  const low = i === 0 ? 1 : 0;
  if (Number(digit) <= low) return '';
  const high = Number(digit) - 1;
  return maxCounter.slice(0,i) + (low === high ? low : '[' + low + '-' + high + ']') + '[0-9]{' + (18-i) + '}';
}).filter(Boolean);
// The wire alphabet is shared. Each domain has its own generated type.
export const label = str(128, '^[a-zA-Z0-9][a-zA-Z0-9_-]*$');
export const identifiers = {
  ClaimID: label,
  ClientBuildID: label,
  ClusterID: label,
  ConnectionID: label,
  CorrelationID: label,
  Cursor: label,
  EngineID: label,
  GameBuildID: label,
  GameID: label,
  GroupID: label,
  IdempotencyKey: label,
  MediaSourceID: label,
  MessageID: label,
  OfferID: label,
  PlayerID: label,
  ProducerID: label,
  ProfileID: label,
  QueueKey: label,
  RecordingID: label,
  RegionID: label,
  RoomID: label,
  SagaID: label,
  SessionID: label,
  SocketID: label,
  TrackID: label,
  FragmentGroupID: int(0,4294967295),
};
const identifier = (name: keyof typeof identifiers) => ref(name);
const counter = ref('Counter'), time = ref('Timestamp'), digest = ref('Digest');
const bytes = ref('Bytes'), flag: Schema = { type: 'boolean' }, token = str(4096);
const role = ref('Role'), encoding = ref('SimulationEncoding'), rate = int(1,128);
const seat = int(0,4294967295), byte = int(0,255), revision = { revision: counter };
const session = { sessionId: identifier('SessionID') }, room = { roomId: identifier('RoomID') }, player = { playerId: identifier('PlayerID') };
const owner = { ...session, engineId: identifier('EngineID'), ownerEpoch: counter };
const write = { idempotencyKey: identifier('IdempotencyKey') }, change = { ...write, ...room };
const build = { gameId: identifier('GameID'), gameBuild: identifier('GameBuildID') };
const attachmentProtocol = { protocol: literal(1), supported: list(int(1,65535),16,1), schemaHash: digest, clientBuild: identifier('ClientBuildID') };
const encodings = list(encoding,2,1);
const result = { finalState: choice('ended','failed','faulted'), resultDigest: digest };
const capacity = { capacityUnits: int(1,10000000), egressMbps: int(1,1000000), mediaUnits: int(0,10000000), memoryBytes: counter };
const move = { ...session, claimId: identifier('ClaimID'), sourceEngineId: identifier('EngineID'), targetEngineId: identifier('EngineID') };
const track = { trackId: identifier('TrackID'), kind: choice('audio','video'), codec: label };
const definitions: Fields = {
  ConnectedPlayer: closed({ ...player, connectionId:identifier('ConnectionID') }),
  MediaSDP: closed({type:choice('offer','answer'), sdp:str(49152), 'source?':identifier('MediaSourceID')}),
  ICECandidate: closed({candidate:str(2048), 'sdpMid?':str(256), 'sdpMLineIndex?':int(0,65535), 'usernameFragment?':str(256)}),
  ...identifiers,
  Counter: str(19, '^(0|[1-9][0-9]{0,17}|' + prefixes.join('|') + '|' + maxCounter + ')$'),
  Digest: str(32, '^[0-9a-f]{32}$'),
  Timestamp: { ...str(24, '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-5][0-9]\\.[0-9]{3}Z$'), format: 'date-time' },
  Bytes: str(349528, '^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/][AQgw]==|[A-Za-z0-9+/]{2}[AEIMQUYcgkosw048]=)?$'),
  Role: choice('player','spectator','observer'),
  SimulationEncoding: choice('binary','json'),
  Lane: choice('reliable-ordered','reliable-unordered','unreliable-sequenced'),
  RoomSettings: closed({ visibility: choice('public','unlisted'), maxPlayers: int(0,4294967295), maxSpectators: int(0,256) }),
  Room: closed({ ...room, profileId:identifier('ProfileID'), ownerProfileId:identifier('ProfileID'), regionId:identifier('RegionID'), gameId:identifier('GameID'), settings:ref('RoomSettings'), state:choice('open','locked','closed'), ...revision, 'sessionId?':identifier('SessionID') }),
  GameProfile: closed({ ...build, simulationEncoding:encoding, tickRate:rate, sendRate:rate, migratable:flag, maxPlayers: int(0,4294967295) }),
  Session: closed({ ...owner, ...room, ...build, tick:counter, state:choice('allocating','loading','active','suspended','moving','ending','ended','failed','faulted') }),
  SessionPlayer: closed({ ...player, role, host:flag, 'seat?':seat, 'viewerIndex?':seat, generation:counter, joinedAtTick:counter }),
  SessionTransport: choice('websocket','tcp','udp','webrtc-ordered','webrtc-unordered'),
  LaneBinding: closed({ lane:ref('Lane'), mtu:int(256,65535), transport:choice('websocket','tcp','udp','webrtc-datachannel') }),
  InputEntry: closed({ tickBack:byte, payload:bytes }),
  Ack: closed({ ackSequence:counter, ackBits:int(0,4294967295) }),
  StateAck: closed({ ackSequence:counter, ackBits:int(0,4294967295), ackInputSequence:counter, inputLead:int(-128,127), droppedInputs:byte }),
  HostEvent: closed({ tick:counter, kind:label, payload:bytes }),
};
export const schema = {
  $schema:'http://json-schema.org/draft-07/schema#',
  $id:'https://millsmess.invalid/contracts/core/1.0.0/schema.json',
  $defs:definitions
};
// Catalog IDs are stable code symbols. The name is the global dispatch key.
export const names = {
  IssueGuestToken: 'v1:guest.issueToken',
  Connect: 'v1:socket.connect',
  PlayerConnected: 'v1:player.connected',
  Disconnect: 'v1:socket.disconnect',
  ListRegions: 'v1:region.list',
  SocketDraining: 'v1:socket.draining',
  CredentialExpiring: 'v1:credential.expiring',
  VerifyToken: 'v1:token.verify',
  AdmitConnection: 'v1:connection.admit',
  ConnectionSuperseded: 'v1:connection.superseded',
  ReportPresence: 'v1:presence.report',
  SocketHeartbeat: 'v1:socket.heartbeat',
  CloseConnections: 'v1:socket.closeConnections',
  DeleteAccount: 'v1:account.delete',
  GetQuota: 'v1:quota.get',
  ListRooms: 'v1:room.list',
  GetRoom: 'v1:room.get',
  CreateRoom: 'v1:room.create',
  UpdateRoom: 'v1:room.update',
  CloseRoom: 'v1:room.close',
  JoinRoom: 'v1:room.join',
  LeaveRoom: 'v1:room.leave',
  SetRoomRole: 'v1:room.setRole',
  SetRoomBlock: 'v1:room.setBlock',
  StartSession: 'v1:session.start',
  GetSessionTicket: 'v1:session.getTicket',
  SyncRoomMember: 'v1:room.syncMember',
  PlaceSession: 'v1:session.place',
  PlacementReply: 'v1:placement.reply',
  DrainEngine: 'v1:engine.drain',
  Drain: 'v1:engine.drainRequested',
  MigrateSession: 'v1:session.migrate',
  ReportSessionResult: 'v1:session.reportResult',
  SessionPressure: 'v1:session.pressure',
  ClaimAssigned: 'v1:claim.assigned',
  CapacityAvailable: 'v1:capacity.available',
  MigrationClaimed: 'v1:migration.claimed',
  SessionMoved: 'v1:session.moved',
  RoomState: 'v1:room.state',
  RoomMemberChanged: 'v1:room.memberChanged',
  PresenceChanged: 'v1:presence.changed',
  AttachRedirect: 'v1:session.attachRedirect',
  RecordingReady: 'v1:recording.ready',
  RecordingFailed: 'v1:recording.failed',
  DeliverProjection: 'v1:projection.deliver',
  PingSession: 'v1:session.ping',
  Attach: 'v1:session.attach',
  AttachAck: 'v1:session.attachAck',
  Detach: 'v1:session.detach',
  HostEvents: 'v1:host.events',
  Desync: 'v1:session.desync',
  SessionMoving: 'v1:session.moving',
  SessionRoster: 'v1:session.roster',
  SessionEnded: 'v1:session.ended',
  MediaDescription: 'v1:media.description',
  MediaCandidates: 'v1:media.candidates',
  StopMedia: 'v1:media.stop',
  CreateGroup: 'v1:group.create',
  MoveToGroup: 'v1:group.move',
  DissolveGroup: 'v1:group.dissolve',
  SetMute: 'v1:media.setMute',
  SetVisibility: 'v1:player.setVisibility',
  Kick: 'v1:player.kick',
  EndSession: 'v1:session.end',
  TransferHost: 'v1:host.transfer',
  SetTrackPublication: 'v1:track.setPublication',
  SetSubscriptions: 'v1:media.setSubscriptions',
  TrackChanged: 'v1:track.changed',
  MediaNotice: 'v1:media.notice',
  LayerRequest: 'v1:media.requestLayer',
  KeyframeRequest: 'v1:media.requestKeyframe',
  MediaCapabilities: 'v1:media.capabilities',
  InputFrame: 'v1:simulation.input',
  StateUpdate: 'v1:simulation.stateUpdate',
  TickFrame: 'v1:simulation.tick',
  DigestReport: 'v1:simulation.reportDigest',
  SessionSnapshot: 'v1:session.snapshot',
  Fragment: 'v1:simulation.fragment',
} as const;
export const messages: Message[] = [];
const common = { version:literal('1.0.0'), occurredAt:time, correlationId:identifier('CorrelationID') };
const queue = { regionId:identifier('RegionID'), producerId:identifier('ProducerID'), producerIncarnation:counter, key:identifier('QueueKey'), hop:int(0,3), expiresAt:time };
const saga = { sagaId:identifier('SagaID'), fence:counter };
const frame = { generation:counter, sequence:counter, tick:counter };
const work = ['EngineInbox','InspectorWork','Fleet','SocketTopic','RecordingTopic'];
const routes = {
  public: [['client','Socket','Control']],
  inspector: [['client','Socket','Control'],['Socket','Inspector','Placement']],
  placement: [['Socket','Inspector','Placement']],
  lifecycle: [['Engine','Inspector','Placement']],
  inbox: [['Inspector','Engine','EngineInbox']],
  work: [['Engine','Inspector','InspectorWork']],
  projections: [['Socket','client','Control']],
  attachment: [['client','Engine','Session']],
  stream: [['client','Engine','Simulation']]
} satisfies Record<string, Hop[]>;
const reverse = (steps: Hop[]): Hop[] => steps.toReversed().map(([a,b,c]) => [b,a,c]);
const both = (steps: Hop[]) => [...steps,...reverse(steps)];
const outbound = reverse(routes.attachment);
const push = reverse(routes.public);
type Declaration = [id: keyof typeof names, path: keyof typeof routes | Hop[], fields: Fields | Fields[],
  summary: string, semantics: string, extra?: Fields];
function message(kind: Message['kind'], ...[id, path, fields, summary, semantics, extra = {}]: Declaration): Message {
  const hops = typeof path === 'string' ? routes[path] : path;
  const channel = hops[0][2];
  const delivery = work.includes(channel) ? 'queue' : channel === 'Simulation' ? 'frame' : 'control';
  const name = names[id];
  const data = ref(id+'Data');
  const envelope: Fields = delivery === 'frame' ? { lane:ref('Lane'), kind:literal(name), ...frame }
    : { messageId:identifier('MessageID'), type:literal(name), ...common, ...(delivery === 'queue' && queue) };
  if (definitions[id] || definitions[id+'Data']) throw new Error('Duplicate declaration '+id);
  definitions[id+'Data'] = Array.isArray(fields) ? { oneOf:fields.map(closed) } : closed(fields);
  definitions[id] = closed({ ...envelope, ...extra, data });
  const entry: Message = { id, name, kind, version:'1.0.0', hops, delivery, summary, semantics };
  messages.push(entry);
  return entry;
}
const command = (...args: Declaration) => message('commands', ...args);
const query = (...args: Declaration) => message('queries', ...args);
const event = (...args: Declaration) => message('events', ...args);

// Named GraphQL operations use the HTTP request body, without a Socket envelope.
const accessToken = str(4096, '^\\S+$');
definitions.GuestAccess = closed({ playerId:identifier('PlayerID'), token:accessToken, expiresAt:time });
definitions.IssueGuestToken = closed({
  operationName:literal('IssueGuestToken'),
  query:literal('mutation IssueGuestToken { issueGuestToken { playerId token expiresAt } }')
});
messages.push({
  id:'IssueGuestToken', name:names.IssueGuestToken, kind:'queries', version:'1.0.0', hops:[['client','Notary','GraphQL']],
  delivery:'graphql', summary:'Request a temporary guest token without registration.',
  semantics:'Available when the registration service is absent or unreachable. Check the issuance limit, choose a fresh random player ID and sign a guest token. Accept no identity, username or role from the caller. Create no account or guest record. A failed request grants no access.'
});

// Socket receives only an existing access token. Engine negotiation stays at Attach.
command('Connect','public',{ token:accessToken },
  'Open a Socket connection with a guest token issued by Notary.',
  'Forward the token to Notary through VerifyToken. Require accepted regional presence and global admission after successful verification. Reject missing, expired, revoked or unsupported tokens. A failed connection never registers a new identity.');
event('PlayerConnected',push,{region:identifier('RegionID'),player:ref('ConnectedPlayer')},
  'Report the selected region and authenticated player to the newly admitted socket.',
  'Send once after global admission and both local room joins, before handling other commands. Only this socket receives the event. Never include a token or send it to other tabs. A refused connection receives no event.');
event('Disconnect','public',{},
  'Close the current connection.', 'Socket closes the local streams and reports the current connection ID and generation as closed to Inspector. Use the same cleanup on transport loss or timeout. Repeated closes have no effect on a newer connection. Keep the identity and any resumable seat.');
query('ListRegions',[['client','Notary','Discovery']],{},'List configured regions and the default region.', 'GET /regions on Notary returns public Socket URLs before Connect. The first two digits of a room ID select its region, 00 for US and 01 for Europe. Never expose private service addresses.');
event('SocketDraining',push,{ deadline:time },'Warn clients before Socket maintenance.', 'Reconnect through another Socket in the same region and rebind memberships before expiry.');
event('CredentialExpiring',push,{ expiresAt:time },'Warn that the credential will expire soon.', 'Socket sends this notice five minutes before expiry. Expiry closes the connection and its gateway streams.');
query('VerifyToken',[['Socket','Notary','TokenVerification']],{ token:accessToken },'Ask Notary to verify a guest token for WebSocket.',
  'Socket uses the private endpoint for every Connect and reconnect. Notary accepts only guest access tokens. It checks signature, purpose, expiry, revocation and any temporary ban. Failed verification grants no access.');
query('AdmitConnection',[['Socket','Notary','PlayerConnects']],{connectionId:identifier('ConnectionID'),generation:counter,token:accessToken},
  'Admit one verified connection across all regions.', 'Notary verifies the token and orders active connections per principal. Accept the new connection and evict the oldest if the global limit is exceeded. Keep the private response open until disconnect, expiry or eviction. Never log the token.');
event('ConnectionSuperseded',[['Notary','Socket','PlayerDisconnects']],{connectionId:identifier('ConnectionID'),generation:counter},
  'Disconnect the oldest active connection for a user.', 'Send only on the displaced connection’s private stream. Match both connection ID and generation, leave both local delivery rooms and close the transport. A late close cannot affect the replacement.');
query('ReportPresence','placement',{ connectionId:identifier('ConnectionID'), socketId:identifier('SocketID'), 'playerId?':identifier('PlayerID'), 'expiresAt?':time, 'generation?':counter, roomIds:list(identifier('RoomID'),256), state:choice('connected','renew','closed') },
  'Bind a control generation or renew memberships.', 'Only the trusted Socket supplies the Notary-verified playerId and expiresAt on connected. Inspector never receives a token. The first accepted report establishes the connection generation. Global admission replaces the oldest active connection when necessary. For renew and closed, match both the connection ID and generation. Ignore stale closes.');
query('SocketHeartbeat','placement',{ socketId:identifier('SocketID'), deliveryAddress:str(256), mode:choice('traceless','standard') },
  'Refresh a Socket instance and its private delivery address.', 'Refresh every twenty seconds. An expired instance cannot receive new projection traffic.');
query('CloseConnections',[['Notary','Socket','AccountAccess']],{ socketId:identifier('SocketID'), ...player, reason:choice('revoked','banned') },
  'Disconnect a revoked or temporarily banned principal.', 'Only Notary may request a close. Socket closes matching local connections and leaves direct attachments to the membership removal path.');
query('DeleteAccount',[['client','Socket','Control'],['Socket','Notary','AccountAccess']],write,'Delete the authenticated guest’s account data and revoke access.',
  'Send on the verified control connection. Notary uses the verified caller only. Remove expiring guest data, preserve existing claim redirects and revoke the token across regions until expiry. Return the deletion result before closing bound connections. A temporary guest has no registered profile. This operation never deletes a member profile.');
query('GetQuota','inspector',{},'Get the caller’s current room limits and usage.',
  'Use the verified connection. Count reservations across connections and regions.');

// Rooms
query('ListRooms','inspector',{ 'gameId?':identifier('GameID'), 'cursor?':identifier('Cursor'), limit:int(1,100) },'Browse public rooms in the connected region.', 'The directory may lag. Only the authoritative join checks capacity and room state.');
query('GetRoom','inspector',room,'Read the current authorized room view.', 'Refresh a stale projection before editing settings. Hidden observers are excluded from ordinary views.');
query('CreateRoom','inspector',{ ...write, gameId:identifier('GameID'), regionId:identifier('RegionID'), settings:ref('RoomSettings') },'Reserve ownership and create a room.', 'Inspector derives the owner from the caller. Reserve quota before creation and release it on failure. Default roomId is 00 (US) or 01 (Europe) followed immediately by eight uppercase Base32 characters. Preserve leading zeros.');
query('UpdateRoom','inspector',{ ...change, settings:ref('RoomSettings'), expectedRevision:counter },'Change room settings at the expected revision.', 'Only the owner may edit. A stale revision must be refreshed before a different update is submitted.');
query('CloseRoom','inspector',change,'Close a room after the active session finishes.', 'Release reservations and room quotas. Never reassign the same room ID to a later room.');
query('JoinRoom','inspector',{ ...change, role, 'simulationEncodings?':encodings },'Bind the caller to a room and reserve a seat if active.', 'Check encoding (binary by default), capacity and blocks before committing. A running session requires the fenced SyncRoomMember join. Issue a ticket only after commit.');
query('LeaveRoom','inspector',change,'End a room membership and release its quota.', 'Queue SyncRoomMember with action leave for an active session. Commit the leave before releasing the player lock.');
query('SetRoomRole','inspector',{ ...change, ...player, role, expectedRevision:counter },'Change a guest’s role in the room.', 'Verify owner rights and revision. Apply a role change in a running session through SyncRoomMember with action regroup.');
query('SetRoomBlock','inspector',{ ...change, ...player, blocked:flag },
  'Block or unblock a player in one room.',
  'Require the room owner. Setting blocked to true removes current membership and prevents re-entry. Setting it to false clears the block without restoring membership. Blocks expire with the room.');
query('StartSession','inspector',change,'Start the room’s single active session.', 'Lock the room, reserve capacity and enqueue PlaceSession. Compensate a refused placement before clearing the pending session.');
query('GetSessionTicket','inspector',{ ...change, 'simulationEncodings?':encodings },'Issue a ticket to a guest who already joined the room.', 'Check encoding (binary by default) and require a current lease. During migration return session-moving. Preserve an existing seat when the room has no growth capacity.');

// Unordered work and room projections
const epoch = { ownerEpoch:counter };
const memberWork = { ...session, ...room, ...player, connectionId:identifier('ConnectionID'), controlGeneration:counter };
command('SyncRoomMember','inbox',[
  { ...memberWork, action:choice('join','admit','regroup'), role },
  { ...memberWork, action:literal('leave'), reason:choice('left','blocked','banned','revoked') }
], 'Apply a fenced membership change on the Engine.',
  'Park pending work for up to six seconds. Apply join, admit or regroup only at the committed role and fence. For leave, verify the removal against the room entry or tombstone. Ignore superseded fences. A delayed leave cannot remove a newer seat.',{ ...epoch, ...saga });
command('PlaceSession','inbox',{ ...room, ...session, engineId:identifier('EngineID'), mode:choice('allocate','adopt'), profile:ref('GameProfile') },
  'Allocate or adopt one session on the selected Engine.', 'Acquire the lease before ticking. For adoption restore the latest committed snapshot and journal under the new epoch.',epoch).result='PlacementReply';
event('PlacementReply','work',{ requestId:identifier('MessageID'), ...session, engineId:identifier('EngineID'), accepted:flag, 'reason?':label },
  'Report the outcome of an Engine placement.', 'Inspector verifies the holder and epoch against the session index. Release the reservation on a refused allocation.',epoch);
query('DrainEngine',[['operator','Inspector','Placement']],{ engineId:identifier('EngineID'), budgetSeconds:int(1,86400) },
  'Stop placement on a retiring node.', 'The operator asks Inspector to exclude the Engine and enqueue a drain for its current incarnation.');
command('Drain','inbox',{ engineId:identifier('EngineID'), deadline:time },
  'Finish or migrate the sessions of a draining Engine.', 'Stop accepting placements. Drain open media segments and finish a claimed move before a planned handoff.');
query('MigrateSession','lifecycle',{ ...session, engineId:identifier('EngineID'), epoch:counter },'Request a target before a planned Engine shutdown.', 'Inspector verifies the source incarnation. If there is no capacity the current owner retains its lease and continues running.');
query('ReportSessionResult','lifecycle',{ ...session, engineId:identifier('EngineID'), epoch:counter, ...result },
  'Commit a terminal result at the current epoch.', 'Inspector rejects a stale epoch. Clear the active session once and retry the same final report after a timeout. No points are calculated.');
event('SessionPressure',[['Engine','Engine','Fleet'],['Engine','Inspector','Fleet']],{
  ...session, offerId:identifier('OfferID'), sourceEngineId:identifier('EngineID'), weight:counter, projectedWeight:counter, growth:counter,
  ...capacity, relayAllocations:int(0,65535), snapshotBytes:counter, durabilityClass:label,
  excluded:list(identifier('EngineID'),256), offerUntil:time, ...build, artifactKind:label, transports:list(label,4,1),
  mediaCapabilities:list(label,16), capacityClass:label, maxTickRate:rate, 'clusterId?':identifier('ClusterID'), extensions:list(label,64)
},'Offer a growing session to compatible Engines.', 'The source records an offer before broadcasting. A target checks projected capacity including media. The first valid claim in the session index wins.',epoch);
event('ClaimAssigned','inbox',move,'Assign an unclaimed offer to a compatible target.', 'After three seconds the reconciler can reserve capacity and claim on behalf of an Engine. The target checks the recorded claim before preparing.',epoch);
event('CapacityAvailable',[['Inspector','Engine','Fleet'],['Inspector','Inspector','Fleet']],{ engineId:identifier('EngineID'), ...capacity },
  'Wake bound sessions when capacity becomes available.', 'Re-offer immediately or on the next backoff if the hint was lost. This signal never grants ownership.');
event('MigrationClaimed',[['Engine','Engine','EngineInbox']],move,
  'Tell the source that a target claimed its offer.', 'Verify the claim in the index. Wait for readiness and recheck the reservation before freezing the source.',epoch);
event('SessionMoved','work',{ ...move, resumedTick:counter },
  'Confirm adoption after the target resumes ticking.', 'Inspector checks the new holder and epoch before issuing fresh redirects. A stale delivery must never change routing.',epoch);
event('RoomState','projections',{ room:ref('Room'), 'holderEngineId?':identifier('EngineID'), 'ownerEpoch?':counter },
  'Refresh a room view and the Socket routing cache.', 'Apply only a newer revision. A cached holder helps route resume attempts but cannot give a client authority.');
event('RoomMemberChanged','projections',{ ...room, ...player, ...revision, action:choice('joined','left','updated'), role },
  'Refresh the visible roster after a membership change.', 'Restrict fanout to room participants. Fetch GetRoom if revisions skip or arrive out of order.');
event('PresenceChanged','projections',{ ...room, ...player, ...revision, connected:flag },
  'Show guests in the room a connectivity change.', 'A client may disconnect while retaining its seat. This update cannot add or remove a membership.');
event('AttachRedirect','projections',{ ...room, ...owner, claimId:identifier('ClaimID'), ticket:token, attachmentSecret:bytes, addresses:list(str(256),8,1) },
  'Send a fresh ticket to one player after a move.', 'Scope the projection to the player. Reattach at the new epoch or use GetSessionTicket if the redirect is lost. Never log the secret.');
// Only DeliverProjection goes on the queue. Its inner payload keeps the control envelope.
export const projections: (keyof typeof names)[] = ['RoomState','RoomMemberChanged','PresenceChanged','AttachRedirect'];
const recording = { ...room, ...session, recordingId:identifier('RecordingID') };
event('RecordingReady',[['Engine','api','RecordingTopic']],{
  ...recording, ...player, startedAt:time, kind:choice('audio','video','media'), container:label, transcoded:flag, 'encrypted?':flag,
  objectKey:str(1025), 'bucket?':str(222), sizeBytes:counter, sha256:str(64,'^[0-9a-f]{64}$')
},'Announce a stored media file.', 'Emit after object creation succeeds, including an identical retry. Native tracks produce separate events. With FFmpeg only the final output qualifies. Size and SHA-256 describe stored bytes. The encrypted flag indicates an MME1 envelope and defaults to true for older events. No playback grant is implied.');
event('RecordingFailed',[['Engine','api','RecordingTopic']],{
  ...recording, 'playerId?':identifier('PlayerID'), 'startedAt?':time, 'objectKey?':str(1025),
  stage:choice('capture','transcode','upload','history'),
  reason:choice('key-wrap','capture-gap','queue-full','empty-track','encode-failed','invalid-path','write-failed')
},'Report a terminal recording failure.', 'Report a failed capture, transcode, media write or history write once retries end. A partial recording can also have ready files. The event excludes credentials, raw errors and media.');
event('DeliverProjection',[['Inspector','Socket','SocketTopic']],{
  socketId:identifier('SocketID'), ...room, 'playerId?':identifier('PlayerID'), projectionType:choice(...projections.map(id => names[id])), ...revision, body:bytes
},'Deliver an encoded room projection to one Socket.', 'Check the producer and destination before decoding the body. Deliver only to matching local room participants and honor any narrower player target.');

// Attachment and host controls
command('PingSession','attachment',{},'Measure the attached WebSocket round trip.', 'Return requestId over the same authenticated session stream. This probe changes no simulation state. Native and WebRTC paths echo a five-byte probe directly.');
command('Attach','attachment',{ ...attachmentProtocol, 'transport?':ref('SessionTransport'), simulationEncodings:encodings, nextInputSequence:counter, 'ticket?':token, 'resumeToken?':token },
  'Attach over a direct transport or the Socket gateway.', 'Select a session transport independently of encoding. Omit transport for the game default. Present a ticket, a resume token or both. Verify the saga before allocating transport state. A resume rotates the generation and token.').result='AttachAck';
if (!('properties' in definitions.AttachData)) throw Error('Expected AttachData object');
definitions.AttachData.anyOf = ['ticket','resumeToken'].map(key => ({ properties:{ [key]:{} }, required:[key] }));
event('AttachAck',outbound,{ 'transportKey?':bytes, 'nativeAddress?':str(256), requestId:identifier('MessageID'), protocol:literal(1), ...epoch, generation:counter, serverTick:counter,
  tickRate:rate, sendRate:rate, simulationEncoding:encoding, lanes:list(ref('LaneBinding'),3,1), snapshotSchemaHash:digest,
  syncModel:choice('server-authoritative','lockstep'), role:literal('predicted'), seed:counter, roster:list(ref('SessionPlayer'),576), options:bytes, resumeToken:token },
  'Establish a generation, clock and recovery token.', 'A native attachment receives a fresh confidential transportKey over the authenticated control link. Never log it. Drop frames from earlier generations. Keep the token secret and reset per-lane sequences, preserving the input sequence. For compact games verify the layout hash and request the initial baseline on the negotiated state channel. sendRate limits how often changes can arrive.');
event('Detach',both(routes.attachment),{ reason:label },'Close one attachment.', 'A transport loss can retain a seat for the resume window. A committed leave is terminal.');
event('HostEvents',outbound,{ tick:counter, events:list(ref('HostEvent'),256,1) },'Deliver visible host decisions before a state update.', 'Replay events at their authoritative ticks. Engine filters private events by player ID or current team before delivery. Recheck membership on retry. Never include a private event in a public snapshot. Apply rate changes before prediction.');
event('Desync',outbound,{ tick:counter, digest },'Report a lockstep digest mismatch.', 'Pause divergent prediction and restore from an authoritative SessionSnapshot.');
event('SessionMoving',outbound,{ ...session, claimId:identifier('ClaimID'), freezeTick:counter },'Pause attachments for a whole-session move.', 'Freeze at the final snapshot tick. A client missing its redirect can request GetSessionTicket after five seconds.');
event('SessionRoster',outbound,{ ...session, ...revision, players:list(ref('SessionPlayer'),576) },'Publish the visible roster to an attachment.', 'Omit hidden observers and filter by visibility. The list bound applies to each message. Open sessions can stream private roster chunks. Receiving a roster never grants host rights.');
event('SessionEnded',outbound,result,'Share the accepted final result with live attachments.', 'Emit only after Inspector accepts ReportSessionResult. Drain the reliable queue before closing attachments.');
const signal = both([['client','Socket','Session'],['Socket','Engine','Session']]);
event('MediaDescription',signal,{ description:ref('MediaSDP'), 'ticket?':token },
  'Exchange an SDP offer or answer as an object.',
  'Bind a new signaling stream to its ticket before accepting an offer. Omit source when publishing. An answer carries a description with type answer and the SDP. Never log descriptions.');
event('MediaCandidates',signal,{ candidates:list(ref('ICECandidate'),16,1) },
  'Exchange a batch of ICE candidates on a bound stream.',
  'Route candidates to the same peer connection as the description. Reject unbound streams. Omit absent ICE fields and never log addresses.');
command('StopMedia',[['client','Socket','Session'],['Socket','Engine','Session']],{ticket:token},
  'Stop publishing and receiving media.', 'Release the peer connections and their signaling streams.');
for (const [name, fields, summary] of [
  ['CreateGroup',{ groupId:identifier('GroupID') },'Create a dynamic session group.'],
  ['MoveToGroup',{ ...player, groupId:identifier('GroupID') },'Move a participant between session groups.'],
  ['DissolveGroup',{ groupId:identifier('GroupID') },'Dissolve a dynamic group and reset its routing.'],
  ['SetMute',{ ...player, medium:choice('audio','video'), muted:flag },'Mute or unmute audio or video for a participant.'],
  ['SetVisibility',{ ...player, visible:flag },'Change a participant’s visibility.'],
  ['Kick',player,'End a participant’s current seat.'],
  ['EndSession',{},'Ask the host to end the running session.'],
  ['TransferHost',player,'Transfer host controls to another player.']
] satisfies [keyof typeof names, Fields, string][]) command(name,'attachment',fields,summary,'Require an active host attachment and a grant in hostControls. Apply once at the tick boundary and expose only authorized host events.');

// Media
command('SetTrackPublication','attachment',[
  { action:literal('publish'), ...track },
  { action:literal('unpublish'), trackId:identifier('TrackID') }
], 'Publish or withdraw a media track.',
  'Publishing checks codec support and budget. Withdrawing removes dependent subscriptions and releases the budget.');
command('SetSubscriptions','attachment',{ trackIds:list(identifier('TrackID'),256) },'Select media tracks for this attachment.', 'Intersect requested tracks with the visibility and mute matrix. Subscribing cannot widen access.');
event('TrackChanged',outbound,[
  { action:literal('added'), ...player, ...track },
  { action:literal('removed'), trackId:identifier('TrackID'), reason:label }
], 'Tell an authorized receiver when its track becomes available or ends.',
  'Apply visibility and bandwidth limits before announcing a track. A removal ends decoding only for the matching publication.');
event('MediaNotice',outbound,{ code:label, 'trackId?':identifier('TrackID') },'Notify an attachment of a media restriction.', 'A media refusal affects the named track and does not terminate the simulation.');
event('LayerRequest',outbound,{ trackId:identifier('TrackID'), layer:byte },'Request a different simulcast layer.', 'Select a layer within the publisher and receiver budgets without transcoding on the simulation worker.');
event('KeyframeRequest',both(routes.attachment),{ trackId:identifier('TrackID'), layer:byte },'Request a decodable frame after loss.', 'Coalesce repeated requests and relay only for a currently authorized track.');
event('MediaCapabilities','attachment',{ audio:list(label,16), video:list(label,16) },'Advertise codecs for the media adapter.', 'Select compatible tracks before forwarding. Encoded audio and video payloads remain binary.');
// JSON simulation frames use kind instead of type. Binary codecs are transport responsibilities.
const unreliable = { lane:literal('unreliable-sequenced') };
const reliable = { lane:literal('reliable-unordered') };
const ordered = { lane:literal('reliable-ordered') };
event('InputFrame','stream',{ entries:list(ref('InputEntry'),6), resync:flag },
  'Submit redundant inputs or acknowledge state.', 'Apply each in-window sequence once. An empty entries array can acknowledge state or request a full baseline with resync. Staring Contest sends a single 0xff byte on its ordered WebRTC state channel when it opens, after network recovery or on an invalid patch. Eye samples use the independent unordered input channel.',{ ...unreliable, ack:ref('Ack') });
event('StateUpdate',reverse(routes.stream),{ interestClass:byte, baselineAge:byte, partIndex:byte, partCount:int(1,255), payload:bytes },
  'Send only changed visible values.', 'Compare visible quantized fields with the receiver baseline. Omit unchanged values and send nothing for an empty patch. Include explicit removals. Answer an initial or resync request with a full visible baseline for that receiver. Use the compact game binary layout by default. Staring Contest uses a reliable ordered WebRTC state channel directly from Engine. Each change is a byte index and a byte value. A requested snapshot is 0xff followed by seven bytes. Socket carries signaling only during play.',{ lane:choice('reliable-ordered','reliable-unordered','unreliable-sequenced'), ack:ref('StateAck') });
event('TickFrame',reverse(routes.stream),{ inputs:bytes },'Release ordered lockstep inputs for a tick.', 'Advance the runner only with the authoritative input set for the next tick.',ordered);
event('DigestReport','stream',{ digest },'Report a lockstep state digest.', 'Compare at the same tick and request a snapshot on divergence.',ordered);
event('SessionSnapshot',reverse(routes.stream),{ snapshot:bytes, digest },'Restore lockstep state at a known tick.', 'Validate the digest and schema before resuming the ordered tick stream.',reliable);

event('Fragment',both(routes.stream),{ groupId:identifier('FragmentGroupID'), fragmentIndex:int(0,65534), fragmentCount:int(2,65535), bytes },
  'Reassemble one oversized inner frame.', 'Buffer one group per attachment. Discard an older incomplete group and ignore duplicate indexes. Concatenate in index order before decoding the inner header. JSON fragmentation is limited to secure UDP.', reliable);

// A query denotes one HTTP exchange, including a write or GraphQL mutation.
// Its reply belongs to that exchange and has no separate message ID in the catalog.
const responses: Record<string, string> = {
  IssueGuestToken:'Temporary player ID, token and expiry',
  ListRegions:'Default region ID, directory revision and public regional endpoints',
  VerifyToken:'Verified principal and expiry',
  AdmitConnection:'HTTP 200 opens the private stream for this connection. A refusal closes it without admission.',
  ReportPresence:'Connection generation and room outcomes',
  SocketHeartbeat:'Socket registration renewed',
  CloseConnections:'Close request accepted',
  DeleteAccount:'Deletion confirmed and token revoked',
  GetQuota:'Effective limits and current usage',
  ListRooms:'Page of visible rooms',
  GetRoom:'Authorized room view and revision',
  CreateRoom:'Room ID and revision',
  UpdateRoom:'New room revision',
  CloseRoom:'Closed room revision',
  JoinRoom:'Room revision, encoding and ticket when active',
  LeaveRoom:'Updated room revision',
  SetRoomRole:'Updated room revision',
  SetRoomBlock:'Updated room revision',
  StartSession:'Session ID and placement status',
  GetSessionTicket:'Admission ticket for the current Engine',
  DrainEngine:'Drain request accepted',
  MigrateSession:'Migration request status',
  ReportSessionResult:'Result accepted at the current epoch',
};
for (const m of messages) {
  if (m.kind === 'queries') m.response = responses[m.id];
}

// The public tuple and the private envelope share the exact same named payload
// definitions. Keep the stream and frame headers out of the application's data.
export const socketMessages = messages.filter(m =>
  m.hops.some(([from,to,channel]) => channel !== 'GraphQL' && channel !== 'Discovery' && (from === 'client' || to === 'client')));
const socketResults: Record<string,Fields> = {
  PingSession: {},
  CreateRoom: { createdRoom: closed({ ...room, ...revision }) },
  JoinRoom: { joinedRoom: closed({ ...room, ...session, ticket:token, schemaHash:digest, video:flag }) },
  StartSession: { startedSession: closed({ ...session, engineId:identifier('EngineID') }) },
};
function socketTuple(m: Message) {
  const payload = definitions[m.id + 'Data'];
  const header = definitions[m.id];
  if (!('properties' in header)) throw Error('Invalid header ' + m.id);
  const variants = 'oneOf' in payload ? payload.oneOf : [payload];
  const options = variants.map(variant => {
    if (!('properties' in variant)) throw Error('Socket fields must be named');
    const properties: Fields = { ...variant.properties, stream:int(0,65535) };
    const required = [...variant.required];
    if (m.delivery === 'frame') {
      for (const [k,v] of Object.entries(header.properties)) {
        if (k === 'kind' || k === 'data') continue;
        properties[k] = v;
        if (header.required.includes(k)) required.push(k);
      }
    } else properties.messageId = identifier('MessageID');
    return { ...variant, properties, required };
  });
  const reply = { requestId:identifier('MessageID'), 'stream?':int(0,65535) };
  if (socketResults[m.id]) options.push(closed({...reply,...socketResults[m.id]}));
  if (m.delivery === 'control' && m.hops.some(([from]) => from === 'client'))
    options.push(closed({...reply,error:closed({code:str(128)})}));
  const fields:Schema = options.length === 1 ? options[0] : {oneOf:options};
  return { type:'array', minItems:2, maxItems:2, items:[literal(m.name),fields] as const };
}
export const socketTuples = Object.fromEntries(socketMessages.map(m=>[m.id,socketTuple(m)]));

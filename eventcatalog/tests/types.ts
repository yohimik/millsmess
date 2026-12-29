import { parseMessage, validateMessage, type Room, type ReportPresenceData, type AttachData, type LaneBinding, type Message, type GuestAccess, type ConnectData, type SyncRoomMemberData, type MediaCandidatesData } from '../generated/js/index.js';

export function decode(text: string): Message {
  const message = parseMessage(text);
  if ('kind' in message) {
    if (message.kind === 'v1:simulation.input') {
      const lane: 'unreliable-sequenced' = message.lane;
      const back: number | undefined = message.data.entries.at(0)?.tickBack;
      void lane; void back;
    }
  } else if ('operationName' in message) {
    const operation: 'IssueGuestToken' = message.operationName;
    void operation;
  } else if (message.type === 'v1:session.moved') {
    const exactEpoch: string = message.ownerEpoch;
    // @ts-expect-error Counters preserve values above the JS safe integer range.
    const unsafeEpoch: number = message.ownerEpoch;
    void exactEpoch; void unsafeEpoch;
  }
  return message;
}

declare const unknownInput: unknown;
if (validateMessage(unknownInput, 'Control') && 'type' in unknownInput && unknownInput.type === 'v1:room.join') {
  const room: string = unknownInput.data.roomId;
  // @ts-expect-error The principal comes from connection context.
  unknownInput.data.playerId = room;
}
declare const base: Omit<AttachData,'ticket'|'resumeToken'>;
const resume: AttachData = {...base,resumeToken:'synthetic'};
// @ts-expect-error At least one form of attachment authorization is required.
const missing: AttachData = base;
// @ts-expect-error Unsupported transport.
const invalid: LaneBinding['transport'] = 'http3';

declare const access: GuestAccess;
const connect: ConnectData = { token: access.token };
// @ts-expect-error A username cannot authenticate a connection.
const usernameOnly: ConnectData = { username:'guest' };
// @ts-expect-error Connect accepts no extra fields.
const extra: ConnectData = { token: access.token, simulationEncodings:['json'] };

declare const sync: SyncRoomMemberData;
if (sync.action === 'leave') {
  const reason: string = sync.reason;
  // @ts-expect-error A leave cannot grant a role.
  sync.role;
  void reason;
}
const ice: MediaCandidatesData = {candidates:[{candidate:'example'}]};
// @ts-expect-error A candidate cannot bind a new peer with a ticket.
const invalidIce: MediaCandidatesData = {...ice,ticket:'synthetic'};

declare const room: Room;
declare const presence: ReportPresenceData;
room.ownerProfileId = room.profileId;
presence.roomIds.push(room.roomId);
presence.playerId = access.playerId;
// @ts-expect-error A player is not a profile.
room.ownerProfileId = access.playerId;
// @ts-expect-error A profile does not identify a room.
presence.roomIds.push(room.profileId);
// @ts-expect-error A session ID cannot replace the connection ID.
presence.connectionId = sync.sessionId;
// @ts-expect-error A room ID cannot replace a player ID.
sync.playerId = room.roomId;

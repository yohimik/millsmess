// Node has no document origin. Make the destination explicit at the API boundary.
import { MillsClient, issueGuestToken as issue, listRegions as directory, type Options as SharedOptions } from './index.js';

export { BinaryView, loadGameWasm, WasmSessionRunner, regionSocket, roomRegion } from './index.js';
export type { ProfileID, PlayerID, RoomID, SessionID, ConnectionID, RegionID, EngineID, GameID, SocketID, TrackID, GroupID, MessageID, CorrelationID, MediaSourceID } from './index.js';
export type { MillsClient, RegionDirectory, Admission, GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck, Position } from './index.js';

export interface Options extends SharedOptions {
  baseURL: string | URL;
}

export function listRegions(options: Options) {
  return directory(options);
}

export function issueGuestToken(options: Options) {
  return issue(options);
}

export function connect(token: string, options: Options) {
  return MillsClient.connect(token, options);
}

import { MillsClient, type Options as SharedOptions } from './index.js';
export { BinaryView, loadGameWasm, WasmSessionRunner, regionSocket, roomRegion } from './index.js';
export type { ProfileID, PlayerID, RoomID, SessionID, ConnectionID, RegionID, EngineID, GameID, SocketID, TrackID, GroupID, MessageID, CorrelationID, MediaSourceID } from './index.js';
export type { MillsClient, RegionDirectory, Admission, GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck, Position } from './index.js';
export interface Options extends SharedOptions {
    baseURL: string | URL;
}
export declare function listRegions(options: Options): Promise<import("./index.js").RegionDirectory>;
export declare function issueGuestToken(options: Options): Promise<import("@millsmess/contracts").GuestAccess>;
export declare function connect(token: string, options: Options): Promise<MillsClient>;

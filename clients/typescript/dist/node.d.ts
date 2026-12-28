import { MillsClient, type Options as SharedOptions } from './index.js';
export { loadGameWasm, WasmSessionRunner, roomRegion } from './index.js';
export type { MillsClient, Admission, GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck, Position } from './index.js';
export interface Options extends SharedOptions {
    baseURL: string | URL;
}
export declare function issueGuestToken(options: Options): Promise<import("@millsmess/contracts").GuestAccess>;
export declare function connect(token: string, options: Options): Promise<MillsClient>;

// Node has no document origin. Make the destination explicit at the API boundary.
import { MillsClient, issueGuestToken as issue, type Options as SharedOptions } from './index.js';

export { loadGameWasm, WasmSessionRunner, roomRegion } from './index.js';
export type { MillsClient, Admission, GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck, Position } from './index.js';

export interface Options extends SharedOptions {
  baseURL: string | URL;
}

export function issueGuestToken(options: Options) {
  return issue(options);
}

export function connect(token: string, options: Options) {
  return MillsClient.connect(token, options);
}

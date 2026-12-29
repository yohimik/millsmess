// Node has no document origin. Make the destination explicit at the API boundary.
import { MillsClient, issueGuestToken as issue, listRegions as directory } from './index.js';
export { BinaryView, loadGameWasm, WasmSessionRunner, regionSocket, roomRegion } from './index.js';
export function listRegions(options) {
    return directory(options);
}
export function issueGuestToken(options) {
    return issue(options);
}
export function connect(token, options) {
    return MillsClient.connect(token, options);
}

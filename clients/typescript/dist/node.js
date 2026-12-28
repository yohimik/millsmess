// Node has no document origin. Make the destination explicit at the API boundary.
import { MillsClient, issueGuestToken as issue } from './index.js';
export { loadGameWasm, WasmSessionRunner, roomRegion } from './index.js';
export function issueGuestToken(options) {
    return issue(options);
}
export function connect(token, options) {
    return MillsClient.connect(token, options);
}

import type { SessionTransport } from '@millsmess/contracts';
import type { MillsClient } from './index.js';
export type GameProtocol = SessionTransport;
export type WebTransport = Exclude<GameProtocol, 'tcp' | 'udp'>;
export declare function sessionTransport(platform: 'web', ordered: boolean): WebTransport;
export declare function sessionTransport(platform: 'mobile' | 'desktop', ordered: boolean): GameProtocol;
interface Channel {
    readonly readyState: string;
    send(data: ArrayBuffer): void;
    addEventListener(type: 'message', handler: (event: {
        data: ArrayBuffer;
    }) => void): void;
}
export declare class BinaryView {
    private latest;
    private view;
    apply(tick: number, data: Uint8Array): Uint8Array<ArrayBuffer> | null | undefined;
}
export declare class SessionLink {
    readonly protocol: WebTransport;
    private client;
    private state;
    private latency;
    private compact;
    private view;
    private channels;
    private latest;
    private probes;
    private id;
    private waitingForSocket;
    private nextResync;
    private retryMs;
    private resync;
    constructor(protocol: WebTransport, client: Pick<MillsClient, 'ping' | 'input'>, state: (tick: number, ack: number, payload: Uint8Array) => void, latency: (transport: WebTransport, ms: number) => void, compact?: boolean);
    bind(mode: Exclude<WebTransport, 'websocket'>, dc: Channel): void;
    ping(): Promise<void>;
    input(sequence: number, tick: number, payload: Uint8Array): void;
}
export {};

import type { AttachAck, AttachData, CreateRoomData, GuestAccess, InputFrame, JoinRoomData, StartSessionData, StateUpdate, WebRTCSignal, WebRTCSignalData } from '@millsmess/contracts';
export type { GuestAccess, StateUpdate, InputFrame, WebRTCSignal, AttachAck };
export interface Options {
    baseURL?: string | URL;
    /** Optional same-origin path for a regional Socket behind a reverse proxy. */
    region?: 'us' | 'eu';
    timeoutMs?: number;
    onState?: (frame: StateUpdate) => void;
    onSignal?: (signal: WebRTCSignal, stream: number) => void;
    onClose?: (event: CloseEvent) => void;
    onError?: (error: Error) => void;
}
export interface Admission {
    roomId: string;
    sessionId: string;
    ticket: string;
    schemaHash: string;
    video: boolean;
}
export declare function issueGuestToken(options?: Options): Promise<GuestAccess>;
export declare class MillsClient {
    private ws;
    private options;
    private pending;
    private constructor();
    /** Resolves after sending Connect. The protocol has no acknowledgement frame. */
    static connect(token: string, options?: Options): Promise<MillsClient>;
    get connected(): boolean;
    createRoom(data: CreateRoomData): Promise<{
        roomId: string;
        revision: string;
    }>;
    startSession(data: StartSessionData): Promise<{
        sessionId: string;
        engineId: string;
    }>;
    joinRoom(data: JoinRoomData): Promise<Admission>;
    attach(data: AttachData, stream?: number): Promise<import("@millsmess/contracts").AttachAckData>;
    input(frame: InputFrame, stream?: number): void;
    signal(data: WebRTCSignalData, stream: number): void;
    disconnect(): void;
    private send;
    private command;
    private request;
    private receive;
}
export { WasmSessionRunner, type Position } from '@millsmess/wasm-engine';

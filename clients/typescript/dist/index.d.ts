import type { AttachAck, AttachData, CreateRoomData, GuestAccess, InputFrame, JoinRoomData, StartSessionData, StateUpdate, MediaDescriptionData, MediaCandidatesData, SocketPacket } from '@millsmess/contracts';
export type { GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck };
export interface Options {
    baseURL?: string | URL;
    /** Optional same-origin path for a regional Socket behind a reverse proxy. */
    region?: 'us' | 'eu';
    timeoutMs?: number;
    onState?: (frame: StateUpdate) => void;
    onDescription?: (description: MediaDescriptionData['description'], stream: number) => void;
    onCandidates?: (candidates: MediaCandidatesData['candidates'], stream: number) => void;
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
interface OfferPeer {
    localDescription: {
        sdp: string;
    } | null;
    addEventListener(type: 'icecandidate', listener: (event: {
        candidate: {
            candidate: string;
            sdpMid: string | null;
            sdpMLineIndex: number | null;
            usernameFragment: string | null;
        } | null;
    }) => void): void;
}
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
    input({ kind, data, ...frame }: InputFrame, stream?: number): void;
    /** Send the local offer first. Subsequent trickled candidates use its stream. */
    offer(pc: OfferPeer, ticket: string, stream: number, source?: string): void;
    description(data: MediaDescriptionData, stream: number): void;
    candidates(candidates: MediaCandidatesData['candidates'], stream: number): void;
    stopMedia(ticket: string, stream: number): void;
    disconnect(): void;
    private send;
    private request;
    private receive;
}
export { WasmSessionRunner, type Position } from '@millsmess/wasm-engine';

import type { RoomID, SessionID, RegionID, EngineID, MediaSourceID, AttachAck, AttachData, ConnectedPlayer, CreateRoomData, GuestAccess, InputFrame, JoinRoomData, StartSessionData, StateUpdate, MediaDescriptionData, MediaCandidatesData, SocketPacket } from '@millsmess/contracts';
export type { ProfileID, PlayerID, RoomID, SessionID, ConnectionID, RegionID, EngineID, GameID, SocketID, TrackID, GroupID, MessageID, CorrelationID, MediaSourceID } from '@millsmess/contracts';
export type { GuestAccess, StateUpdate, InputFrame, MediaDescriptionData, MediaCandidatesData, SocketPacket, AttachAck };
export interface Options {
    baseURL?: string | URL;
    /** Exact WebSocket address or path. Defaults to / on the base origin. */
    socketURL?: string | URL;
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
    roomId: RoomID;
    sessionId: SessionID;
    ticket: string;
    schemaHash: string;
    video: boolean;
}
/** Route an invitation by the stable two-digit prefix, independently of directory order. */
export declare function roomRegion(roomId: RoomID): 'us' | 'eu';
export interface RegionDirectory {
    defaultId: 'us' | 'eu';
    directoryRevision: number;
    regions: {
        regionId: RegionID;
        socketAddresses: string[];
    }[];
}
/** Fetch Notary's public directory before opening a regional gateway. */
export declare function listRegions(options?: Options): Promise<RegionDirectory>;
export declare function regionSocket(directory: RegionDirectory, region?: RegionID): string;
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
    readonly region: RegionID;
    readonly player: ConnectedPlayer;
    private pending;
    private constructor();
    /** Resolves once Socket has admitted this player and reported its region. */
    static connect(token: string, options?: Options): Promise<MillsClient>;
    get connected(): boolean;
    ping(stream?: number): Promise<number>;
    createRoom(data: CreateRoomData): Promise<{
        roomId: RoomID;
        revision: string;
    }>;
    startSession(data: StartSessionData): Promise<{
        sessionId: SessionID;
        engineId: EngineID;
    }>;
    joinRoom(data: JoinRoomData): Promise<Admission>;
    attach(data: AttachData, stream?: number): Promise<import("@millsmess/contracts").AttachAckData>;
    input({ kind, data, ...frame }: InputFrame, stream?: number): void;
    /** Send the local offer first. Subsequent trickled candidates use its stream. */
    offer(pc: OfferPeer, ticket: string, stream: number, source?: MediaSourceID): void;
    description(data: MediaDescriptionData, stream: number): void;
    candidates(candidates: MediaCandidatesData['candidates'], stream: number): void;
    stopMedia(ticket: string, stream: number): void;
    disconnect(): void;
    private send;
    private request;
    private receive;
}
export { BinaryView, SessionLink, sessionTransport, type WebTransport, type GameProtocol } from './session.js';
export { loadGameWasm, WasmSessionRunner, type Position } from '@millsmess/wasm-engine';

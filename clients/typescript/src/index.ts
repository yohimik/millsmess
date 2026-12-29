import type {
  RoomID, SessionID, RegionID, EngineID, MessageID, MediaSourceID,
  AttachAck, AttachData, ConnectData, ConnectedPlayer, CreateRoomData, GuestAccess, InputFrame,
  JoinRoomData, StartSessionData, StateUpdate, MediaDescriptionData, MediaCandidatesData, SocketPacket,
} from '@millsmess/contracts';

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
export function roomRegion(roomId: RoomID): 'us' | 'eu' {
  if (!/^(00|01)[A-Z2-7]{8}$/.test(roomId)) throw Error('Invalid room ID');
  return roomId.startsWith('00') ? 'us' : 'eu';
}

const encode = new TextEncoder();
function endpoint(path: string, base: string | URL | undefined = globalThis.location?.href) {
  if (!base) throw Error('Missing baseURL outside the browser');
  return new URL(path, base);
}

export interface RegionDirectory {
  defaultId: 'us' | 'eu';
  directoryRevision: number;
  regions: { regionId: RegionID; socketAddresses: string[] }[];
}

/** Fetch Notary's public directory before opening a regional gateway. */
export async function listRegions(options: Options = {}): Promise<RegionDirectory> {
  const response = await fetch(endpoint('/regions', options.baseURL), {
    signal: AbortSignal.timeout(options.timeoutMs ?? 8000),
  });
  if (!response.ok) throw Error('Region directory unavailable');
  const data: RegionDirectory = await response.json();
  if (!Number.isSafeInteger(data.directoryRevision) || data.directoryRevision < 1 ||
      !Array.isArray(data.regions) || !data.regions.some(r => r.regionId === data.defaultId) ||
      new Set(data.regions.map(r => r.regionId)).size !== data.regions.length) {
    throw Error('Invalid region directory');
  }
  return data;
}

export function regionSocket(directory: RegionDirectory, region: RegionID = directory.defaultId): string {
  const address = directory.regions.find(r => r.regionId === region)?.socketAddresses[0];
  if (!address) throw Error('Region unavailable');
  return address;
}

export async function issueGuestToken(options: Options = {}): Promise<GuestAccess> {
  const response = await fetch(endpoint('/graphql', options.baseURL), {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    signal: AbortSignal.timeout(options.timeoutMs ?? 8000),
    body: JSON.stringify({
      operationName: 'IssueGuestToken',
      query: 'mutation IssueGuestToken { issueGuestToken { playerId token expiresAt } }',
    }),
  });
  if (!response.ok) throw Error('Guest access unavailable');
  const body = await response.json();
  const guest = body?.data?.issueGuestToken;
  if (!guest?.token || !guest.playerId || !guest.expiresAt) throw Error(body?.errors?.[0]?.message ?? 'Invalid guest response');
  return guest;
}

// Keep Node consumers independent of DOM declarations.
interface OfferPeer {
  localDescription: { sdp: string } | null;
  addEventListener(type: 'icecandidate', listener: (event: { candidate: {
    candidate: string;
    sdpMid: string | null;
    sdpMLineIndex: number | null;
    usernameFragment: string | null;
  } | null }) => void): void;
}

interface Pending {
  stream: number;
  type: string;
  result?: string;
  finish: (err?: Error, value?: unknown) => void;
}

export class MillsClient {
  private pending = new Map<MessageID, Pending>();
  private constructor(private ws: WebSocket, private options: Options, readonly region: RegionID, readonly player: ConnectedPlayer) {}

  /** Resolves once Socket has admitted this player and reported its region. */
  static async connect(token: string, options: Options = {}): Promise<MillsClient> {
    if (!token) throw Error('Missing token');
    const address = options.socketURL ?? (options.region ? '/' + options.region + '/' : '/');
    const url = new URL(address, options.baseURL ?? globalThis.location?.href);
    if (url.protocol === 'https:') url.protocol = 'wss:';
    if (url.protocol === 'http:') url.protocol = 'ws:';
    const ws = new WebSocket(url, 'mme.v1');
    return new Promise((resolve, reject) => {
      let client: MillsClient | undefined;
      const timeout = setTimeout(() => { reject(Error('Connection timed out')); ws.close(); }, options.timeoutMs ?? 8000);
      ws.onopen = () => {
        ws.send(JSON.stringify(['v1:socket.connect', { token } satisfies ConnectData] satisfies SocketPacket));
      };
      ws.onmessage = event => {
        if (client) return client.receive(event.data);
        clearTimeout(timeout);
        try {
          const pair = JSON.parse(event.data);
          const data = pair?.[1];
          if (!Array.isArray(pair) || pair.length !== 2 || pair[0] !== 'v1:player.connected' ||
              (data?.stream ?? 0) !== 0 || ![data?.region, data?.player?.playerId, data?.player?.connectionId]
                .every(value => typeof value === 'string' && value.length > 0)) throw Error();
          client = new MillsClient(ws, options, data.region, data.player);
          resolve(client);
        } catch {
          reject(Error('Invalid player connection'));
          ws.close();
        }
      };
      ws.onclose = event => {
        clearTimeout(timeout);
        const err = Error('Connection closed');
        reject(err);
        if (client) for (const p of client.pending.values()) p.finish(err);
        options.onClose?.(event);
      };
    });
  }

  get connected() { return this.ws.readyState === WebSocket.OPEN; }

  async ping(stream = 1): Promise<number> {
    const start = performance.now();
    await this.request(['v1:session.ping', { stream }]);
    return performance.now() - start;
  }

  createRoom(data: CreateRoomData) {
    return this.request<{roomId: RoomID; revision: string}>(['v1:room.create', data], 'createdRoom');
  }
  startSession(data: StartSessionData) {
    return this.request<{sessionId: SessionID; engineId: EngineID}>(['v1:session.start', data], 'startedSession');
  }
  joinRoom(data: JoinRoomData) { return this.request<Admission>(['v1:room.join', data], 'joinedRoom'); }
  attach(data: AttachData, stream = 1) {
    if (!stream) throw Error('Attach needs a session stream');
    return this.request<AttachAck['data']>(['v1:session.attach', { ...data, stream }]);
  }
  input({ kind, data, ...frame }: InputFrame, stream = 1) {
    if (!stream) throw Error('Input needs a session stream');
    this.send([kind, { ...frame, ...data, stream }]);
  }
  /** Send the local offer first. Subsequent trickled candidates use its stream. */
  offer(pc: OfferPeer, ticket: string, stream: number, source?: MediaSourceID) {
    if (!pc.localDescription) throw Error('Missing local offer');
    this.description({ ticket, description: {type: 'offer', sdp: pc.localDescription.sdp, source: source || undefined} }, stream);
    pc.addEventListener('icecandidate', ({candidate: c}) => {
      if (!c?.candidate || !this.connected) return;
      this.candidates([{candidate: c.candidate, sdpMid: c.sdpMid ?? undefined,
        sdpMLineIndex: c.sdpMLineIndex ?? undefined, usernameFragment: c.usernameFragment ?? undefined}], stream);
    });
  }
  description(data: MediaDescriptionData, stream: number) {
    if (!stream) throw Error('Signaling needs a session stream');
    this.send(['v1:media.description', { ...data, stream }]);
  }
  candidates(candidates: MediaCandidatesData['candidates'], stream: number) {
    if (!stream || !candidates.length || candidates.length > 16) throw Error('Invalid candidate batch');
    this.send(['v1:media.candidates', { candidates, stream }]);
  }
  stopMedia(ticket: string, stream: number) {
    if (!stream) throw Error('Signaling needs a session stream');
    this.send(['v1:media.stop', { ticket, stream }]);
  }
  disconnect() {
    if (this.connected) this.send(['v1:socket.disconnect', {}]);
    this.ws.close();
  }

  private send(packet: SocketPacket) {
    if (!this.connected) throw Error('Connection closed');
    const stream = packet[1].stream ?? 0;
    if (!Number.isInteger(stream) || stream < 0 || stream > 65535) throw Error('Invalid stream');
    const text = JSON.stringify(packet);
    if (encode.encode(text).length > 65536) throw Error('Payload too large');
    this.ws.send(text);
  }
  private request<T>(packet: SocketPacket, result?: string): Promise<T> {
    return new Promise((resolve, reject) => {
      const id: MessageID = crypto.randomUUID();
      const [type, fields] = packet;
      packet[1] = { ...fields, messageId: id };
      this.send(packet);
      const timeout = setTimeout(() => finish(Error(type + ' timed out')), this.options.timeoutMs ?? 8000);
      const finish = (err?: Error, value?: unknown) => {
        clearTimeout(timeout);
        this.pending.delete(id);
        if (err) reject(err);
        else resolve(value as T);
      };
      this.pending.set(id, { stream: fields.stream ?? 0, type: type === 'v1:session.attach' ? 'v1:session.attachAck' : type, result, finish });
    });
  }
  private receive(packet: unknown) {
    try {
      if (typeof packet !== 'string' || encode.encode(packet).length > 65536) throw Error('Invalid frame');
      const pair = JSON.parse(packet);
      if (!Array.isArray(pair) || pair.length !== 2 || typeof pair[0] !== 'string' ||
          !/^v1:[a-z][a-zA-Z0-9]*\.[a-z][a-zA-Z0-9]*$/.test(pair[0]) ||
          !pair[1] || typeof pair[1] !== 'object' || Array.isArray(pair[1])) throw Error('Invalid frame');
      const [type, { stream = 0, ...fields }] = pair;
      if (!Number.isInteger(stream) || stream < 0 || stream > 65535) throw Error('Invalid frame');
      const pending = this.pending.get(fields.requestId);
      if (pending && pending.stream === stream) {
        if (fields.error) pending.finish(Error(fields.error.code));
        else if (pending.type === type) pending.finish(undefined, pending.result ? fields[pending.result] : fields);
      } else if (fields.error) this.options.onError?.(Error(fields.error.code));
      else if (type === 'v1:simulation.stateUpdate' && stream) {
        const { lane, generation, sequence, tick, ack, ...data } = fields;
        this.options.onState?.({kind: type, lane, generation, sequence, tick, ack, data} as StateUpdate);
      } else if (type === 'v1:media.description' && stream) {
        const d = fields.description;
        if (!d || !['offer', 'answer'].includes(d.type) || typeof d.sdp !== 'string') throw Error('Invalid frame');
        this.options.onDescription?.(d, stream);
      } else if (type === 'v1:media.candidates' && stream) {
        const batch = fields.candidates;
        if (!Array.isArray(batch) || !batch.length || batch.length > 16 || batch.some(c => typeof c?.candidate !== 'string')) throw Error('Invalid frame');
        this.options.onCandidates?.(batch, stream);
      }
    } catch (error) {
      this.options.onError?.(error instanceof SyntaxError ? Error('Invalid frame') : error as Error);
    }
  }
}

export { BinaryView, SessionLink, sessionTransport, type WebTransport, type GameProtocol } from './session.js';
export { loadGameWasm, WasmSessionRunner, type Position } from '@millsmess/wasm-engine';

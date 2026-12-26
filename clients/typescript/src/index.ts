import type {
  AttachAck, AttachData, ConnectData, CreateRoomData, GuestAccess, InputFrame,
  JoinRoomData, StartSessionData, StateUpdate, WebRTCSignal, WebRTCSignalData,
} from '@millsmess/contracts';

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

const encode = new TextEncoder();
const decode = new TextDecoder('utf-8', { fatal: true });
function endpoint(path: string, base: string | URL | undefined = globalThis.location?.href) {
  if (!base) throw Error('Missing baseURL outside the browser');
  return new URL(path, base);
}

export async function issueGuestToken(options: Options = {}): Promise<GuestAccess> {
  const response = await fetch(endpoint(options.region ? '/' + options.region + '/graphql' : '/graphql', options.baseURL), {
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

interface Pending {
  stream: number;
  type: string;
  finish: (err?: Error, value?: unknown) => void;
}

export class MillsClient {
  private pending = new Map<string, Pending>();
  private constructor(private ws: WebSocket, private options: Options) {}

  /** Resolves after sending Connect. The protocol has no acknowledgement frame. */
  static async connect(token: string, options: Options = {}): Promise<MillsClient> {
    if (!token) throw Error('Missing token');
    const url = endpoint(options.region ? '/' + options.region + '/ws' : '/ws', options.baseURL);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(url, 'mme.v1');
    const client = new MillsClient(ws, options);
    ws.binaryType = 'arraybuffer';
    ws.onmessage = event => client.receive(event.data);
    return new Promise((resolve, reject) => {
      const timeout = setTimeout(() => { reject(Error('Connection timed out')); ws.close(); }, options.timeoutMs ?? 8000);
      ws.onopen = () => {
        clearTimeout(timeout);
        client.command('Connect', { token } satisfies ConnectData, 0);
        resolve(client);
      };
      ws.onclose = event => {
        clearTimeout(timeout);
        const err = Error('Connection closed');
        reject(err);
        for (const p of client.pending.values()) p.finish(err);
        options.onClose?.(event);
      };
    });
  }

  get connected() { return this.ws.readyState === WebSocket.OPEN; }

  createRoom(data: CreateRoomData) {
    return this.request<{roomId: string; revision: string}>('CreateRoom', data);
  }
  startSession(data: StartSessionData) {
    return this.request<{sessionId: string; engineId: string}>('StartSession', data);
  }
  joinRoom(data: JoinRoomData) { return this.request<Admission>('JoinRoom', data); }
  attach(data: AttachData, stream = 1) {
    if (!stream) throw Error('Attach needs a session stream');
    return this.request<AttachAck['data']>('Attach', data, stream);
  }
  input(frame: InputFrame, stream = 1) {
    if (!stream) throw Error('Input needs a session stream');
    this.send(stream, frame);
  }
  signal(data: WebRTCSignalData, stream: number) {
    if (!stream) throw Error('Signaling needs a session stream');
    this.command('WebRTCSignal', data, stream);
  }
  disconnect() {
    if (this.connected) this.command('Disconnect', {}, 0);
    this.ws.close();
  }

  private send(stream: number, message: object) {
    if (!this.connected) throw Error('Connection closed');
    if (!Number.isInteger(stream) || stream < 0 || stream > 65535) throw Error('Invalid stream');
    const bytes = encode.encode(JSON.stringify(message));
    if (bytes.length > 65536) throw Error('Payload too large');
    const packet = new Uint8Array(2 + bytes.length);
    new DataView(packet.buffer).setUint16(0, stream);
    packet.set(bytes, 2);
    this.ws.send(packet);
  }
  private command(type: string, data: object, stream: number, messageId = crypto.randomUUID()) {
    this.send(stream, { type, data, messageId, correlationId: messageId,
      version: '1.0.0', occurredAt: new Date().toISOString() });
  }
  private request<T>(type: string, data: object, stream = 0): Promise<T> {
    return new Promise((resolve, reject) => {
      const id = crypto.randomUUID();
      this.command(type, data, stream, id);
      const timeout = setTimeout(() => finish(Error(type + ' timed out')), this.options.timeoutMs ?? 8000);
      const finish = (err?: Error, value?: unknown) => {
        clearTimeout(timeout);
        this.pending.delete(id);
        if (err) reject(err);
        else resolve(value as T);
      };
      this.pending.set(id, { stream, type: type === 'Attach' ? 'AttachAck' : type, finish });
    });
  }
  private receive(packet: ArrayBuffer) {
    try {
      if (!(packet instanceof ArrayBuffer) || packet.byteLength < 3 || packet.byteLength > 65538) throw Error('Invalid frame');
      const stream = new DataView(packet).getUint16(0);
      const msg = JSON.parse(decode.decode(new Uint8Array(packet, 2)));
      const { type, kind, data } = msg;
      const pending = this.pending.get(data.requestId);
      if (pending && pending.stream === stream) {
        if (data.error) pending.finish(Error(data.error.code));
        else if (pending.type === type) pending.finish(undefined, type === 'AttachAck' ? data : data.result);
      } else if (data.error) this.options.onError?.(Error(data.error.code));
      else if (kind === 'StateUpdate' && stream) this.options.onState?.(msg);
      else if (type === 'WebRTCSignal' && stream) this.options.onSignal?.(msg, stream);
    } catch (error) {
      this.options.onError?.(error as Error);
    }
  }
}

export { WasmSessionRunner, type Position } from '@millsmess/wasm-engine';

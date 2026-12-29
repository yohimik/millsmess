import type { SessionTransport } from '@millsmess/contracts';
import type { MillsClient } from './index.js';

export type GameProtocol = SessionTransport;
export type WebTransport = Exclude<GameProtocol, 'tcp' | 'udp'>;

// Select by delivery preference, or pin an explicit supported protocol.
export function sessionTransport(platform: 'web', ordered: boolean): WebTransport;
export function sessionTransport(platform: 'mobile' | 'desktop', ordered: boolean): GameProtocol;
export function sessionTransport(platform: 'web' | 'mobile' | 'desktop', ordered: boolean): GameProtocol {
  if (platform === 'web') return ordered ? 'websocket' : 'webrtc-unordered';
  return ordered ? 'tcp' : 'udp';
}

interface Channel {
  readonly readyState: string;
  send(data: ArrayBuffer): void;
  addEventListener(type: 'message', handler: (event: {data: ArrayBuffer}) => void): void;
}

function readUint(data: Uint8Array, offset: number): [number, number] {
  let value = 0;
  for (let shift = 0; shift <= 28 && offset < data.length; shift += 7) {
    const b = data[offset++];
    value += (b & 127) * 2 ** shift;
    if (b < 128 && value <= 0xffffffff) return [value, offset];
  }
  throw Error('Invalid unsigned integer');
}

// Accept a delta only against its exact predecessor. Decode into a copy so
// malformed packets cannot corrupt the last accepted snapshot.
export class BinaryView {
  private latest = 0;
  private view = new Uint8Array(0);

  apply(tick: number, data: Uint8Array) {
    if (tick <= this.latest) return;
    let [base, offset] = readUint(data, 0);
    if (base && (!this.latest || tick - this.latest !== base)) return null;
    const view = base ? this.view.slice() : data.slice(offset);
    let pos = 0;
    while (base && offset < data.length) {
      let run;
      [run, offset] = readUint(data, offset);
      pos += run >>> 2;
      const size = (run & 3) + 1;
      if (pos + size > view.length || offset + size > data.length) throw Error('Invalid changed run');
      view.set(data.subarray(offset, offset + size), pos);
      pos += size;
      offset += size;
    }
    this.latest = tick;
    this.view = view;
    return view.slice();
  }
}

export class SessionLink {
  private view = new BinaryView();
  private channels = new Map<string, Channel>();
  private latest = 0;
  private probes = new Map<string, { id: number; at: number }>();
  private id = 0;
  private waitingForSocket = false;
  private nextResync = 0;
  private retryMs = 200;

  private resync(dc: Channel) {
    const now = performance.now();
    if (now < this.nextResync) return;
    this.nextResync = now + this.retryMs;
    dc.send(Uint8Array.of(255).buffer);
  }
  constructor(readonly protocol: WebTransport, private client: Pick<MillsClient, 'ping' | 'input'>,
    private state: (tick: number, ack: number, payload: Uint8Array) => void,
    private latency: (transport: WebTransport, ms: number) => void, private compact = false) {}

  bind(mode: Exclude<WebTransport, 'websocket'>, dc: Channel) {
    this.channels.set(mode, dc);
    dc.addEventListener('message', ({ data }) => {
      if (!(data instanceof ArrayBuffer)) return;
      const packet = new Uint8Array(data);
      if (this.compact && mode === this.protocol && packet[0] === 3) {
        const [tick, offset] = readUint(packet, 1);
        const [ack, start] = readUint(packet, offset);
        const view = this.view.apply(tick, packet.subarray(start));
        if (view === null) this.resync(dc);
        if (view) {
          this.nextResync = 0;
          this.latest = tick;
          this.state(tick, ack, view);
        }
        return;
      }
      if (data.byteLength < 9) return;
      const view = new DataView(data), id = view.getUint32(1), ack = view.getUint32(5);
      if (view.getUint8(0) === 0) {
        const probe = this.probes.get(mode);
        if (probe?.id !== id) return;
        this.probes.delete(mode);
        const rtt = performance.now() - probe.at;
        this.latency(mode, rtt);
        if (this.protocol === mode) {
          this.retryMs = Math.max(200, 2 * rtt);
          if (ack > this.latest) this.resync(dc);
        }
      } else if (!this.compact && mode === this.protocol && view.getUint8(0) === 2 && id > this.latest) {
        this.latest = id;
        this.state(id, ack, new Uint8Array(data, 9));
      }
    });
  }

  async ping() {
    for (const mode of ['webrtc-ordered', 'webrtc-unordered'] as const) {
      const dc = this.channels.get(mode);
      if (dc?.readyState !== 'open') continue;
      if (this.probes.has(mode)) this.latency(mode, NaN);
      const buf = new ArrayBuffer(5);
      new DataView(buf).setUint32(1, ++this.id);
      this.probes.set(mode, { id: this.id, at: performance.now() });
      dc.send(buf);
    }
    if (this.waitingForSocket) return;
    this.waitingForSocket = true;
    try {
      this.latency('websocket', await this.client.ping());
    } finally {
      this.waitingForSocket = false;
    }
  }

  input(sequence: number, tick: number, payload: Uint8Array) {
    if (!payload.length || payload.length > 1151) throw Error('Invalid game input size');
    if (this.protocol === 'websocket') {
      this.client.input({
        lane: 'unreliable-sequenced', kind: 'v1:simulation.input', generation: '1',
        sequence: String(sequence), tick: String(tick), ack: { ackSequence: String(tick), ackBits: 0 },
        data: { entries: [{ tickBack: 0, payload: btoa(String.fromCharCode(...payload)) }], resync: false },
      });
      return;
    }
    const channel = this.channels.get(this.protocol);
    if (channel?.readyState !== 'open') throw Error('Game channel closed');
    if (this.compact) {
      const prefix = [4];
      let n = sequence >>> 0;
      while (n >= 128) {
        prefix.push((n & 127) | 128);
        n >>>= 7;
      }
      channel.send(Uint8Array.of(...prefix, n, ...payload).buffer);
      return;
    }
    const buf = new ArrayBuffer(5 + payload.length);
    const view = new DataView(buf);
    view.setUint8(0, 1);
    view.setUint32(1, sequence);
    new Uint8Array(buf, 5).set(payload);
    channel.send(buf);
  }
}

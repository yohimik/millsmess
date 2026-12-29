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

export class SessionLink {
  private channels = new Map<string, Channel>();
  private latest = 0;
  private probes = new Map<string, { id: number; at: number }>();
  private id = 0;
  constructor(readonly protocol: WebTransport, private client: Pick<MillsClient, 'ping' | 'input'>,
    private state: (tick: number, ack: number, payload: Uint8Array) => void,
    private latency: (transport: WebTransport, ms: number) => void) {}

  bind(mode: Exclude<WebTransport, 'websocket'>, dc: Channel) {
    this.channels.set(mode, dc);
    dc.addEventListener('message', ({ data }) => {
      if (!(data instanceof ArrayBuffer) || data.byteLength < 9) return;
      const view = new DataView(data), id = view.getUint32(1), ack = view.getUint32(5);
      if (view.getUint8(0) === 0) {
        const probe = this.probes.get(mode);
        if (probe?.id !== id) return;
        this.probes.delete(mode);
        this.latency(mode, performance.now() - probe.at);
        if (this.protocol === mode && ack > this.latest) dc.send(Uint8Array.of(255).buffer);
      } else if (mode === this.protocol && view.getUint8(0) === 2 && id > this.latest) {
        this.latest = id;
        this.state(id, ack, new Uint8Array(data, 9));
      }
    });
  }

  async ping() {
    for (const mode of ['webrtc-ordered', 'webrtc-unordered'] as const) {
      const dc = this.channels.get(mode);
      if (dc?.readyState !== 'open') continue;
      const buf = new ArrayBuffer(5);
      new DataView(buf).setUint32(1, ++this.id);
      this.probes.set(mode, { id: this.id, at: performance.now() });
      dc.send(buf);
    }
    this.latency('websocket', await this.client.ping());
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
    const buf = new ArrayBuffer(5 + payload.length);
    const view = new DataView(buf);
    view.setUint8(0, 1);
    view.setUint32(1, sequence);
    new Uint8Array(buf, 5).set(payload);
    channel.send(buf);
  }
}

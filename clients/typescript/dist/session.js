export function sessionTransport(platform, ordered) {
    if (platform === 'web')
        return ordered ? 'websocket' : 'webrtc-unordered';
    return ordered ? 'tcp' : 'udp';
}
export class SessionLink {
    protocol;
    client;
    state;
    latency;
    channels = new Map();
    latest = 0;
    probes = new Map();
    id = 0;
    constructor(protocol, client, state, latency) {
        this.protocol = protocol;
        this.client = client;
        this.state = state;
        this.latency = latency;
    }
    bind(mode, dc) {
        this.channels.set(mode, dc);
        dc.addEventListener('message', ({ data }) => {
            if (!(data instanceof ArrayBuffer) || data.byteLength < 9)
                return;
            const view = new DataView(data), id = view.getUint32(1), ack = view.getUint32(5);
            if (view.getUint8(0) === 0) {
                const probe = this.probes.get(mode);
                if (probe?.id !== id)
                    return;
                this.probes.delete(mode);
                this.latency(mode, performance.now() - probe.at);
                if (this.protocol === mode && ack > this.latest)
                    dc.send(Uint8Array.of(255).buffer);
            }
            else if (mode === this.protocol && view.getUint8(0) === 2 && id > this.latest) {
                this.latest = id;
                this.state(id, ack, new Uint8Array(data, 9));
            }
        });
    }
    async ping() {
        for (const mode of ['webrtc-ordered', 'webrtc-unordered']) {
            const dc = this.channels.get(mode);
            if (dc?.readyState !== 'open')
                continue;
            const buf = new ArrayBuffer(5);
            new DataView(buf).setUint32(1, ++this.id);
            this.probes.set(mode, { id: this.id, at: performance.now() });
            dc.send(buf);
        }
        this.latency('websocket', await this.client.ping());
    }
    input(sequence, tick, payload) {
        if (!payload.length || payload.length > 1151)
            throw Error('Invalid game input size');
        if (this.protocol === 'websocket') {
            this.client.input({
                lane: 'unreliable-sequenced', kind: 'v1:simulation.input', generation: '1',
                sequence: String(sequence), tick: String(tick), ack: { ackSequence: String(tick), ackBits: 0 },
                data: { entries: [{ tickBack: 0, payload: btoa(String.fromCharCode(...payload)) }], resync: false },
            });
            return;
        }
        const channel = this.channels.get(this.protocol);
        if (channel?.readyState !== 'open')
            throw Error('Game channel closed');
        const buf = new ArrayBuffer(5 + payload.length);
        const view = new DataView(buf);
        view.setUint8(0, 1);
        view.setUint32(1, sequence);
        new Uint8Array(buf, 5).set(payload);
        channel.send(buf);
    }
}

const encode = new TextEncoder();
function endpoint(path, base = globalThis.location?.href) {
    if (!base)
        throw Error('Missing baseURL outside the browser');
    return new URL(path, base);
}
export async function issueGuestToken(options = {}) {
    const response = await fetch(endpoint(options.region ? '/' + options.region + '/graphql' : '/graphql', options.baseURL), {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        signal: AbortSignal.timeout(options.timeoutMs ?? 8000),
        body: JSON.stringify({
            operationName: 'IssueGuestToken',
            query: 'mutation IssueGuestToken { issueGuestToken { playerId token expiresAt } }',
        }),
    });
    if (!response.ok)
        throw Error('Guest access unavailable');
    const body = await response.json();
    const guest = body?.data?.issueGuestToken;
    if (!guest?.token || !guest.playerId || !guest.expiresAt)
        throw Error(body?.errors?.[0]?.message ?? 'Invalid guest response');
    return guest;
}
export class MillsClient {
    ws;
    options;
    pending = new Map();
    constructor(ws, options) {
        this.ws = ws;
        this.options = options;
    }
    /** Resolves after sending Connect. The protocol has no acknowledgement frame. */
    static async connect(token, options = {}) {
        if (!token)
            throw Error('Missing token');
        const url = endpoint(options.region ? '/' + options.region + '/ws' : '/ws', options.baseURL);
        url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
        const ws = new WebSocket(url, 'mme.v1');
        const client = new MillsClient(ws, options);
        ws.onmessage = event => client.receive(event.data);
        return new Promise((resolve, reject) => {
            const timeout = setTimeout(() => { reject(Error('Connection timed out')); ws.close(); }, options.timeoutMs ?? 8000);
            ws.onopen = () => {
                clearTimeout(timeout);
                client.send(['v1:socket.connect', { token }]);
                resolve(client);
            };
            ws.onclose = event => {
                clearTimeout(timeout);
                const err = Error('Connection closed');
                reject(err);
                for (const p of client.pending.values())
                    p.finish(err);
                options.onClose?.(event);
            };
        });
    }
    get connected() { return this.ws.readyState === WebSocket.OPEN; }
    createRoom(data) {
        return this.request(['v1:room.create', data], 'createdRoom');
    }
    startSession(data) {
        return this.request(['v1:session.start', data], 'startedSession');
    }
    joinRoom(data) { return this.request(['v1:room.join', data], 'joinedRoom'); }
    attach(data, stream = 1) {
        if (!stream)
            throw Error('Attach needs a session stream');
        return this.request(['v1:session.attach', { ...data, stream }]);
    }
    input({ kind, data, ...frame }, stream = 1) {
        if (!stream)
            throw Error('Input needs a session stream');
        this.send([kind, { ...frame, ...data, stream }]);
    }
    /** Send the local offer first. Subsequent trickled candidates use its stream. */
    offer(pc, ticket, stream, source) {
        if (!pc.localDescription)
            throw Error('Missing local offer');
        this.description({ ticket, description: { type: 'offer', sdp: pc.localDescription.sdp, source: source || undefined } }, stream);
        pc.addEventListener('icecandidate', ({ candidate: c }) => {
            if (!c?.candidate || !this.connected)
                return;
            this.candidates([{ candidate: c.candidate, sdpMid: c.sdpMid ?? undefined,
                    sdpMLineIndex: c.sdpMLineIndex ?? undefined, usernameFragment: c.usernameFragment ?? undefined }], stream);
        });
    }
    description(data, stream) {
        if (!stream)
            throw Error('Signaling needs a session stream');
        this.send(['v1:media.description', { ...data, stream }]);
    }
    candidates(candidates, stream) {
        if (!stream || !candidates.length || candidates.length > 16)
            throw Error('Invalid candidate batch');
        this.send(['v1:media.candidates', { candidates, stream }]);
    }
    stopMedia(ticket, stream) {
        if (!stream)
            throw Error('Signaling needs a session stream');
        this.send(['v1:media.stop', { ticket, stream }]);
    }
    disconnect() {
        if (this.connected)
            this.send(['v1:socket.disconnect', {}]);
        this.ws.close();
    }
    send(packet) {
        if (!this.connected)
            throw Error('Connection closed');
        const stream = packet[1].stream ?? 0;
        if (!Number.isInteger(stream) || stream < 0 || stream > 65535)
            throw Error('Invalid stream');
        const text = JSON.stringify(packet);
        if (encode.encode(text).length > 65536)
            throw Error('Payload too large');
        this.ws.send(text);
    }
    request(packet, result) {
        return new Promise((resolve, reject) => {
            const id = crypto.randomUUID();
            const [type, fields] = packet;
            packet[1] = { ...fields, messageId: id };
            this.send(packet);
            const timeout = setTimeout(() => finish(Error(type + ' timed out')), this.options.timeoutMs ?? 8000);
            const finish = (err, value) => {
                clearTimeout(timeout);
                this.pending.delete(id);
                if (err)
                    reject(err);
                else
                    resolve(value);
            };
            this.pending.set(id, { stream: fields.stream ?? 0, type: type === 'v1:session.attach' ? 'v1:session.attachAck' : type, result, finish });
        });
    }
    receive(packet) {
        try {
            if (typeof packet !== 'string' || encode.encode(packet).length > 65536)
                throw Error('Invalid frame');
            const pair = JSON.parse(packet);
            if (!Array.isArray(pair) || pair.length !== 2 || typeof pair[0] !== 'string' ||
                !/^v1:[a-z][a-zA-Z0-9]*\.[a-z][a-zA-Z0-9]*$/.test(pair[0]) ||
                !pair[1] || typeof pair[1] !== 'object' || Array.isArray(pair[1]))
                throw Error('Invalid frame');
            const [type, { stream = 0, ...fields }] = pair;
            if (!Number.isInteger(stream) || stream < 0 || stream > 65535)
                throw Error('Invalid frame');
            const pending = this.pending.get(fields.requestId);
            if (pending && pending.stream === stream) {
                if (fields.error)
                    pending.finish(Error(fields.error.code));
                else if (pending.type === type)
                    pending.finish(undefined, pending.result ? fields[pending.result] : fields);
            }
            else if (fields.error)
                this.options.onError?.(Error(fields.error.code));
            else if (type === 'v1:simulation.stateUpdate' && stream) {
                const { lane, generation, sequence, tick, ack, ...data } = fields;
                this.options.onState?.({ kind: type, lane, generation, sequence, tick, ack, data });
            }
            else if (type === 'v1:media.description' && stream) {
                const d = fields.description;
                if (!d || !['offer', 'answer'].includes(d.type) || typeof d.sdp !== 'string')
                    throw Error('Invalid frame');
                this.options.onDescription?.(d, stream);
            }
            else if (type === 'v1:media.candidates' && stream) {
                const batch = fields.candidates;
                if (!Array.isArray(batch) || !batch.length || batch.length > 16 || batch.some(c => typeof c?.candidate !== 'string'))
                    throw Error('Invalid frame');
                this.options.onCandidates?.(batch, stream);
            }
        }
        catch (error) {
            this.options.onError?.(error instanceof SyntaxError ? Error('Invalid frame') : error);
        }
    }
}
export { WasmSessionRunner } from '@millsmess/wasm-engine';

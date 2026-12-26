import test, { type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { type InputFrame, MillsClient, issueGuestToken } from '../dist/index.js';

const baseURL = 'https://skiff.example';
const options = { baseURL, timeoutMs: 200 };
const json = (value: unknown) => new Response(JSON.stringify(value));
const joinData: Parameters<MillsClient['joinRoom']>[0] = {
  roomId: 'a',
  role: 'player',
  idempotencyKey: 'join',
  simulationEncodings: ['json'],
};
const attachData: Parameters<MillsClient['attach']>[0] = {
  protocol: 1,
  supported: [1],
  schemaHash: 'a'.repeat(32),
  clientBuild: 'test',
  ticket: 'ticket',
  simulationEncodings: ['json'],
  nextInputSequence: '1',
};
const input: InputFrame = {
  kind: 'InputFrame',
  lane: 'unreliable-sequenced',
  sequence: '1',
  generation: '1',
  tick: '1',
  ack: { ackBits: 0, ackSequence: '0' },
  data: { entries: [{ tickBack: 0, payload: 'AQ==' }], resync: false },
};
const signal = { action: 'description', description: 'test' } as const;
class Socket {
  static region = '';
  static OPEN = 1;
  static auto = true;
  readyState = 0;
  static current: Socket;
  sent: { stream: number; type: string; messageId: string; data: unknown }[] = [];
  onopen!: () => void;
  onclose!: (event: object) => void;
  onmessage!: (event: { data: unknown }) => void;
  constructor(url: URL, protocol: string) {
    Socket.current = this;
    assert.equal(url.href, 'wss://skiff.example' + Socket.region + '/ws');
    assert.equal(protocol, 'mme.v1');
    if (Socket.auto)
      queueMicrotask(() => {
        this.readyState = 1;
        this.onopen();
      });
  }
  send(bytes: Uint8Array) {
    assert.ok(bytes instanceof Uint8Array);
    const stream = new DataView(bytes.buffer).getUint16(0);
    const message = JSON.parse(new TextDecoder().decode(bytes.subarray(2)));
    this.sent.push({ stream, ...message });
  }
  close() {
    this.readyState = 3;
    this.onclose({});
  }
  receive(stream: number, message: unknown) {
    const data = new TextEncoder().encode(JSON.stringify(message));
    const frame = new Uint8Array(data.length + 2);
    new DataView(frame.buffer).setUint16(0, stream);
    frame.set(data, 2);
    this.onmessage({ data: frame.buffer });
  }
}
function sockets(t: TestContext) {
  const saved = globalThis.WebSocket;
  Object.assign(globalThis, { WebSocket: Socket });
  t.after(() => {
    globalThis.WebSocket = saved;
    Socket.auto = true;
    Socket.region = '';
  });
}

test('regional API paths', async t => {
  sockets(t);
  Socket.region = '/eu';
  t.mock.method(globalThis, 'fetch', async (url: URL) => {
    assert.equal(url.pathname, '/eu/graphql');
    return json({data:{issueGuestToken:{token:'token',playerId:'id',expiresAt:'2030'}}});
  });
  const regional = {...options, region: 'eu' as const};
  const {token} = await issueGuestToken(regional);
  (await MillsClient.connect(token, regional)).disconnect();
});

test('Inspector guest mutation and errors', async (t) => {
  const guest = { playerId: 'user', token: 'guest', expiresAt: '2030-01-01' };
  const fetch = t.mock.method(globalThis, 'fetch', async (url: URL, req: { body: string }) => {
    assert.equal(url.pathname, '/graphql');
    assert.equal(JSON.parse(req.body).operationName, 'IssueGuestToken');
    return json({ data: { issueGuestToken: guest } });
  });
  assert.deepEqual(await issueGuestToken(options), guest);
  fetch.mock.mockImplementation(async () => new Response(null, { status: 503 }));
  await assert.rejects(issueGuestToken(options), /unavailable/);
  fetch.mock.mockImplementation(async () => json({ errors: [{ message: 'rate-limited' }] }));
  await assert.rejects(issueGuestToken(options), /rate-limited/);
});

test('connect, correlated requests, attach, binary streams and disconnect', async (t) => {
  sockets(t);
  const events: (string | number)[] = [];
  const c = await MillsClient.connect('guest', {
    ...options,
    onState: (s) => events.push(s.kind),
    onSignal: (s, id) => events.push(id),
    onClose: () => events.push('closed'),
    onError: (e) => events.push(e.message),
  });
  const ws = Socket.current;
  assert.equal(ws.sent[0].type, 'Connect');
  assert.deepEqual(ws.sent[0].data, { token: 'guest' });
  const creation = c.createRoom({
    gameId: 'skiff',
    regionId: 'us',
    idempotencyKey: 'create',
    settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
  });
  const start = c.startSession({ roomId: 'a', idempotencyKey: 'start' });
  const [, first, second] = ws.sent;
  ws.receive(0, { type: 'StartSession', data: { requestId: second.messageId, result: { sessionId: 's' } } });
  ws.receive(0, { type: 'CreateRoom', data: { requestId: first.messageId, result: { roomId: 'a' } } });
  assert.equal((await creation).roomId, 'a');
  assert.equal((await start).sessionId, 's');
  const join = c.joinRoom(joinData);
  ws.receive(0, {
    type: 'JoinRoom',
    data: { requestId: ws.sent.at(-1)!.messageId, error: { code: 'room-full' } },
  });
  await assert.rejects(join, /room-full/);
  const attach = c.attach(attachData, 4);
  const requestId = ws.sent.at(-1)!.messageId;
  ws.receive(3, { type: 'AttachAck', data: { requestId, protocol: 0 } });
  ws.receive(4, { type: 'AttachAck', data: { requestId, protocol: 1 } });
  assert.equal((await attach).protocol, 1);
  c.input(input);
  assert.equal(ws.sent.at(-1)!.stream, 1);
  c.signal(signal, 42);
  assert.equal(ws.sent.at(-1)!.type, 'WebRTCSignal');
  ws.receive(1, { kind: 'StateUpdate', data: {} });
  ws.receive(42, { type: 'WebRTCSignal', data: {} });
  ws.receive(2, { data: { error: { code: 'denied' } } });
  ws.onmessage({ data: 'text' });
  for (const send of [
    () => c.input(input, 0),
    () => c.signal(signal, 0),
    () => c.attach(attachData, 0),
    () => c.signal(signal, 65536),
    () => c.input({ ...input, sequence: '1'.repeat(65537) }),
  ])
    assert.throws(send);
  const pending = c.joinRoom(joinData);
  c.disconnect();
  await assert.rejects(pending, /closed/);
  assert.equal(ws.sent.at(-1)!.type, 'Disconnect');
  assert.deepEqual(events, ['StateUpdate', 42, 'denied', 'Invalid frame', 'closed']);
  assert.throws(() => c.input(input), /closed/);
});

test('missing credentials and connection or request timeout', async (t) => {
  sockets(t);
  await assert.rejects(MillsClient.connect('', options), /Missing/);
  const short = { baseURL, timeoutMs: 10 };
  const c = await MillsClient.connect('guest', short);
  await assert.rejects(c.joinRoom(joinData), /timed out/);
  c.disconnect();
  Socket.auto = false;
  await assert.rejects(MillsClient.connect('guest', short), /timed out/);
});

test('default same-origin URL, guest response shape', async (t) => {
  const saved = globalThis.location;
  Object.assign(globalThis, { location: new URL('https://skiff.example/game') });
  t.after(() => {
    globalThis.location = saved;
  });
  sockets(t);
  const c = await MillsClient.connect('guest');
  c.disconnect();
  t.mock.method(globalThis, 'fetch', async () => json({}));
  await assert.rejects(issueGuestToken(), /Invalid guest response/);
});

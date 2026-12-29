import test, { type TestContext } from 'node:test';
import assert from 'node:assert/strict';
import { BinaryView, SessionLink, sessionTransport, type InputFrame, MillsClient, listRegions, regionSocket, roomRegion, issueGuestToken } from '../dist/index.js';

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
  kind: 'v1:simulation.input',
  lane: 'unreliable-sequenced',
  sequence: '1',
  generation: '1',
  tick: '1',
  ack: { ackBits: 0, ackSequence: '0' },
  data: { entries: [{ tickBack: 0, payload: 'AQ==' }], resync: false },
};
const signal = { description: {type:'offer',sdp:'test'} } as const;
class Socket {
  static region = '';
  static OPEN = 1;
  static auto = true;
  readyState = 0;
  static current: Socket;
  sent: [string, Record<string,any>][] = [];
  onopen!: () => void;
  onclose!: (event: object) => void;
  onmessage!: (event: { data: unknown }) => void;
  constructor(url: URL, protocol: string) {
    Socket.current = this;
    assert.equal(url.href, 'wss://skiff.example' + Socket.region + '/');
    assert.equal(protocol, 'mme.v1');
    if (Socket.auto)
      queueMicrotask(() => {
        this.readyState = 1;
        this.onopen();
        this.receive('v1:player.connected', {region: Socket.region === '/eu' ? 'eu' : 'us', player: {playerId: 'user', connectionId: 'c'}});
      });
  }
  send(text: string) {
    assert.equal(typeof text, 'string');
    const packet=JSON.parse(text);
    assert.ok(Array.isArray(packet) && packet.length===2 && !Array.isArray(packet[1]));
    this.sent.push(packet as [string, Record<string,any>]);
  }
  close() {
    this.readyState = 3;
    this.onclose({});
  }
  receive(name:string, fields: unknown) {
    this.onmessage({data:JSON.stringify([name,fields])});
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
    assert.equal(url.pathname, '/graphql');
    return json({data:{issueGuestToken:{token:'token',playerId:'id',expiresAt:'2030'}}});
  });
  const regional = {...options, region: 'eu' as const};
  const {token} = await issueGuestToken(regional);
  const client = await MillsClient.connect(token, regional);
  assert.equal(client.region, 'eu');
  assert.equal(client.player.connectionId, 'c');
  client.disconnect();
  Socket.region = '/custom';
  (await MillsClient.connect(token, {socketURL: 'wss://skiff.example/custom/'})).disconnect();
});

test('Notary selects a single default, while an invitation selects its home region', async t => {
  const regions = [
    { regionId: 'us', socketAddresses: ['/us/'] },
    { regionId: 'eu', socketAddresses: ['wss://eu.example/'] },
  ];
  const valid = { directoryRevision: 2, defaultId: 'eu', regions };
  const fetch = t.mock.method(globalThis, 'fetch', async (url: URL) => {
    assert.equal(url.pathname, '/regions');
    return json(valid);
  });
  const dir = await listRegions(options);
  assert.equal(regionSocket(dir), 'wss://eu.example/');
  assert.equal(regionSocket(dir, roomRegion('00ABCDEFGH')), '/us/');
  assert.throws(() => regionSocket(dir, 'missing'), /unavailable/);
  for (const bad of [{directoryRevision: 0}, {defaultId: 'missing'}, {regions: [regions[1], regions[1]]}]) {
    fetch.mock.mockImplementation(async () => json({...valid, ...bad}));
    await assert.rejects(listRegions(options), /Invalid/);
  }
  fetch.mock.mockImplementation(async () => new Response(null, {status: 503}));
  await assert.rejects(listRegions(options), /unavailable/);
});

test('Notary guest mutation and errors', async (t) => {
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

test('connect, correlated requests, attach, named streams and disconnect', async (t) => {
  sockets(t);
  const events: (string | number)[] = [];
  const c = await MillsClient.connect('guest', {
    ...options,
    onState: (s) => events.push(s.kind),
    onDescription: (s, id) => events.push(id),
    onCandidates: (batch) => events.push(batch.length),
    onClose: () => events.push('closed'),
    onError: (e) => events.push(e.message),
  });
  const ws = Socket.current;
  assert.deepEqual(ws.sent[0], ['v1:socket.connect',{token:'guest'}]);
  const creation = c.createRoom({
    gameId: 'skiff',
    regionId: 'us',
    idempotencyKey: 'create',
    settings: { visibility: 'unlisted', maxPlayers: 6, maxSpectators: 0 },
  });
  const start = c.startSession({ roomId: 'a', idempotencyKey: 'start' });
  const [, first, second] = ws.sent;
  ws.receive('v1:session.start', {requestId:second[1].messageId,startedSession:{sessionId:'s'}});
  ws.receive('v1:room.create', {requestId:first[1].messageId,createdRoom:{roomId:'a'}});
  assert.equal((await creation).roomId, 'a');
  assert.equal((await start).sessionId, 's');
  const join = c.joinRoom(joinData);
  ws.receive('v1:room.join',{requestId:ws.sent.at(-1)![1].messageId,error:{code:'room-full'}});
  await assert.rejects(join,/room-full/);
  const attach = c.attach(attachData,4);
  const requestId=ws.sent.at(-1)![1].messageId;
  ws.receive('v1:session.attachAck',{stream:3, requestId,protocol:0});
  ws.receive('v1:session.attachAck',{stream:4, requestId,protocol:1});
  assert.equal((await attach).protocol,1);
  c.input(input);
  assert.equal(ws.sent.at(-1)![1].stream,1);
  c.description(signal,42);
  assert.deepEqual(ws.sent.at(-1),['v1:media.description',{...signal,stream:42}]);
  ws.receive('v1:simulation.stateUpdate',{stream:1});
  ws.receive('v1:media.description',{stream:42,description:{type:'answer',sdp:'test'}});
  const candidates=[{candidate:'first'},{candidate:'second'}];
  c.candidates(candidates,42);
  assert.deepEqual(ws.sent.at(-1),['v1:media.candidates',{stream:42,candidates}]);
  ws.receive('v1:media.candidates',{stream:42,candidates});
  let candidate!: (event: RTCPeerConnectionIceEvent) => void;
  const pc={localDescription:{sdp:'test'},addEventListener(_:string, cb:typeof candidate){ candidate=cb; }} as unknown as RTCPeerConnection;
  c.offer(pc,'ticket',42);
  candidate({candidate:{candidate:'late',sdpMLineIndex:0}} as RTCPeerConnectionIceEvent);
  assert.deepEqual(ws.sent.at(-1),['v1:media.candidates',{stream:42,candidates:[{candidate:'late',sdpMLineIndex:0}]}]);
  candidate({candidate:null} as RTCPeerConnectionIceEvent);
  c.stopMedia('ticket',42);
  ws.receive('v1:media.description',{stream:2,error:{code:'denied'}});
  ws.onmessage({data:'text'});
  for(const send of [
    ()=>c.input(input,0), ()=>c.description(signal,0), ()=>c.attach(attachData,0),
    ()=>c.description(signal,65536), ()=>c.stopMedia('ticket',0),
    ()=>c.candidates([],2), ()=>c.candidates(candidates,0), ()=>c.candidates(Array(17).fill(candidates[0]),2),
    ()=>c.offer({} as RTCPeerConnection,'ticket',2),
    ()=>c.input({...input,sequence:'1'.repeat(65537)}),
  ]) assert.throws(send);
  const pending = c.joinRoom(joinData);
  c.disconnect();
  await assert.rejects(pending, /closed/);
  assert.deepEqual(ws.sent.at(-1), ['v1:socket.disconnect',{}]);
  assert.deepEqual(events, ['v1:simulation.stateUpdate', 42, 2, 'denied', 'Invalid frame', 'closed']);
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

test('reject malformed socket tuples and media fields', async t=>{
  sockets(t);
  const errors: string[]=[];
  const client=await MillsClient.connect('guest',{...options,onError:e=>errors.push(e.message)});
  const ws=Socket.current;
  const bad=[
    {}, [], ['v1:player.update',{},{}], [1,{}], ['Connect',{}], ['v1:room.join',null], ['v1:room.join',[]],
    ['v1:media.description',{stream:-1}], ['v1:media.description',{stream:65536}],
    ['v1:media.description',{stream:2,description:'string'}],
    ['v1:media.description',{stream:2,description:{type:'offer'}}],
    ['v1:media.candidates',{stream:2,candidates:[{}]}],
    ['v1:media.candidates',{stream:2,candidates:[]}],
    ['v1:media.candidates',{stream:2,candidates:Array(17).fill({candidate:'x'})}],
    ['v1:media.candidates',{stream:2,candidates:'string'}],
  ];
  for (const packet of bad) ws.onmessage({data:JSON.stringify(packet)});
  ws.onmessage({data:new ArrayBuffer(8)});
  ws.onmessage({data:' '.repeat(65537)});
  assert.deepEqual(errors,Array(bad.length+2).fill('Invalid frame'));
  client.disconnect();
});

test('wait for a private admission event and reject malformed identities', async t => {
  sockets(t);
  Socket.auto = false;
  const waiting = MillsClient.connect('guest', options);
  Socket.current.onopen();
  Socket.current.receive('v1:player.connected', {region:'eu',player:{playerId:'user'}});
  await assert.rejects(waiting, /Invalid player connection/);
});

test('read stable regional room IDs', () => {
  assert.equal(roomRegion('00ABCD2345'), 'us');
  assert.equal(roomRegion('01ABCDEFGH'), 'eu');
  for (const id of ['02ABCDEFGH','00-ABCDEFGH','01ABCDEFG','us-ABCDEFGH','0012345678']) {
    assert.throws(() => roomRegion(id), /Invalid room ID/);
  }
});

test('session transport choices, probes, state recovery and input',async t=>{
  assert.equal(sessionTransport('web',true),'websocket');
  assert.equal(sessionTransport('web',false),'webrtc-unordered');
  assert.equal(sessionTransport('desktop',true),'tcp');
  assert.equal(sessionTransport('mobile',false),'udp');
  sockets(t);
  const c=await MillsClient.connect('guest',options);
  const ws=Socket.current;
  const samples:number[]=[],timings:string[]=[];
  const link=new SessionLink('webrtc-unordered',c,(tick,ack,data)=>samples.push(tick,ack,...data),mode=>timings.push(mode));
  const packets:ArrayBuffer[]=[];
  let receive:(m:{data:ArrayBuffer})=>void;
  const dc={readyState:'open',send(data:ArrayBuffer){packets.push(data)},addEventListener(_:string,h:typeof receive){receive=h}};
  assert.throws(()=>link.input(1,1,new Uint8Array()),/size/);
  assert.throws(()=>link.input(1,1,Uint8Array.of(1)),/closed/);
  link.bind('webrtc-unordered',dc);
  const ping=link.ping();
  const [name,fields]=ws.sent.at(-1)!;
  assert.equal(name,'v1:session.ping');
  ws.receive(name,{requestId:fields.messageId,stream:1});
  await ping;
  assert.deepEqual([...new Uint8Array(packets[0])],[0,0,0,0,1]);
  const send=(...v:number[])=>receive({data:Uint8Array.of(...v).buffer});
  send(1);
  send(0,0,0,0,1,0,0,0,4);
  send(0,0,0,0,1,0,0,0,4);
  assert.deepEqual(timings,['websocket','webrtc-unordered']);
  assert.deepEqual([...new Uint8Array(packets[1])],[255]);
  for(const n of [4,4,3])send(2,0,0,0,n,0,0,0,2,9);
  assert.deepEqual(samples,[4,2,9]);
  link.input(2,3,Uint8Array.of(7,8));
  assert.deepEqual([...new Uint8Array(packets[2])],[1,0,0,0,2,7,8]);
  const wsLink=new SessionLink('websocket',c,()=>{},()=>{});
  wsLink.input(3,5,Uint8Array.of(1));
  assert.equal(ws.sent.at(-1)![0],'v1:simulation.input');
  c.disconnect();
});

test('binary state rejects reordered packets and requests a baseline on a gap', () => {
  const view = new BinaryView();
  assert.throws(() => view.apply(1, Uint8Array.of(128)), /unsigned/);
  assert.equal(view.apply(1, Uint8Array.of(1)), null);
  view.apply(1, Uint8Array.of(0, 5));
  for (const bad of [[1, 0], [1, 4, 9]]) assert.throws(() => view.apply(2, Uint8Array.from(bad)), /run/);
  const sent:number[][] = [], accepted:number[][] = [];
  let receive:(m:{data:ArrayBuffer})=>void;
  const link = new SessionLink('webrtc-unordered', {ping:async()=>0,input(){}},
    (tick,ack,data)=>accepted.push([tick,ack,...data]),()=>{},true);
  link.bind('webrtc-unordered',{readyState:'open', addEventListener(_,h){receive=h},
    send(data){sent.push(Array.from(new Uint8Array(data)))}});
  const send = (...v:number[])=>receive({data:Uint8Array.of(...v).buffer});
  send(3,126,0,0,1,2,3);
  send(3,127,1,1,5,8,7);
  send(3,126,0,0,4);
  send(3,129,1,3,1,0,4);
  send(3,129,1,3,1,0,4); // no extra requests while a full update is in flight
  send(3,130,1,3,0,9);
  assert.deepEqual(accepted, [[126,0,1,2,3],[127,1,1,8,7],[130,3,9]]);
  link.input(129,130,Uint8Array.of(7,8,9));
  assert.deepEqual(sent, [[255],[4,129,1,7,8,9]]);
});

test('an outstanding WebSocket request does not stall RTC probes', async () => {
  const wait = Promise.withResolvers<number>();
  const times: number[] = [];
  let sent = 0, calls = 0;
  const link = new SessionLink('webrtc-unordered', {
    ping() { calls++; return wait.promise; }, input() {},
  }, () => {}, (_, ms) => times.push(ms));
  link.bind('webrtc-unordered', {
    readyState: 'open', send() { sent++; }, addEventListener() {},
  });
  const first = link.ping();
  await link.ping();
  assert.equal(sent, 2);
  assert.equal(calls, 1);
  wait.resolve(1200);
  await first;
  assert.deepEqual(times, [NaN, 1200]);
});

import type { MessageByID } from '../generated/js/index.js';
import { identifiers } from '../contracts/core.ts';
import type { Store } from '../contracts/types.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { buildSchema, graphql } from 'graphql';
import { actors, consumers, flows, messages, readJSON, schema } from '../scripts/model.ts';
import { validateSocketPacket, validateMessage, parseMessage, messageTypes, routes } from '../generated/js/index.js';

type Example<K extends string> = K extends keyof MessageByID ? MessageByID[K] : never;
const sample = <K extends string>(id: K) => readJSON<Example<K>>('contracts/examples/' + id + '.json');

test('every example round trips on each declared channel', async () => {
  assert.deepEqual(
    messageTypes,
    messages.map((m) => m.name),
  );
  for (const { id, hops } of messages) {
    const value = await sample(id);
    assert.deepEqual(routes.find((r) => r.id === id)!.hops, hops);
    for (const [, , channel] of hops)
      assert.deepEqual(parseMessage(JSON.stringify(value), channel), value, id);
    assert(!validateMessage(value, 'UnknownChannel'));
  }
});

test('entity IDs reference named types in service messages and socket tuples', () => {
  assert(!Object.hasOwn(schema.$defs, 'ID'));
  function visit(node: unknown) {
    if (!node || typeof node !== 'object') return;
    if ('properties' in node && node.properties && typeof node.properties === 'object') {
      for (const [field, value] of Object.entries(node.properties)) {
        if (!/Ids?$/.test(field)) continue;
        const scalar = field.endsWith('Ids') ? value.items : value;
        const name = scalar.$ref?.split('/').at(-1);
        assert(name?.endsWith('ID') && Object.hasOwn(identifiers, name), field);
      }
    }
    Object.values(node).forEach(visit);
  }
  visit(schema);
});

test('session mute only controls audio and video', async () => {
  const mute = await sample('SetMute');
  for (const medium of ['audio', 'video', 'text']) {
    const value = { ...mute, data: { ...mute.data, medium } };
    assert.equal(validateMessage(value, 'Session'), medium !== 'text');
  }
});

test('only an admitted guest receives PlayerConnected', async () => {
  const guest = flows.find((f) => f.id === 'GuestConnection');
  assert(guest);
  assert.deepEqual(guest.steps, [
    ['client', 'Socket', 'Connect'],
    ['Socket', 'client', 'PlayerConnected'],
    ['client', 'Socket', 'Disconnect'],
  ]);
  const connect = await sample('Connect');
  const disconnect = await sample('Disconnect');
  assert.deepEqual(Object.keys(connect.data), ['token']);
  assert(validateMessage(connect, 'Control'));
  for (const data of [
    {},
    { token: '' },
    { token: '   ' },
    { username: 'guest' },
    { credential: 'legacy' },
    { token: 'synthetic', username: 'guest' },
    { token: 'synthetic', simulationEncodings: ['json'] },
    { token: 'synthetic', playerId: 'another' },
  ]) {
    assert(!validateMessage({ ...connect, data }), 'Connect data must contain only a token');
  }
  assert(!validateMessage({ ...disconnect, data: { connectionId: 'another' } }));
  assert(!validateMessage(connect, 'Session'));
  assert(!validateMessage(disconnect, 'Placement'));
});

test('global player channels isolate admissions from targeted disconnects', async () => {
  const admit = await sample('AdmitConnection');
  const evict = await sample('ConnectionSuperseded');
  assert(validateMessage(admit, 'PlayerConnects'));
  assert(validateMessage(evict, 'PlayerDisconnects'));
  assert.equal(validateMessage(admit, 'PlayerDisconnects'), false);
  assert.equal(validateMessage(evict, 'PlayerConnects'), false);
  assert(!validateMessage({ ...admit, data: { ...admit.data, playerId: 'other' } }));
  assert(!validateMessage({ ...evict, data: { connectionId: 'stale' } }));
  for (const message of [admit, evict]) {
    assert.equal(validateMessage(message, 'Control'), false);
    assert.equal(validateMessage(message, 'Placement'), false);
  }
});

test('temporary token issuance goes directly to Notary and verification stays private', async () => {
  assert.deepEqual(actors, ['client', 'operator', 'api']);
  const operations = routes.filter((r) => r.channel === 'GraphQL');
  assert.deepEqual(
    operations.map((r) => r.id),
    ['IssueGuestToken'],
  );
  assert.deepEqual(operations[0].hops, [['client', 'Notary', 'GraphQL']]);
  const operation = await sample('IssueGuestToken');
  assert.equal(validateMessage(operation, 'Control'), false);
  assert.equal(validateMessage(operation, 'Placement'), false);
  for (const variables of [
    {},
    { username: '' },
    { username: 'guest', role: 'admin' },
    { username: 'guest', playerId: 'another' },
  ]) {
    assert(!validateMessage({ ...operation, variables }, 'GraphQL'));
  }
  assert(!validateMessage({ ...operation, operationName: 'VerifyToken' }));
  const auth = await sample('VerifyToken');
  assert.deepEqual(routes.find((r) => r.id === 'VerifyToken')!.hops, [['Socket', 'Notary', 'TokenVerification']]);
  assert(validateMessage(auth, 'TokenVerification'));
  assert(!validateMessage(auth, 'Control'));
  assert(!validateMessage(auth, 'GraphQL'));
});

test('the temporary token mutation takes no registration data', async () => {
  const schema = buildSchema(
    await readFile(new URL('../contracts/notary.graphql', import.meta.url), 'utf8'),
  );
  const mutations = schema.getMutationType()!.getFields();
  assert.deepEqual(Object.keys(mutations), ['issueGuestToken', 'registerGuest', 'registerMember', 'signIn', 'renewCredential']);
  assert.deepEqual(mutations.issueGuestToken.args, []);
  assert.deepEqual(mutations.registerMember.args.map((arg) => arg.name), ['registration', 'guestToken']);
  assert.deepEqual(mutations.registerGuest.args.map((arg) => arg.name), ['username']);
  assert.equal(await readFile(new URL('../../specs/mme/notary.graphql', import.meta.url), 'utf8'),
    await readFile(new URL('../contracts/notary.graphql', import.meta.url), 'utf8'));
  const connect = await sample('Connect');
  const { query, operationName } = await sample('IssueGuestToken');
  const access = {
    playerId: 'player-example',
    token: 'synthetic-guest',
    expiresAt: '2026-09-08T12:00:10.000Z',
  };
  const response = await graphql({
    schema,
    source: query,
    operationName,
    rootValue: { issueGuestToken: () => access },
  });
  assert.equal(response.errors, undefined);
  const result = response.data?.issueGuestToken;
  assert(result && typeof result === 'object' && 'token' in result);
  assert.deepEqual({ ...result }, access);
  assert(validateMessage({ ...connect, data: { token: result.token } }, 'Control'));
  assert(!validateMessage({ ...connect, data: result }, 'Control'));
});

test('issuance and refusal create no presence or account', () => {
  for (const id of ['GuestToken', 'GuestTokenRefused', 'ConnectionRefused']) {
    const { steps } = flows.find((f) => f.id === id)!;
    assert(!steps.some(([, , type]) => type === 'ReportPresence'), id);
    if (id !== 'ConnectionRefused') {
      assert(steps.every(([a, b]) => [a, b].every((p) => ['client', 'Notary'].includes(p))));
    }
  }
  const rejected = flows.find((f) => f.id === 'ConnectionRefused');
  assert(rejected);
  assert(!rejected.steps.some(([, , type]) => type === 'IssueGuestToken'));
});

test('public control rejects missing fields, wrong versions and context overrides', async () => {
  const request = await sample('JoinRoom');
  for (const key of Object.keys(request)) {
    const partial: Record<string, unknown> = { ...request };
    delete partial[key];
    assert(!validateMessage(partial), key);
  }
  for (const override of [
    { type: 'Unknown' },
    { version: '2.0.0' },
    { regionId: 'east' },
    { occurredAt: '2026-02-31T12:00:00.000Z' },
  ]) {
    assert(!validateMessage({ ...request, ...override }));
  }
  for (const patch of [{ role: 'admin' }, { roomId: '../room' }, { playerId: 'another' }]) {
    assert(!validateMessage({ ...request, data: { ...request.data, ...patch } }));
  }
});

test('a ticket or resume token is required at attach', async () => {
  const attach = await sample('Attach');
  const { ticket, ...data } = attach.data;
  assert(ticket);
  assert(!validateMessage({ ...attach, data }));
  const resumed = { ...attach, data: { ...data, resumeToken: 'synthetic-resume' } };
  assert(validateMessage(resumed, 'Session'));
  assert(!validateMessage(resumed, 'Control'));
});

test('room projections retain a control envelope inside the Socket queue message', async () => {
  const delivery = await sample('DeliverProjection');
  const body = Buffer.from(delivery.data.body, 'base64').toString();
  const projection = parseMessage(body, 'Control');
  assert('type' in projection && projection.type === 'v1:room.state');
  assert.equal(projection.type, delivery.data.projectionType);
  assert.equal(projection.data.room.roomId, delivery.data.roomId);
  assert(!validateMessage(projection, 'SocketTopic'));
  assert(!validateMessage(delivery, 'Control'));
});

test('player work is bound to the saga, player and fence', async () => {
  const join = await sample('SyncRoomMember');
  for (const patch of [{ sagaId: 'other' }, { key: 'other' }, { fence: undefined }, { hop: 4 }]) {
    assert(!validateMessage({ ...join, ...patch }));
  }
});

test('pressure offer and queue identities agree', async () => {
  const offer = await sample('SessionPressure');
  for (const patch of [{ key: 'other' }, { messageId: 'other' }, { expiresAt: offer.occurredAt }]) {
    assert(!validateMessage({ ...offer, ...patch }));
  }
});

test('decimal counters preserve the full signed 64-bit nonnegative range', async () => {
  const move = await sample('SessionMoved');
  for (const ownerEpoch of ['0', '9007199254740993', '9223372036854775807']) {
    const parsed = parseMessage(JSON.stringify({ ...move, ownerEpoch }));
    assert('type' in parsed && parsed.type === 'v1:session.moved');
    assert.equal(parsed.ownerEpoch, ownerEpoch);
  }
  for (const ownerEpoch of [9007199254740992, '01', '-1', '1e9', '9223372036854775808', '9'.repeat(20)]) {
    assert(!validateMessage({ ...move, ownerEpoch }));
  }
});

test('simulation uses kind, negotiated lanes and canonical bytes', async () => {
  const input = await sample('InputFrame');
  assert(!validateMessage({ ...input, lane: 'reliable-ordered' }));
  assert(!validateMessage({ ...input, type: 'InputFrame' }));
  input.data.entries = [{ tickBack: 0, payload: 'AQ==' }];
  assert(validateMessage(input));
  input.data.entries[0].payload = 'AR==';
  assert(!validateMessage(input));
});

test('budgets count encoded bytes, including whitespace', async () => {
  for (const [id, limit] of [
    ['Connect', 65536],
    ['SyncRoomMember', 16384],
    ['InputFrame', 1152],
  ] as const) {
    const encoded = JSON.stringify(await sample(id));
    const padded = encoded + ' '.repeat(limit - Buffer.byteLength(encoded));
    assert.doesNotThrow(() => parseMessage(padded));
    assert.throws(() => parseMessage(padded + ' '), /budget/);
  }
  assert.throws(() => parseMessage(' '.repeat(262145)), /ceiling/);
});

test('binary media packets cannot be dispatched as JSON simulation messages', async () => {
  const frame = await sample('InputFrame');
  for (const kind of ['AudioFrame', 'VideoChunk']) {
    assert(!messageTypes.some((type) => type === kind));
    assert(!validateMessage({ ...frame, kind }, 'Simulation'));
  }
});

test('frame delivery follows the negotiated lane and valid part bounds', async () => {
  const digest = await sample('DigestReport');
  assert.equal(digest.lane, 'reliable-ordered');
  const update = await sample('StateUpdate');
  assert(validateMessage({ ...update, lane: 'reliable-ordered' }));
  assert(validateMessage({ ...update, lane: 'reliable-unordered' }));
  assert(!validateMessage({ ...update, lane: 'unreliable-sequenced' }));
  for (const [name, index, count] of [
    ['Fragment', 'fragmentIndex', 'fragmentCount'],
    ['StateUpdate', 'partIndex', 'partCount'],
  ] as const) {
    const frame = await sample(name);
    assert('data' in frame);
    const data: Record<string, unknown> = frame.data;
    assert(!validateMessage({ ...frame, data: { ...data, [index]: data[count] } }));
  }
});

test('recording is local to Engine startup and leaves the session protocol unchanged', async () => {
  for (const id of ['CreateRoom', 'UpdateRoom', 'PlaceSession'] as const) {
    const message = await sample(id);
    const settings = 'settings' in message.data ? message.data.settings : message.data.profile;
    assert(settings);
    assert(validateMessage(message));
    for (const key of ['recording', 'recordingNarrowing', 'requiresRecording']) {
      assert(!Object.hasOwn(settings, key));
      Object.assign(settings, { [key]: key === 'requiresRecording' ? true : 'audio' });
      assert(!validateMessage(message), id);
      Reflect.deleteProperty(settings, key);
    }
  }
  const outcomes = messages.filter(m => /recording|playback|history/i.test(m.id));
  assert.deepEqual(outcomes.map(m => m.name).sort(), ['v1:recording.failed', 'v1:recording.ready']);
  for (const m of outcomes) {
    assert.deepEqual(m.hops, [['Engine','api','RecordingTopic']]);
    assert.deepEqual(consumers(m), []);
    assert.equal(m.delivery, 'queue');
  }
  const stores = await readJSON<Store[]>('contracts/stores.json');
  const owned = stores.filter((s) => s.owner === 'Engine');
  assert.deepEqual(
    owned.filter((s) => s.container_type === 'database').map((s) => s.id),
    ['EngineDatabase'],
  );
  const files = owned.find((s) => s.id === 'RecordingObjects');
  assert(files);
  assert.equal(files.container_type, 'objectStore');
  assert(files.records.some(([, key]) => key === '/roomid/sessionid/userid/playerid-startTime.container'));
  assert(files.records.some(([, key]) => key === '/roomid/sessionid/history.json'));
  const finish = flows.find((f) => f.id === 'FinishSession');
  assert(finish);
  assert(!finish.steps.some(([, , type]) => /recording|playback/i.test(type ?? '')));
});

test('Notary account queries use authenticated context and separate read from write', async () => {
  const request = await sample('DeleteAccount');
  const route = routes.find((r) => r.name === request.type);
  assert(route);
  assert.equal(route.kind, 'queries');
  assert.deepEqual(route.hops, [
    ['client', 'Socket', 'Control'],
    ['Socket', 'Notary', 'AccountAccess'],
  ]);
  assert.deepEqual(Object.keys(request.data), ['idempotencyKey']);
  for (const data of [{}, { ...request.data, playerId: 'other' }, { ...request.data, token: 'other' }]) {
    assert(!validateMessage({ ...request, data }));
  }
  const quota = await sample('GetQuota');
  assert.deepEqual(quota.data, {});
  assert(!validateMessage({ ...quota, data: { playerId: 'other' } }));
  const block = await sample('SetRoomBlock');
  for (const blocked of [true, false])
    assert(validateMessage({ ...block, data: { ...block.data, blocked } }));
  assert(!validateMessage({ ...block, data: { ...block.data, blocked: undefined } }));
});

test('each combined operation accepts only fields for the selected action', async () => {
  const sync = await sample('SyncRoomMember');
  assert('role' in sync.data);
  const { role, ...member } = sync.data;
  for (const action of ['join', 'admit', 'regroup'])
    assert(validateMessage({ ...sync, data: { ...member, action, role } }));
  const leave = { ...member, action: 'leave', reason: 'blocked' };
  assert(validateMessage({ ...sync, data: leave }));
  assert(!validateMessage({ ...sync, data: { ...leave, role } }));
  assert(!validateMessage({ ...sync, data: { ...member, action: 'leave' } }));
  for (const [id, data] of [
    ['SetTrackPublication', { action: 'unpublish', trackId: 'track' }],
    ['TrackChanged', { action: 'removed', trackId: 'track', reason: 'ended' }],
  ] as const) {
    const first = await sample(id);
    assert(validateMessage({ ...first, data }), id);
    assert(!validateMessage({ ...first, data: { ...first.data, ...data } }), id);
    assert(!validateMessage({ ...first, data: { ...data, action: 'unknown' } }), id);
  }
});

test('versioned wire names and structured media payloads', async () => {
  for (const {id, name, delivery, version} of messages) {
    assert.match(name, /^v[1-9]\d*:[a-z][a-zA-Z0-9]*\.[a-z][a-zA-Z0-9]*$/);
    assert.equal(name.split(':')[0], 'v'+version.split('.')[0]);
    if (delivery !== 'graphql') {
      const value = await readJSON<Record<string,unknown>>('contracts/examples/'+id+'.json');
      const field = delivery === 'frame' ? 'kind' : 'type';
      assert.equal(value[field],name);
      assert(!validateMessage({...value,[field]:id}));
    }
  }
  const offer = await sample('MediaDescription');
  const ice = await sample('MediaCandidates');
  assert.equal(offer.type,'v1:media.description');
  assert.equal(ice.type,'v1:media.candidates');
  assert(!validateMessage({...offer,data:{description:JSON.stringify(offer.data.description)}}));
  assert(validateMessage({...offer,data:{description:{type:'answer',sdp:'answer'}}}));
  for (const data of [[], ice.data.candidates, {candidate:'x'}, {candidates:[]}, {candidates:['x']}, {candidates:Array(17).fill({candidate:'x'})}]) {
    assert(!validateMessage({...ice,data}));
  }
});

test('public Socket messages always use a name and a keyed object', () => {
  const candidates = [{candidate:'first',sdpMLineIndex:0},{candidate:'second'}];
  assert(validateSocketPacket(['v1:socket.connect',{token:'guest'}]));
  assert(validateSocketPacket(['v1:player.connected',{region:'us',player:{playerId:'p',connectionId:'c'}}]));
  assert(!validateSocketPacket(['v1:region.list',{}]));
  assert(validateSocketPacket(['v1:media.candidates',{stream:2,candidates}]));
  assert(validateSocketPacket(['v1:media.description',{description:{type:'answer',sdp:'answer'}}]));
  assert(validateSocketPacket(['v1:room.create',{requestId:'req',createdRoom:{roomId:'room',revision:'1'}}]));
  for (const packet of [
    {type:'v1:socket.connect',data:{token:'guest'}},
    ['Connect',{token:'guest'}],['v2:socket.connect',{token:'guest'}],
    ['v1:media.description',{description:'string'}],
    ['v1:media.description',{type:'offer',sdp:'unkeyed'}],
    ['v1:media.candidates',candidates],['v1:media.candidates',{candidates},{}],
    ['v1:media.candidates',{candidates,stream:65536}],
    ['v1:room.create',{requestId:'req',roomId:'room',revision:'1'}],
    ['v1:token.verify',{token:'private'}]
  ]) assert(!validateSocketPacket(packet));
});

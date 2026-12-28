import type { Store } from '../contracts/types.ts';
import assert from 'node:assert/strict';
import { readFile, readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { Ajv } from 'ajv';
import addFormats from 'ajv-formats';
import matter from 'gray-matter';
import { buildSchema, parse, validate, getVariableValues, assertValidSchema } from 'graphql';
import { schema, messages, services, actors, root, readJSON, flows, component, entities } from './model.ts';

const api = buildSchema(await readFile(join(root, 'contracts/notary.graphql'), 'utf8'));
assertValidSchema(api);
const ajv = new Ajv({ strict: true, allErrors: true });
addFormats.default(ajv);
ajv.addSchema(schema);
const page = async (group: string, id: string) =>
  matter(await readFile(join(root, group, id, 'index.mdx'), 'utf8'));
const ids = (resources: { id: string }[]) => {
  const values = new Set(resources.map((r) => r.id));
  assert.equal(values.size, resources.length, 'Duplicate resource ID');
  return values;
};
const channels = ids(await readJSON('contracts/channels.json'));
const storage = await readJSON<Store[]>('contracts/stores.json');
const stores = ids(storage);
const shared = new Map([
  ['CoordinationStore', ['Inspector', 'Engine']],
  ['ServiceStreams', services],
]);
for (const service of services) {
  assert(
    storage.some(
      (s) => s.id === service + 'Database' && s.owner === service && s.container_type === 'database',
    ),
    service + ' requires its own database',
  );
}
for (const store of storage) {
  const { id, owner, readers, writers, technology, replication, records, rules } = store;
  const { content, data } = await page('containers', id);
  assert.equal(data.container_type, store.container_type);
  assert(replication?.trim() && content.includes(replication), id + ' missing replication notes');
  const allowed = shared.get(id) ?? [owner];
  assert.equal(owner === undefined, shared.has(id), id + ' ownership');
  assert(writers.length && records.length && technology && rules, id + ' missing storage contract');
  for (const role of [readers, writers]) {
    assert.equal(new Set(role).size, role.length);
    for (const service of role)
      assert(services.includes(service) && allowed.includes(service), id + ' access by ' + service);
  }
  for (const entity of store.entities ?? []) assert(Object.hasOwn(entities, entity), entity);
  const keys = new Set();
  for (const record of records) {
    assert(
      record.length === 4 && record.every((field) => field.trim() && !field.includes('|')),
      id + ' invalid storage row',
    );
    const key = record[1];
    assert(!keys.has(key) && content.includes('`' + key + '`'), id + ' duplicate or missing key ' + key);
    keys.add(key);
  }
}
for (const entity of Object.keys(entities)) {
  if (entity !== 'GameProfile')
    assert(
      storage.some((s) => s.entities?.includes(entity)),
      entity + ' has no storage mapping',
    );
}
const participants = new Set([...services, ...actors]);
const names = ids(messages);
assert.equal(new Set(messages.map(m => m.name)).size, messages.length);
assert.deepEqual(services.toSorted(), ['Engine', 'Inspector', 'Notary', 'Socket']);
assert.deepEqual((await readdir(join(root, 'services'))).sort(), services.toSorted());
for (const name of Object.keys(schema.$defs)) ajv.compile({ $ref: schema.$id + '#/$defs/' + name });

for (const { id, name, kind, version, delivery, hops, result, response } of messages) {
  assert(['commands', 'events', 'queries'].includes(kind));
  assert(['control', 'queue', 'frame', 'graphql'].includes(delivery));
  assert.equal(version, '1.0.0');
  if (result) assert(names.has(result), 'Unknown reply ' + result);
  assert(hops.length);
  const http =
    hops.some(([, , channel]) => ['GraphQL', 'Placement', 'PlayerConnects', 'TokenVerification', 'AccountAccess'].includes(channel)) || id === 'ListRegions';
  assert.equal(kind === 'queries', http, id + ' must use the kind for its transport');
  assert.equal(Boolean(response), http, id + ' must document the inline result of its HTTP exchange');
  if (http) assert(!result, 'HTTP responses must not create another message type');
  for (const [from, to, channel] of hops) {
    assert(channels.has(channel), 'Unknown channel ' + channel);
    assert(participants.has(from) && participants.has(to), 'Unknown participant for ' + id);
    assert(services.includes(from) || services.includes(to), 'No service for ' + id);
    if (channel === 'SocketTopic') assert.equal(id, 'DeliverProjection');
  }
  const envelope = schema.$defs[id];
  assert('properties' in envelope);
  const fields = envelope.properties;
  const tag = fields.type ?? fields.kind ?? fields.operationName;
  assert('const' in tag && tag.const === (delivery === 'graphql' ? id : name));
  assert.match(name, /^v[1-9]\d*:[a-z][a-zA-Z0-9]*\.[a-z][a-zA-Z0-9]*$/);
  assert(name.startsWith('v' + version.split('.')[0] + ':'));
  if (delivery === 'control' || delivery === 'queue')
    assert('const' in fields.version && fields.version.const === version);
  const sample = await readJSON<{ query: string; variables?: Record<string, unknown> }>(
    'contracts/examples/' + id + '.json',
  );
  if (delivery === 'graphql') {
    assert.deepEqual(hops, [['client', 'Notary', 'GraphQL']]);
    const document = parse(sample.query);
    assert.deepEqual(validate(api, document), [], id);
    const [operation] = document.definitions;
    assert(operation.kind === 'OperationDefinition');
    assert.equal(operation.name?.value, id);
    const variables = getVariableValues(api, operation.variableDefinitions ?? [], sample.variables ?? {});
    assert.equal(variables.errors, undefined, id);
    assert.deepEqual(variables.coerced, sample.variables ?? {});
  }
  const { data, content } = await page(kind, id);
  assert.equal(data.id, id);
  assert.equal(data.name, name);
  if (Object.hasOwn(schema.definitions, id)) {
    const packet = content.match(/## WebSocket example\s+```json\n([\s\S]+?)\n```/);
    assert(packet, id + ' is missing a Socket example');
    const wire = JSON.parse(packet[1]);
    const validatePacket = ajv.compile({ $ref: schema.$id + '#/definitions/' + id });
    assert(validatePacket(wire), id + ' ' + ajv.errorsText(validatePacket.errors));
    assert(Array.isArray(wire));
    assert(!validatePacket([name, []]));
    assert(!validatePacket([id, wire[1]]));
  }
  assert.equal(data.version, version);
  assert.equal(data.schemaPath, 'schema.json');
  for (const source of [
    { $ref: schema.$id + '#/$defs/' + id },
    await readJSON<object>(kind + '/' + id + '/' + data.schemaPath),
  ]) {
    const validate = ajv.compile(source);
    assert(validate(sample), id + ' ' + ajv.errorsText(validate.errors));
  }
}

assert.deepEqual(
  new Set(messages.flatMap((m) => m.hops.map((hop) => hop[2]))),
  channels,
  'Channel without a route',
);
const domain = await page('domains', 'MME');
assert.deepEqual(ids(domain.data.services), new Set(services));
assert.deepEqual(ids(domain.data.flows), ids(flows));
const uncovered = new Set(messages.flatMap((m) => m.hops.map(([a, b]) => [a, b, m.id].join('/'))));
for (const { id, steps } of flows) {
  const { content, data } = await page('flows', id);
  assert(content.includes('sequenceDiagram'));
  assert.equal(data.steps.length, steps.length);
  const pending: { from: string; to: string; type: string }[] = [];
  for (const [i, [from, to, type, note]] of steps.entries()) {
    const step = data.steps[i];
    assert.equal(step.next_step?.id, data.steps[i + 1]?.id);
    for (const actor of [from, to].map(component))
      assert(participants.has(actor) || stores.has(actor), actor);
    if (!type) {
      assert(note);
      if (stores.has(to)) {
        const store = storage.find((s) => s.id === to);
        assert(store);
        assert.equal(step.container.id, to);
        assert(
          [...store.readers, ...store.writers].includes(component(from)),
          id + ' illegal access to ' + to + ' by ' + from,
        );
      }
      const query = pending.at(-1);
      if (query?.from === to && query.to === from) pending.pop();
      continue;
    }
    assert.equal(step.message.id, type);
    uncovered.delete([component(from), component(to), type].join('/'));
    const message = messages.find((m) => m.id === type);
    if (message?.kind === 'queries') pending.push({ from, to, type });
    assert(
      message?.hops.some(([a, b]) => a === component(from) && b === component(to)),
      id + ' has invalid route for ' + type,
    );
  }
  assert.deepEqual(pending, [], id + ' has HTTP requests without a return step');
}
assert.deepEqual([...uncovered], [], 'Message routes missing from sequence diagrams');
for (const id of services) {
  const { data } = await page('services', id);
  assert.equal(data.id, id);
  for (const [field, side, via] of [
    ['sends', 0, 'to'],
    ['receives', 1, 'from'],
  ] as const) {
    const expected = messages.filter((m) => m.hops.some((h) => h[side] === id));
    assert.deepEqual(ids(data[field]), ids(expected), id + ' ' + field);
    for (const link of data[field]) {
      const m = expected.find((m) => m.id === link.id);
      assert(m);
      assert.equal(link.version, m.version);
      assert.deepEqual(ids(link[via]), new Set(m.hops.filter((h) => h[side] === id).map((h) => h[2])));
    }
  }
  for (const [field, role] of [
    ['readsFrom', 'readers'],
    ['writesTo', 'writers'],
  ] as const) {
    assert.deepEqual(ids(data[field]), ids(storage.filter((s) => s[role].includes(id))), id + ' ' + field);
  }
}

const inventory = new Set(await readJSON<string[]>('generated/files.json'));
for (const base of [
  'commands',
  'events',
  'queries',
  'services',
  'channels',
  'domains',
  'flows',
  'entities',
  'containers',
  'teams',
  'contracts/examples',
]) {
  for (const path of await readdir(join(root, base), { recursive: true, withFileTypes: true })) {
    if (!path.isFile()) continue;
    const relative = join(path.parentPath, path.name).slice(root.length);
    assert(inventory.has(relative), 'Stale generated resource ' + relative);
  }
}
console.log(
  `Validated ${names.size} messages, ${services.length} services, ${channels.size} channels, ${stores.size} stores and ${flows.length} flows`,
);

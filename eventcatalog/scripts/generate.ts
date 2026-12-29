import config from '../eventcatalog.config.ts';
import { projections } from '../contracts/core.ts';
import type { Store } from '../contracts/types.ts';
import { routes } from '../generators/bindings.ts';
import { mkdir, readFile, writeFile, unlink, rmdir } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';
import {
  root,
  schema,
  messages,
  services,
  summaries,
  entities,
  flows,
  component,
  producers,
  consumers,
  pointer,
  json,
  standalone,
  example,
  readJSON,
} from './model.ts';
const outputs = new Map<string, string>();
const add = (path: string, value: string) => {
  if (outputs.has(path)) throw new Error('Duplicate output ' + path);
  outputs.set(path, value);
};
const mdx = (metadata: object, body: string) =>
  `---\n${JSON.stringify({ ...metadata, version: '1.0.0', owners: ['platform'] }, null, 2)}\n---\n\n${body.trim()}\n`;
const source = (name: string) => readFile(join(root, 'content', name + '.md'), 'utf8');
const channels =
  await readJSON<{ id: string; protocols: string[]; description: string }[]>('contracts/channels.json');
const stores = await readJSON<Store[]>('contracts/stores.json');
const link = (group: string, id: string, label = id) =>
  '[' + label + '](/docs/' + group + '/' + id + '/1.0.0)';
const storeLink = (store: Store) => link('containers', store.id, store.name);
const serviceLinks = (names: string[]) => names.map((id) => link('services', id)).join(', ') || 'None';
const access = (store: Store) => [
  store.owner ?? 'Shared',
  serviceLinks(store.readers),
  serviceLinks(store.writers),
];
const storeTable = (rows: Store[]) =>
  [
    '| Store | Owner | Read | Write |',
    '| --- | --- | --- | --- |',
    ...rows.map((store) => '| ' + [storeLink(store), ...access(store)].join(' | ') + ' |'),
  ].join('\n');
const usesStore = (store: Store, id: string) => store.readers.includes(id) || store.writers.includes(id);
for (const { description, ...metadata } of channels) {
  const transport =
    metadata.protocols.includes('stream') &&
    'Delivery uses ' + storeLink(stores.find((s) => s.id === 'ServiceStreams')!) + '.';
  add(
    'channels/' + metadata.id + '/index.mdx',
    mdx(metadata, [description, transport, '<NodeGraph />'].filter(Boolean).join('\n\n')),
  );
}
for (const store of stores) {
  const {
    id,
    name,
    container_type,
    description,
    technology,
    replication,
    records,
    rules,
    entities = [],
  } = store;
  const [owner, readers, writers] = access(store);
  const table = [
    '| Entity | Key | Fields and lookups | Lifetime and updates |',
    '| --- | --- | --- | --- |',
    ...records.map(
      ([entity, key, fields, ttl]) => '| ' + [entity, '`' + key + '`', fields, ttl].join(' | ') + ' |',
    ),
  ];
  const body = [
    description,
    '## Access',
    '| Owner | Read | Write |\n| --- | --- | --- |\n| ' + [owner, readers, writers].join(' | ') + ' |',
    '## Database options',
    technology,
    ...Object.entries(store.repositories ?? {}).map(([service, ports]) =>
      service + ' accesses this store through ' + Object.values(ports).map(port => '`' + port + '`').join(' and ') + '.'),
    '## Replication and failover',
    replication,
    '## Entities and keys',
    table.join('\n'),
    '## Consistency and retention',
    rules,
    entities.length && '## Related entities',
    entities.map((e) => link('entities', e)).join(', '),
    '<NodeGraph />',
  ];
  add(
    'containers/' + id + '/index.mdx',
    mdx({ id, name, container_type, summary: description }, body.filter(Boolean).join('\n\n')),
  );
}
// EventCatalog v5 loads its project config from a JavaScript entry point.
add(
  'eventcatalog.config.js',
  '// Generated from eventcatalog.config.ts. Do not edit.\nexport default ' + json(config).trimEnd() + ';\n',
);
add('contracts/schema.json', json(schema));
add('contracts/messages.json', json(messages));
const flowLinks = (selected: typeof flows) => {
  const sections = Object.groupBy(selected, (flow) => flow.section);
  return [
    '## Sequence diagrams',
    ...Object.entries(sections).map(
      ([section, items]) =>
        '### ' +
        section +
        '\n\n' +
        items!.map((f) => '- [' + f.name + '](/docs/flows/' + f.id + '/1.0.0) — ' + f.summary).join('\n'),
    ),
  ].join('\n\n');
};
const graphqlSchema = await readFile(join(root, 'contracts/notary.graphql'), 'utf8');
const policies = {
  graphql:
    'Send the named operation to Notary over HTTPS at `POST /graphql`. This mutation takes no arguments. Never log tokens.',
  control:
    'Reject unknown fields or versions before dispatch. Correlate replies with the request message ID. Never derive authority from client payloads.',
  queue:
    'Delivery can repeat or arrive out of order. Check expiry, the authoritative record and any applicable fence before acting. Reuse the message ID for retries.',
  frame:
    'Match the attachment generation and lane before applying the frame. The example uses JSON simulation encoding. Binary sessions use the negotiated layout.',
};
for (const message of messages) {
  const { id, kind, version, summary, delivery, semantics, result, hops } = message;
  const sample = example(schema.$defs[id]);
  const socket = Object.hasOwn(schema.definitions, id);
  if (id === 'ReportPresence') Object.assign((sample as {data: object}).data, {playerId: 'player-example', expiresAt: '2026-09-15T12:00:00.000Z'});
  const {data, kind: _kind, ...frame} = sample as Record<string, any>;
  const socketFields = { ...(delivery==='frame' ? frame : {}), ...data };
  if (socket && ['Session','Simulation'].includes(hops[0][2])) socketFields.stream = id.startsWith('Media') || id==='StopMedia' ? 2 : 1;
  if (socket && (message.response || result)) socketFields.messageId = 'request-example';
  const rows = hops.map(([from, to, channel]) => '| ' + [from, to, channel].join(' | ') + ' |').join('\n');
  const body = [
    summary,
    'Wire name `' + message.name + '`',
    '## Route',
    '| Sender | Receiver | Channel |\n| --- | --- | --- |\n' + rows,
    message.response && '## Query result',
    message.response &&
      message.response +
        '. ' +
        (delivery === 'graphql'
          ? 'Return GraphQL data or errors in the same HTTPS response.'
          : 'Return a result or error in the same exchange. Echo the message ID as requestId and preserve correlationId.'),
    '## Handling',
    semantics,
    policies[delivery],
    projections.some(projection => projection === id) &&
      'Inspector wraps this control message in **DeliverProjection** on the Socket topic. Socket forwards the inner message only.',
    result && 'Reply message **' + result + '**.',
    delivery === 'graphql' && '```graphql\n' + (sample as { query: string }).query + '\n```',
    socket && '## WebSocket example\n\n```json\n' + json([message.name, socketFields]) + '```',
    socket ? '## Service envelope' : '## Example',
    '```json\n' + json(sample) + '```',
    '<SchemaViewer />',
    '<NodeGraph />',
  ].filter(Boolean);
  const dataSchema = schema.$defs[id + 'Data'];
  const variants = dataSchema && 'oneOf' in dataSchema && dataSchema.oneOf;
  if (variants) {
    const rows = variants.map((v) => {
      const action = v.properties.action;
      if (!('type' in action) || action.type !== 'string') throw Error('Missing action in ' + id);
      const fields = Object.keys(v.properties)
        .filter((k) => k !== 'action')
        .map((k) => k + (v.required.includes(k) ? '' : ' (optional)'));
      return '| ' + (action.enum ?? [action.const]).join(', ') + ' | ' + fields.join(', ') + ' |';
    });
    body.splice(
      body.findIndex(section => typeof section === 'string' && section.startsWith('## WebSocket example') || section === '## Example'),
      0,
      '## Actions',
      '| action | Other data fields |\n| --- | --- |\n' + rows.join('\n'),
    );
  }
  const related = flows.filter((f) => f.steps.some(([, , type]) => type === id));
  if (related.length) body.push(flowLinks(related));
  add(
    kind + '/' + id + '/index.mdx',
    mdx({ id, name: message.name, version, summary, schemaPath: 'schema.json' }, body.join('\n\n')),
  );
  add(kind + '/' + id + '/schema.json', json(standalone(id)));
  add('contracts/examples/' + id + '.json', json(sample));
}
for (const id of services) {
  function links(side: 0 | 1, direction: 'to' | 'from') {
    return messages.flatMap((m) => {
      const via = new Set(m.hops.filter((h) => h[side] === id).map((h) => h[2]));
      return via.size ? [{ ...pointer(m.id), [direction]: [...via].map(pointer) }] : [];
    });
  }
  const storage = stores.filter((store) => usesStore(store, id));
  const pointers = (role: 'readers' | 'writers') =>
    storage.filter((store) => store[role].includes(id)).map((store) => pointer(store.id));
  const metadata = {
    id,
    name: id,
    summary: summaries[id],
    sends: links(0, 'to'),
    receives: links(1, 'from'),
    readsFrom: pointers('readers'),
    writesTo: pointers('writers'),
  };
  const related = flows.filter((f) => f.steps.some(([a, b]) => [component(a), component(b)].includes(id)));
  const body = [await source(id), '## Data stores', storeTable(storage)];
  if (id === 'Notary')
    body.push('## Notary GraphQL schema\n\n```graphql\n' + graphqlSchema.trim() + '\n```');
  body.push(flowLinks(related), '<NodeGraph />');
  add('services/' + id + '/index.mdx', mdx(metadata, body.join('\n\n')));
}
add(
  'domains/MME/index.mdx',
  mdx(
    {
      id: 'MME',
      name: 'Mills Mess Engine',
      summary:
        'Temporary guest access, token verification, room coordination and authoritative sessions across Notary, Socket, Inspector and Engine.',
      services: services.map(pointer),
      entities: Object.keys(entities).map(pointer),
      flows: flows.map((f) => pointer(f.id)),
    },
    [
      await source('Architecture'),
      '## Data stores',
      storeTable(stores),
      flowLinks(flows),
      '<NodeGraph />',
    ].join('\n\n'),
  ),
);
add(
  'teams/platform.mdx',
  '---\nid: platform\nname: Platform maintainers\n---\n\nMaintainers review changes to core messages, admission and session recovery.\n',
);
for (const [id, summary] of Object.entries(entities)) {
  const storage = stores.filter((store) => store.entities?.includes(id));
  const location =
    id === 'GameProfile'
      ? 'The game module declares the profile for each `gameId` and `gameBuild` through `Describe`. No database row is required.'
      : storeTable(storage);
  add(
    'entities/' + id + '/index.mdx',
    mdx(
      { id, name: id, summary, schemaPath: 'schema.json' },
      [summary, '## Storage', location, '<SchemaViewer />'].join('\n\n'),
    ),
  );
  add('entities/' + id + '/schema.json', json(standalone(id)));
}
for (const { id, name, summary, description, steps } of flows) {
  const labels: Record<string, string> = {
    client: 'Client',
    operator: 'Operator',
    api: 'External API topic',
    Source: 'Source Engine',
    Target: 'Target Engine',
    ...Object.fromEntries(stores.map((s) => [s.id, s.name])),
  };
  const participants = [...new Set(steps.flatMap(([a, b]) => [a, b]))];
  const lines = [
    'sequenceDiagram',
    '    autonumber',
    ...participants.map((p) => '    participant ' + p + ' as ' + (labels[p] ?? p)),
  ];
  const nodes = steps.map(([from, to, type, note], i) => {
    const contract = messages.find((m) => m.id === type);
    const arrow = contract?.delivery === 'queue' ? '-)' : type ? '->>' : '-->>';
    const title = type ? contract!.name + (note ? ' — ' + note : '') : note;
    lines.push('    ' + from + arrow + to + ': ' + title);
    const target = component(to);
    const step = type
      ? { message: pointer(type) }
      : services.includes(target)
        ? { service: pointer(target) }
        : stores.some((store) => store.id === to)
          ? { container: pointer(to) }
          : { actor: { name: labels[to] ?? to } };
    return {
      id: String(i + 1),
      title,
      ...step,
      ...(i + 1 < steps.length && { next_step: { id: String(i + 2) } }),
    };
  });
  const diagram = '```mermaid\n' + lines.join('\n') + '\n```';
  add(
    'flows/' + id + '/index.mdx',
    mdx({ id, name, summary, steps: nodes }, [summary, diagram, description, '<NodeGraph />'].join('\n\n')),
  );
}
add('generated/routes.json', json(routes));
// Check byte-for-byte without touching any generated file. The output inventory also detects stale files.
const manifestPath = 'generated/files.json';
add(manifestPath, json([...outputs.keys(), manifestPath].sort()));
const check = process.argv.includes('--check');
let changed = 0;
let previous: string[] = [];
try {
  previous = JSON.parse(await readFile(join(root, manifestPath), 'utf8'));
} catch (error) {
  if (!(error instanceof Error && 'code' in error && error.code === 'ENOENT')) throw error;
}
for (const path of previous.filter((path) => !outputs.has(path))) {
  if (!resolve(root, path).startsWith(resolve(root) + '/')) throw new Error('Unsafe artifact inventory path');
  if (check) {
    console.error(`Obsolete generated artifact: ${path}`);
    changed++;
  } else {
    try {
      await unlink(join(root, path));
    } catch (error) {
      if (!(error instanceof Error && 'code' in error && error.code === 'ENOENT')) throw error;
    }
    // Old resource directories are safe to remove only when empty.
    if (path.endsWith('/index.mdx') || path.endsWith('/schema.json')) {
      try {
        await rmdir(dirname(join(root, path)));
      } catch (error) {
        if (
          !(error instanceof Error && 'code' in error && ['ENOENT', 'ENOTEMPTY'].includes(String(error.code)))
        )
          throw error;
      }
    }
  }
}
for (const [path, content] of outputs) {
  let old;
  try {
    old = await readFile(join(root, path), 'utf8');
  } catch (error) {
    if (!(error instanceof Error && 'code' in error && error.code === 'ENOENT')) throw error;
  }
  if (old === content) continue;
  if (check) {
    console.error(`Generated artifact differs: ${path}`);
    changed++;
  } else {
    await mkdir(dirname(join(root, path)), { recursive: true });
    await writeFile(join(root, path), content);
  }
}
if (changed) process.exitCode = 1;
else console.log(`${check ? 'Verified' : 'Generated'} ${outputs.size} catalog artifacts`);

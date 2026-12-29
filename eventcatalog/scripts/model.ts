import type { Message, Schema } from '../contracts/types.ts';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
export const root = fileURLToPath(new URL('../', import.meta.url));
export const readJSON = async <T>(path: string): Promise<T> =>
  JSON.parse(await readFile(new URL(path, new URL('../', import.meta.url)), 'utf8'));
import { label, names, schema as serviceSchema, socketTuples, messages, services as summaries, entities } from '../contracts/core.ts';
export const schema = { ...serviceSchema, definitions: socketTuples };
export { messages, summaries, entities };
export { flows } from '../contracts/flows.ts';
export const services = Object.keys(summaries);
export const actors = ['client', 'operator', 'api'];
export const producers = (message: Message) => [...new Set(message.hops.map(([from]) => from))];
export const consumers = (message: Message) => [...new Set(message.hops.map(([, to]) => to).filter(to => to !== 'api'))];
export const component = (id: string) =>
  ['Source', 'Target'].includes(id) ? 'Engine' : ['Owner', 'Player', 'Peer'].includes(id) ? 'client' : id;
export const pointer = (id: string) => ({ id, version: '1.0.0' });
export const json = (value: unknown) => JSON.stringify(value, null, 2) + '\n';
export const goName = (name: string) =>
  name
    .replace(/(^|[-_:.])([a-z])/g, (_, sep, c) => c.toUpperCase())
    .replace(/Id(?=[A-Z]|s?$)/g, 'ID')
    .replace(/Url(?=[A-Z]|$)/g, 'URL');
export function standalone(name: string) {
  const found = new Set<string>();
  function visit(node: unknown) {
    if (!node || typeof node !== 'object') return;
    if ('$ref' in node && typeof node.$ref === 'string') {
      const key = node.$ref.replace('#/$defs/', '');
      if (!schema.$defs[key]) throw new Error(`Missing definition ${key}`);
      if (!found.has(key)) {
        found.add(key);
        visit(schema.$defs[key]);
      }
    }
    for (const value of Object.values(node)) if (typeof value === 'object') visit(value);
  }
  const definition = socketTuples[name]
    ? { oneOf: [schema.$defs[name], socketTuples[name]] }
    : schema.$defs[name];
  visit(definition);
  return {
    $schema: schema.$schema,
    title: name,
    ...definition,
    $defs: Object.fromEntries([...found].sort().map((n) => [n, schema.$defs[n]])),
  };
}
// No example contains a usable credential, ticket or media key.
const defaults: Record<string, number> = {
  tickRate: 60,
  sendRate: 30,
  mtu: 1200,
  inputLead: 0,
  maxPlayers: 16,
};
type Example = string | number | boolean | Example[] | ExampleObject;
interface ExampleObject {
  [key: string]: Example;
}
function object(value: Example): ExampleObject {
  if (typeof value !== 'object' || Array.isArray(value)) throw Error('Expected object example');
  return value;
}
export function example(node: Schema, key = ''): Example {
  if ('oneOf' in node) return example(node.oneOf[0], key);
  if ('$ref' in node) {
    const name = node.$ref.split('/').at(-1)!;
    if (name === 'RoomID') return '00ABCDEFGH';
    if (name === 'RegionID') return 'us';
    if (name === 'Counter') return key === 'tick' ? '42' : '1';
    if (name === 'Digest') return 'a'.repeat(32);
    if (name === 'Timestamp')
      return key === 'occurredAt' ? '2026-09-08T12:00:00.000Z' : '2026-09-08T12:00:10.000Z';
    if (name === 'Bytes') return 'AQID';
    const value = example(schema.$defs[name], key);
    if (name === 'AttachData' || name === 'MediaDescriptionData') object(value).ticket = 'synthetic-ticket';
    if (name === 'SessionPlayer') object(value).seat = 0;
    return value;
  }
  if (key === 'sha256') return 'a'.repeat(64);
  if (key === 'objectKey') return '/00ABCDEFGH/session/player/player-1788868800000000000.ogg';
  if (node === label) return key + '-example';
  if (key === 'token') return 'synthetic-token';
  if ('const' in node && node.const !== undefined) return node.const;
  if ('enum' in node && node.enum) return node.enum[0];
  if (node.type === 'object') {
    const value = Object.fromEntries(node.required.map((k) => [k, example(node.properties[k], k)]));
    if (value.sagaId) value.sagaId = value.messageId;
    if (value.key) {
      const data = object(value.data);
      value.key = data.recordingId ? data.sessionId : data.playerId ?? data.sessionId ?? data.roomId ?? data.engineId;
    }
    if (value.type === names.SessionPressure) value.messageId = object(value.data).offerId;
    if (value.type === names.DeliverProjection) {
      const roomState = example(schema.$defs.RoomState);
      object(value.data).body = Buffer.from(JSON.stringify(roomState)).toString('base64');
    }
    return value;
  }
  if (node.type === 'array') return Array.from({ length: node.minItems }, () => example(node.items, key));
  if (node.type === 'integer') return defaults[key] ?? node.minimum ?? 0;
  if (node.type === 'boolean') return key === 'accepted' || key === 'migratable';
  return 'example';
}

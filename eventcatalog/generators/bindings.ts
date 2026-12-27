import type { Schema } from '../contracts/types.ts';
import { schema, messages, producers, consumers } from '../scripts/model.ts';

// Type generation intentionally supports a bounded schema vocabulary and fails closed.
const allowed = new Set([
  '$ref',
  'type',
  'properties',
  'required',
  'additionalProperties',
  'items',
  'enum',
  'const',
  'description',
  'format',
  'pattern',
  'minLength',
  'maxLength',
  'minimum',
  'maximum',
  'minItems',
  'maxItems',
  'uniqueItems',
  'anyOf',
  'oneOf',
]);
function supported(node: Schema) {
  for (const key of Object.keys(node))
    if (!allowed.has(key)) throw new Error(`Unsupported generator keyword: ${key}`);
  if ('$ref' in node && !/^#\/\$defs\/[A-Za-z][A-Za-z0-9]*$/.test(node.$ref))
    throw new Error('Only local named references are supported');
  if ('oneOf' in node) {
    if (Object.keys(node).length !== 1 || node.oneOf.length < 2)
      throw new Error('Expected closed action variants');
    const actions = new Set();
    for (const option of node.oneOf) {
      supported(option);
      const action = option.properties?.action;
      if (!option.required?.includes('action') || !action || !('type' in action) || action.type !== 'string')
        throw new Error('Missing action discriminator');
      for (const value of action.enum ?? [action.const]) {
        if (typeof value !== 'string' || actions.has(value)) throw new Error('Invalid or overlapping action');
        actions.add(value);
      }
    }
  }
  if (!('type' in node)) return;
  if (node.type === 'object') {
    if (node.additionalProperties !== false)
      throw new Error('Open objects require an explicit generator design');
    Object.values(node.properties ?? {}).forEach(supported);
  }
  if (node.type === 'object' && node.anyOf)
    for (const option of node.anyOf) {
      if (
        Object.keys(option).join() !== 'properties,required' ||
        !option.required.every((k) => k in node.properties && JSON.stringify(option.properties[k]) === '{}')
      )
        throw new Error('Only required-field alternatives supported');
    }
  if (node.type === 'array') supported(node.items);
  if (node.type && !['object', 'array', 'string', 'integer', 'boolean'].includes(node.type))
    throw new Error(`Unsupported type ${node.type}`);
}
Object.values(schema.$defs).forEach(supported);
export const routes = messages.map((m) => ({
  id: m.id,
  name: m.name,
  version: m.version,
  kind: m.kind,
  producers: producers(m),
  consumers: consumers(m),
  channel: m.hops[0][2],
  delivery: m.delivery,
  hops: m.hops,
  ...(m.response && { response: m.response }),
}));

export const definitions = Object.entries(schema.$defs).sort(([a], [b]) => a.localeCompare(b));

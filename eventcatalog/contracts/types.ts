export type Hop = [from: string, to: string, channel: string];
export interface Message {
  id: string;
  name: string;
  kind: 'commands' | 'queries' | 'events';
  version: '1.0.0';
  hops: Hop[];
  delivery: 'queue' | 'frame' | 'control' | 'graphql';
  summary: string;
  semantics: string;
  response?: string;
  result?: string;
}
export type Fields = Record<string, Schema>;
export interface ObjectSchema {
  type: 'object';
  properties: Fields;
  required: string[];
  additionalProperties: false;
  anyOf?: { properties: Record<string, object>; required: string[] }[];
}
export type Schema =
  | { $ref: string }
  | { oneOf: ObjectSchema[] }
  | ObjectSchema
  | { type: 'array'; items: Schema; minItems: number; maxItems: number; uniqueItems?: boolean }
  | { type: 'string'; minLength?: number; maxLength?: number; pattern?: string; format?: string; const?: string; enum?: string[] }
  | { type: 'integer'; minimum?: number; maximum?: number; const?: number }
  | { type: 'boolean' };

export type Step = [from: string, to: string, message: string | null, note?: string];
export interface Flow {
  id: string;
  name: string;
  summary: string;
  description: string;
  steps: Step[];
}
export interface Store {
  repositories?: Record<string, Record<string, string>>;
  id: string;
  name: string;
  container_type: string;
  owner?: string;
  readers: string[];
  writers: string[];
  description: string;
  technology: string;
  replication: string;
  rules: string;
  records: [string, string, string, string][];
  entities?: string[];
}

import test from 'node:test';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { generateServices } from '../generators/services/index.ts';
import { messages, services } from '../scripts/model.ts';

test('Kit subscribers follow inbound routes and preserve handwritten handlers', async t => {
  const dir = await mkdtemp(join(tmpdir(), 'mme-services-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  await generateServices(dir);
  const bus = join(dir, 'pkg', 'bus', 'bus_gen.go');
  const runtime = await readFile(bus, 'utf8');
  assert.match(runtime, /pubsub.NewStaticPool/);
  assert.doesNotMatch(runtime, /DynamicPool/);
  for (const hook of ['OnStart', 'BeforeStart', 'AfterStart', 'BeforeSoftStop', 'AfterSoftStop', 'BeforeHardStop', 'AfterHardStop', 'OnClient'])
    assert.ok(runtime.includes(') ' + hook + '('));
  await writeFile(bus, 'stale');
  await assert.rejects(generateServices(dir, true), /bus_gen.go/);
  await generateServices(dir);
  for (const service of services) {
    const code = await readFile(join(dir, 'services', service.toLowerCase(), 'service_gen.go'), 'utf8');
    assert.doesNotMatch(code, /\bany\b|\bTopic\[/);
    assert.match(code, /func New\(ctx context.Context\)/);
    assert.match(code, /func NewDefault\(/);
    assert.match(code, /s\.HTTP\.Freeze\(\)/);
    if (service === 'Notary') assert.match(code, /s\.GraphQL\.Freeze\(\)/);
    assert.match(code, /type repositories struct/);
    assert.doesNotMatch(code, /go-redis|pgx|mongo-driver|clickhouse-go/);
    const inbound = messages.filter(m => m.hops.some(([, to]) => to === service)).map(m => m.id);
    const client = await readFile(join(dir, 'services', service.toLowerCase(), 'messages_gen.go'), 'utf8');
    const outbound = messages.filter(m => (m.kind === 'events' || m.delivery === 'queue') && m.hops.some(([from]) => from === service)).map(m => m.id);
    const queues = (side: 0 | 1) => [...new Set(messages.filter(m => m.delivery === 'queue')
      .flatMap(m => m.hops.filter(hop => hop[side] === service).map(hop => hop[2])))];
    const sent = queues(0);
    for (const queue of sent) {
      assert.ok(client.includes(`Publish${queue}(message contracts.${queue}Message, ctx context.Context)`));
      assert.ok(client.includes(`func (m Outbound) Subscribe${queue}(`));
    }
    assert.match(client, /BindChannel\(/);
    assert.doesNotMatch(client, /\bany\b|\bTopic\[/);
    assert.deepEqual([...client.matchAll(/func \(m \*Messages\) Subscribe(\w+)\(/g)].map(m => m[1]), [...inbound, ...queues(1)]);
    assert.deepEqual([...client.matchAll(/func \(m \*Messages\) Publish(\w+)\(/g)].map(m => m[1]), [...sent, ...outbound]);
    assert.deepEqual([...client.matchAll(/func \(out Outbound\) Subscribe(\w+)\(/g)].map(m => m[1]), outbound);
    assert.deepEqual([...code.matchAll(/type (\w+)Topic struct/g)].map(m => m[1]), inbound);
    assert.deepEqual([...code.matchAll(/func \(t (\w+)Topic\) Use\(/g)].map(m => m[1]), inbound);
    assert.deepEqual([...code.matchAll(/func \(EmptyHandlers\) (\w+)\(/g)].map(m => m[1]), inbound);
    const notices = messages.filter(m => m.hops.some(([from, to, channel]) =>
      service === 'Socket' && from === service && to === 'client' && channel === 'Control'));
    assert.deepEqual([...code.matchAll(/func (\w+)\(data contracts\.\w+Data\) Event/g)].map(m => m[1]), notices.map(m => m.id));
    for (const prefix of ['On', 'Trigger']) {
      const methods = [...code.matchAll(/func \(t \*triggers\) (On|Trigger)(\w+)\(/g)];
      assert.deepEqual(methods.filter(m => m[1] === prefix).map(m => m[2]), notices.map(m => m.id));
    }
  }
  const custom = join(dir, 'services', 'socket', 'custom.go');
  const binding = join(dir, 'services', 'socket', 'service_gen.go');
  await writeFile(custom, 'package socket\n');
  await writeFile(binding, 'changed');
  await assert.rejects(generateServices(dir, true), /Generated artifact/);
  assert.equal(await readFile(binding, 'utf8'), 'changed');
  await generateServices(dir);
  await generateServices(dir, true);
  assert.equal(await readFile(custom, 'utf8'), 'package socket\n');
});

test('the checked-in service bindings match the catalog', () => {
  const script = fileURLToPath(new URL('../generators/services/index.ts', import.meta.url));
  const result = execFileSync(process.execPath, [script, '--check'], { encoding: 'utf8' });
  for (const service of services) assert.ok(result.includes(service + ': '));
});

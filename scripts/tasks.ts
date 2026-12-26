// Multi-step pnpm entry points run in order, without shell command strings.
import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
function run(bin: string, ...args: string[]) {
  execFileSync(bin, args, { cwd: root, stdio: 'inherit' });
}
const node = (...args: string[]) => run(process.execPath, ...args);
const pnpm = (...args: string[]) => run('pnpm', ...args);
const catalog = (task: string) => pnpm('--dir', 'eventcatalog', task);
const wasm = (task: string) => pnpm('--dir', 'engine/wasm', task);
const client = (task: string) => pnpm('--dir', 'clients/typescript', task);

function generateCatalog(check = false) {
  const args = check ? ['--check'] : [];
  node('eventcatalog/scripts/generate.ts', ...args);
  node('eventcatalog/generators/go/index.ts', ...args);
  node('eventcatalog/generators/javascript/index.ts', ...args);
}

function checkCatalog() {
  node('eventcatalog/scripts/validate.ts');
  generateCatalog(true);
}

function buildClient() {
  wasm('build');
  client('build');
}

function testClient() {
  wasm('check');
  wasm('test');
  client('check');
  client('test');
}

const tasks = {
  'catalog:generate': generateCatalog,
  'catalog:check': checkCatalog,
  'catalog:build'() {
    checkCatalog();
    pnpm('--dir', 'eventcatalog', 'exec', 'eventcatalog', 'build');
  },
  generate() {
    generateCatalog();
    node('eventcatalog/generators/services/index.ts');
    buildClient();
    pnpm('build:web');
  },
  check() {
    pnpm('typecheck');
    checkCatalog();
    node('eventcatalog/generators/services/index.ts', '--check');
    wasm('check');
    client('check');
    pnpm('check:web');
  },
  test() {
    node('--test', 'specs/mme/test.ts');
    catalog('test');
    testClient();
  },
  'test:services'() {
    catalog('test:generator');
    node('scripts/test-services.ts');
  },
  'test:client': testClient,
  'build:client': buildClient,
  'build:wasm'() {
    wasm('build');
    wasm('build:game');
  },
};

const name = process.argv[2];
if (!Object.hasOwn(tasks, name)) throw Error('Unknown workspace task ' + name);
tasks[name as keyof typeof tasks]();

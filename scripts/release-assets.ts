import { appendFileSync, readFileSync, writeFileSync, statSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { resolve, join } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const version = process.env.DISPAT_NEW_VERSION;
const output = process.env.DISPAT_OUTPUT;
if (!version || !output || !/^\d+\.\d+\.\d+(-[a-z]+\.\d+)?$/.test(version))
  throw Error('Expected the Dispat release environment');

const assets = ['contracts','client','wasm-engine'].map(name =>
  join(root,'.dispat/assets', 'millsmess-' + name + '-' + version + '.tgz'));
for (const asset of assets) {
  const pkg = JSON.parse(execFileSync('tar', ['-xOzf', asset, 'package/package.json'], { encoding: 'utf8' }));
  if (pkg.version !== version) throw Error('Version mismatch in ' + asset);
  for (const [name, pin] of Object.entries(pkg.dependencies || {})) {
    if (name.startsWith('@millsmess/') && pin !== version) throw Error('Unpinned ' + name);
  }
}
const docs = join(root,'.dispat/assets/eventcatalog-' + version + '.tgz');
execFileSync('tar',['-czf',docs,'-C',join(root,'eventcatalog/dist'),'.']);
assets.push(docs, join(root,'examples/staring-contest/public/blink.wasm'),join(root,'examples/arena/public/skiff.wasm'));
for(const path of assets) if(!statSync(path).size) throw Error('Empty asset ' + path);
appendFileSync(output,'DISPAT_EXPORT_GITHUB=' + assets.join(' ') + '\n');

// The repository root has no additional Dispat package. Keep its two
// manifests on the same train as the Go modules and the browser SDK.
const mod = join(root,'go.mod');
const manifest = join(root,'package.json');
writeFileSync(mod,readFileSync(mod,'utf8').replace(/^(\s*github\.com\/yohimik\/millsmess\/pkg\/\S+ )v\S+/gm, '$1v'+version));
const pkg = JSON.parse(readFileSync(manifest,'utf8'));
writeFileSync(manifest,JSON.stringify({...pkg,version},null,2)+'\n');

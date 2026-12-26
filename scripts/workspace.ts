// The first candidate has no remote Go tags yet. Let go.work supply the
// local modules without looking up their unpublished requirements. Keep
// release manifests and every third-party version unchanged.
import { globSync, mkdirSync, readFileSync, writeFileSync, appendFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const dir = join(root, '.dispat/workspace');
mkdirSync(dir, {recursive:true});
const files = ['go.mod', ...globSync('pkg/**/go.mod', {cwd:root})];
const manifests = files.map(file => readFileSync(join(root,file),'utf8'));
const names = new Set(manifests.map(text => text.match(/^module (\S+)$/m)![1]));
const overlay: Record<string,string> = {};
for(const [i, file] of files.entries()){
  const source = manifests[i];
  const local = source.split('\n').filter(line => {
    const dependency = line.match(/^\s*(?:require )?(\S+) v\d/);
    return !dependency || !names.has(dependency[1]);
  }).join('\n');
  if (local === source) continue;
  const target = join(dir,file.replaceAll('/','_'));
  overlay[join(root,file)] = target;
  writeFileSync(target,local);
}
const output=join(dir,'overlay.json');
writeFileSync(output,JSON.stringify({Replace:overlay}));
if(process.env.GITHUB_ENV) appendFileSync(process.env.GITHUB_ENV,'GOFLAGS=-overlay='+output+'\n');

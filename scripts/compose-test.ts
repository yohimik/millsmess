import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';

const game = process.argv[2];
if (!['star-skiff','staring-contest'].includes(game)) throw Error('Unknown game');
const root = resolve(import.meta.dirname,'..');
function run(script: string, packages = game) {
  // The outer Dispat selection decides whether the game changed. An isolated
  // runner always needs a complete set of matching images for that game.
  execFileSync('dispat', ['run',script,'--package',packages,'--since','all',
    ...(process.env.CI ? ['--log-format','json'] : [])], {cwd:root,stdio:'inherit'});
}

const stare = game === 'staring-contest';
run('config');
run('build','inspector,socket,' + game);
try {
  run(stare ? 'stare-up' : 'start');
  run(stare ? 'stare-smoke' : 'smoke');
} finally {
  run(stare ? 'stare-down' : 'stop');
}

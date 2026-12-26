import {execFileSync} from 'node:child_process';

if (process.env.MILLSMESS_DEPLOY !== 'millsmess' || process.env.DISPAT_STAGE !== 'publish')
  throw Error('Deployment requires the approved game publish stage');

for (const args of [['images.ts'], ['release.ts','apply'], ['site.ts']])
  execFileSync(process.execPath, args, {cwd:import.meta.dirname, stdio:'inherit'});

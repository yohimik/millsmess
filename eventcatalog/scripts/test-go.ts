import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
import { root } from './model.ts';
try { execFileSync(process.env.GO || 'go', ['test', './...'], { cwd:join(root,'../pkg/contracts'),stdio:'inherit' }); }
catch(error) {
  if(error instanceof Error && 'code' in error && error.code === 'ENOENT') console.error('Go is required for binding verification. Install Go >=1.26 and put go on PATH, or set GO to its executable.');
  process.exitCode=1;
}

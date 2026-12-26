import { imageVersion } from './version.ts';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const stage = process.argv[2];
const project = process.env.TF_VAR_project_id || 'millsmess';
const run = (bin: string, ...args: string[]) => execFileSync(bin, args, { stdio: 'inherit' });
const tf = (...args: string[]) => run('terraform', ...args);
if (stage === 'check') {
  tf('fmt', '-check');
  // A prior live plan can leave a backend configured in the default data directory.
  const dir = mkdtempSync(join(tmpdir(), 'stare-validate-'));
  try {
    process.env.TF_DATA_DIR = dir;
    tf('init', '-backend=false', '-input=false');
    tf('validate');
  } finally {
    rmSync(dir, {recursive:true,force:true});
  }
} else {
  if (project !== 'millsmess') throw Error('Expected the millsmess project');
  process.env.TF_VAR_project_id = project;
  process.env.TF_VAR_image_version = imageVersion();
  process.env.GOOGLE_OAUTH_ACCESS_TOKEN = execFileSync(
    'gcloud',
    ['auth', 'print-access-token', '--project', project],
    { encoding: 'utf8' },
  ).trim();
  if (stage === 'plan') {
    tf('init', '-reconfigure', '-input=false', '-backend-config=bucket=' + project + '-stare-tfstate');
    tf('plan', '-input=false', '-out=tfplan');
  } else if (stage === 'apply' && process.env.MILLSMESS_DEPLOY === project) {
    tf('apply', '-input=false', 'tfplan');
  } else throw Error('Use tf-plan, then set MILLSMESS_DEPLOY=millsmess for the saved plan');
}

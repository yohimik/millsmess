import { appendFileSync } from 'node:fs';
import { spawnSync } from 'node:child_process';

function dispat(...args: string[]) {
  const result = spawnSync('dispat', [...args, '--log-format', 'json'], { stdio: 'inherit' });
  if (result.error) throw result.error;
  return result.status ?? 1;
}

if (process.argv[2] === 'plan') {
  const status = dispat('status', '--strict', '--require-release');
  if (status !== 0 && status !== 3) process.exit(status);
  appendFileSync(process.env.GITHUB_OUTPUT!, 'releasing=' + (status === 0) + '\n');
} else {
  const { TASK, PACKAGE, SINCE } = process.env;
  if (!TASK || (SINCE !== 'all' && SINCE !== 'HEAD~1')) throw Error('Expected a task and CI range');
  process.exitCode = dispat('run', TASK, '--since', SINCE, '--consumers', ...(PACKAGE ? ['--package', PACKAGE] : []));
}

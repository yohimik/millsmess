import { imageVersion } from './version.ts';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir, homedir } from 'node:os';
import { join } from 'node:path';

if (process.env.MILLSMESS_DEPLOY !== 'millsmess')
  throw Error('Set MILLSMESS_DEPLOY=millsmess to publish images');
const registry = 'us-central1-docker.pkg.dev';
const dir = mkdtempSync(join(tmpdir(), 'stare-docker-'));
const host =
  process.env.DOCKER_HOST ||
  execFileSync('docker', ['context', 'inspect', '--format', '{{.Endpoints.docker.Host}}'], {
    encoding: 'utf8',
  }).trim();
if (!['unix:///var/run/docker.sock', 'unix://' + join(homedir(), '.docker/run/docker.sock')].includes(host))
  throw Error('Use local Docker Desktop or the local system Docker socket');
const env = { ...process.env, DOCKER_CONFIG: dir, DOCKER_HOST: host, DOCKER_CONTEXT: '' };
const version = imageVersion();
try {
  const token = execFileSync('gcloud', ['auth', 'print-access-token', '--project=millsmess']);
  execFileSync('docker', ['login', '-u', 'oauth2accesstoken', '--password-stdin', registry], {
    env,
    input: token,
  });
  for (const name of ['socket', 'engine', 'inspector']) {
    const tag = registry + '/millsmess/stare/' + name + ':' + version;
    execFileSync(
      'docker',
      [
        '--host',
        host,
        'build',
        '--platform',
        'linux/amd64',
        '-f',
        '../services/Dockerfile',
        '--target',
        name,
        '--build-arg',
        'GAME_DIR=examples/staring-contest',
        '-t',
        tag,
        '..',
      ],
      { stdio: 'inherit' },
    );
    execFileSync('docker', ['--host', host, 'push', tag], { env, stdio: 'inherit' });
  }
} finally {
  rmSync(dir, { recursive: true, force: true });
}

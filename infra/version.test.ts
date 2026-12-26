import assert from 'node:assert/strict';
import test from 'node:test';
import { imageVersion } from './version.ts';

test('manual infrastructure runs ignore the candidate calculated by Dispat', () => {
  const planned = { DISPAT_NEW_VERSION: '1.0.0-rc.0' };
  const manual = imageVersion({ ...planned, DISPAT_STAGE: 'run:tf-plan' });
  assert.equal(manual, '1.0.0-rc.1');
  assert.equal(imageVersion({ ...planned, DISPAT_STAGE: 'run:images' }), manual);
});

test('release plan and publish use the same version unless explicitly overridden', () => {
  for (const DISPAT_STAGE of ['build', 'publish']) {
    const env = { DISPAT_STAGE, DISPAT_NEW_VERSION: '1.0.0-rc.2' };
    assert.equal(imageVersion(env), 'v' + env.DISPAT_NEW_VERSION);
    assert.equal(imageVersion({ ...env, TF_VAR_image_version: '1.0.0-rc.3' }), '1.0.0-rc.3');
  }
});

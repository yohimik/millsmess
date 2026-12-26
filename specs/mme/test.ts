// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik
import assert from 'node:assert/strict';
import { copyFileSync, mkdtempSync, renameSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test, { type TestContext } from 'node:test';
import { verify } from './verify.ts';

function fixture(t: TestContext, version: string) {
  const dir = mkdtempSync(join(tmpdir(), 'mme-spec-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  for (const name of ['LICENSE', 'README.md', 'profiles.graphql', 'dispat.yaml', 'test.ts', 'verify.ts']) {
    copyFileSync(join(import.meta.dirname, name), join(dir, name));
  }
  writeFileSync(join(dir, 'VERSION'), version + '\n');
  const spec = [
    '# Mills Mess Engine specification',
    '**Version:** ' + version + ' **Status:** Draft for review',
    '**License:** GPL-3.0-or-later. See [LICENSE](./LICENSE).',
    'This document is Mills Mess Engine specification **' + version + '**.',
    '## Table of contents', '- [1. Scope](#1-scope)', '## 1. Scope',
    'Example version 1.0.0 is not a normative declaration.',
  ].join('\n\n');
  writeFileSync(join(dir, 'SPEC.md'), spec);
  return { dir, spec };
}

test('repository specification is consistent', () => { verify(import.meta.dirname); });
for (const version of ['0.0.0', '1.0.0', '1.0.0-rc.1', '1.0.0+build.01']) {
  test('accepts ' + version, t => assert.equal(verify(fixture(t, version).dir, {}), version));
}
test('rejects invalid and stale versions', t => {
  assert.throws(() => verify(fixture(t, '01.2.3').dir), /semantic version/);
  assert.throws(() => verify(fixture(t, '0.0.0').dir, {
    DISPAT_STAGE: 'build', DISPAT_NEW_VERSION: '0.1.0',
  }), /planned release/);
});
test('rejects symlinks', t => {
  const { dir } = fixture(t, '0.0.0');
  renameSync(join(dir, 'VERSION'), join(dir, 'real-version'));
  symlinkSync('real-version', join(dir, 'VERSION'));
  assert.throws(() => verify(dir, {}), /symlinked/);
});
test('rejects stale headers, missing files and missing anchors', t => {
  const { dir, spec } = fixture(t, '0.0.0');
  for (const [body, error] of [
    [spec.replace('0.0.0', '9.9.9'), /exactly one/],
    [spec + '\n[missing](./MISSING.md)', /missing file/],
    [spec.replace('#1-scope', '#2-ghost'), /Missing heading/],
  ] as const) {
    writeFileSync(join(dir, 'SPEC.md'), body);
    assert.throws(() => verify(dir, {}), error);
  }
});

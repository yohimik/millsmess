// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik
import { lstatSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const semver = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$/;

export function verify(dir: string, env: NodeJS.ProcessEnv = process.env) {
  function read(name: string) {
    const file = join(dir, name);
    if (!lstatSync(file, { throwIfNoEntry: false })?.isFile()) {
      throw Error('Refusing to verify symlinked or non-regular ' + name);
    }
    return readFileSync(file, 'utf8');
  }
  const version = read('VERSION').replace(/\r?\n$/, '');
  if (!semver.test(version)) throw Error('Invalid semantic version ' + version);
  if (env.DISPAT_STAGE === 'build' && env.DISPAT_NEW_VERSION && version !== env.DISPAT_NEW_VERSION) {
    throw Error('Specification version ' + version + ' does not match planned release ' + env.DISPAT_NEW_VERSION);
  }

  const spec = read('SPEC.md');
  for (const text of [
    '**Version:** ' + version + ' **Status:**',
    'This document is Mills Mess Engine specification **' + version + '**',
    '**License:** GPL-3.0-or-later. See [LICENSE](./LICENSE).',
  ]) {
    if (spec.split(text).length !== 2) throw Error('SPEC.md must contain exactly one ' + text);
  }
  const license = read('LICENSE');
  for (const text of ['GNU GENERAL PUBLIC LICENSE', 'Version 3, 29 June 2007', 'changing it is not allowed.']) {
    if (!license.includes(text)) throw Error('Missing license text ' + text);
  }
  for (const [doc, body] of [['SPEC.md', spec], ['README.md', read('README.md')]]) {
    for (const [, target] of body.matchAll(/\]\(\.\/([^#)]+)/g)) {
      if (!lstatSync(join(dir, target), { throwIfNoEntry: false })?.isFile()) {
        throw Error(doc + ' links to missing file ' + target);
      }
    }
  }

  const headings = new Set(Array.from(spec.matchAll(/^#{2,3} (.+)$/gm),
    ([, title]) => title.toLowerCase().replace(/[^a-z0-9 _-]/g, '').replaceAll(' ', '-')));
  const toc = spec.split(/^## Table of contents$/m)[1]?.split(/^## /m)[0];
  if (!toc) throw Error('Missing table of contents');
  for (const [, id] of toc.matchAll(/\]\(#([^)]+)\)/g)) {
    if (!headings.has(id)) throw Error('Missing heading ' + id);
  }
  return version;
}

if (import.meta.main) {
  console.log('Mills Mess Engine specification ' + verify(import.meta.dirname) + ' is internally consistent');
}

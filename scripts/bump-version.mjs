#!/usr/bin/env node
// Synchronize CalVer (YY.MMDD.N, e.g. 26.1229.1) across TomoDesk version files.
// Usage: node scripts/bump-version.mjs [explicitVersion]
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const editionPath = path.join(root, 'editions/oss/edition.go');
const pkgPath = path.join(root, 'frontend/package.json');
const lockPath = path.join(root, 'frontend/package-lock.json');

const editionSrc = fs.readFileSync(editionPath, 'utf8');
const curMatch = editionSrc.match(/^var Version = "([^"]+)"/m);
const curVer = curMatch ? curMatch[1] : '';

let nextVer = (process.argv[2] || '').trim().replace(/^v/, '');
if (!nextVer) {
  const now = new Date();
  const yy = String(now.getFullYear() % 100);
  const mmdd = String((now.getMonth() + 1) * 100 + now.getDate());
  const prefix = `${yy}.${mmdd}.`;
  let seq = 1;
  if (curVer.startsWith(prefix)) {
    const prevSeq = Number.parseInt(curVer.slice(prefix.length), 10);
    if (Number.isFinite(prevSeq) && prevSeq >= 1) seq = prevSeq + 1;
  }
  nextVer = `${prefix}${seq}`;
}

if (!/^[1-9]\d*\.[1-9]\d*\.[1-9]\d*$/.test(nextVer)) {
  console.error(`Invalid CalVer/SemVer version "${nextVer}" (expected YY.MMDD.N without leading zeros, e.g. 26.1229.1)`);
  process.exit(1);
}

const nextEdition = editionSrc
  .replace(/editions\/oss\.Version=[^"]+"/g, `editions/oss.Version=${nextVer}"`)
  .replace(/^var Version = "[^"]+"/m, `var Version = "${nextVer}"`);
fs.writeFileSync(editionPath, nextEdition, 'utf8');

const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
pkg.version = nextVer;
fs.writeFileSync(pkgPath, JSON.stringify(pkg, null, 2) + '\n', 'utf8');

const lock = JSON.parse(fs.readFileSync(lockPath, 'utf8'));
lock.version = nextVer;
if (lock.packages && lock.packages['']) {
  lock.packages[''].version = nextVer;
}
fs.writeFileSync(lockPath, JSON.stringify(lock, null, 2) + '\n', 'utf8');

console.log(`Bumped TomoDesk version: ${curVer || '(unknown)'} -> ${nextVer}`);

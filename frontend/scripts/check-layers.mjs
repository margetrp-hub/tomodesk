import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const srcRoot = path.resolve(__dirname, '../src');
const violations = [];

function walk(dir) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, ent.name);
    if (ent.isDirectory()) {
      walk(full);
    } else if (/\.(ts|tsx)$/.test(ent.name)) {
      const rel = path.relative(srcRoot, full).replaceAll('\\', '/');
      const content = fs.readFileSync(full, 'utf8');
      const imports = [...content.matchAll(/from\s+['"]([^'"]+)['"]/g)].map((m) => m[1]);
      for (const imp of imports) {
        if (imp.includes('types/ohlao')) {
          violations.push(`${rel}: forbidden legacy import "${imp}" (use @/shared/types)`);
        }
        if (rel.startsWith('shared/')) {
          if (/^@\/(app|pages|features|components|store)\//.test(imp)) {
            violations.push(`${rel}: shared/ layer must not import upper layer "${imp}"`);
          }
        }
        if (rel.startsWith('lib/')) {
          if (/^@\/(app|pages|features|components|store)\//.test(imp)) {
            violations.push(`${rel}: lib/ layer must not import upper layer "${imp}"`);
          }
        }
      }
    }
  }
}

walk(srcRoot);

if (violations.length > 0) {
  console.error('Frontend layer boundary violations:');
  for (const v of violations) console.error('  -', v);
  process.exit(1);
}
console.log('Frontend layer boundary check PASSED (0 violations).');

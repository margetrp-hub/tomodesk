import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const srcRoot = path.resolve(__dirname, '../src');
const violations = [];

for (const legacyDir of ['pages', 'components']) {
  if (fs.existsSync(path.join(srcRoot, legacyDir))) {
    violations.push(`src/${legacyDir}/: legacy directory must not exist (migrate into src/features/* or src/shared/*)`);
  }
}

function extractSpecifiers(content) {
  const cleaned = content
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^\s*\/\/.*$/gm, '');
  const specs = new Set();

  for (const m of cleaned.matchAll(/(?:^|\n)\s*(?:import|export)\s+(?:type\s+)?(?:[^;'"]+\s+from\s+)['"]([^'"]+)['"]/g)) {
    specs.add(m[1]);
  }
  for (const m of cleaned.matchAll(/^\s*import\s+['"]([^'"]+)['"]/gm)) {
    specs.add(m[1]);
  }
  for (const m of cleaned.matchAll(/\bimport\(\s*['"]([^'"]+)['"]\s*\)/g)) {
    specs.add(m[1]);
  }
  return [...specs];
}

function resolveToSrcRel(fileAbs, imp) {
  if (imp.startsWith('@/')) {
    return imp.slice(2);
  }
  if (imp.startsWith('.')) {
    const resolved = path.resolve(path.dirname(fileAbs), imp);
    const rel = path.relative(srcRoot, resolved).replaceAll('\\', '/');
    if (!rel.startsWith('..')) {
      return rel;
    }
  }
  return null;
}

function walk(dir) {
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, ent.name);
    if (ent.isDirectory()) {
      walk(full);
    } else if (/\.(ts|tsx)$/.test(ent.name)) {
      const rel = path.relative(srcRoot, full).replaceAll('\\', '/');
      const content = fs.readFileSync(full, 'utf8');
      const imports = extractSpecifiers(content);
      const callerFeatureMatch = rel.match(/^features\/([^/]+)\//);
      const callerFeature = callerFeatureMatch ? callerFeatureMatch[1] : null;

      for (const imp of imports) {
        const targetSrcRel = resolveToSrcRel(full, imp);

        if (imp.includes('types/ohlao')) {
          violations.push(`${rel}: forbidden legacy import "${imp}" (use @/shared/types)`);
        }

        if (
          /^@\/(pages|components)(?:\/|$)/.test(imp) ||
          (targetSrcRel && /^(pages|components)(?:\/|$)/.test(targetSrcRel))
        ) {
          violations.push(`${rel}: forbidden legacy import "${imp}" (use @/features/* or @/shared/*)`);
        }

        if (rel.startsWith('shared/') || rel.startsWith('lib/')) {
          const layer = rel.startsWith('shared/') ? 'shared' : 'lib';
          if (
            targetSrcRel &&
            /^(app|store|features|pages|components)(?:\/|$)/.test(targetSrcRel)
          ) {
            violations.push(`${rel}: ${layer}/ layer must not import upper layer "${imp}"`);
          }
          if (targetSrcRel === 'App' || targetSrcRel === 'App.tsx') {
            violations.push(`${rel}: ${layer}/ layer must not import upper layer "${imp}"`);
          }
        }

        if (targetSrcRel && targetSrcRel.startsWith('features/')) {
          const targetMatch = targetSrcRel.match(/^features\/([^/]+)(?:\/(.*))?$/);
          if (targetMatch) {
            const targetFeature = targetMatch[1];
            const subpath = targetMatch[2] || '';
            const isBarrel = subpath === '' || subpath === 'index' || subpath === 'index.ts' || subpath === 'index.tsx';

            if (callerFeature !== targetFeature) {
              if (imp.startsWith('.')) {
                violations.push(
                  `${rel}: cross-feature relative import "${imp}" is forbidden (import via public barrel "@/features/${targetFeature}")`,
                );
              } else if (!isBarrel) {
                violations.push(
                  `${rel}: deep import "${imp}" across feature boundary is forbidden (import via public barrel "@/features/${targetFeature}")`,
                );
              }
            }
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

import * as esbuild from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const isWatch = process.argv.includes('--watch');
const distDir = path.resolve(__dirname, '../web/dist');
const assetsDir = path.join(distDir, 'assets');

function cleanAssetsDir() {
  fs.mkdirSync(distDir, { recursive: true });
  const gitkeep = path.join(distDir, '.gitkeep');
  if (!fs.existsSync(gitkeep)) {
    fs.writeFileSync(gitkeep, '', 'utf8');
  }
  if (fs.existsSync(assetsDir)) {
    fs.rmSync(assetsDir, { recursive: true, force: true });
  }
  fs.mkdirSync(assetsDir, { recursive: true });
}

function writeIndexHtml(metafile) {
  const outputs = metafile?.outputs ?? {};
  let entryJs = '';
  let petJs = '';
  let petCss = '';
  const cssFiles = [];

  for (const [outPath, info] of Object.entries(outputs)) {
    const rel = path.relative(distDir, path.resolve(__dirname, outPath)).replaceAll('\\', '/');
    const ep = (info.entryPoint || '').replaceAll('\\', '/');
    if (ep.endsWith('src/main.tsx') && rel.endsWith('.js')) {
      entryJs = rel;
      if (info.cssBundle) {
        const bundleRel = path.relative(distDir, path.resolve(__dirname, info.cssBundle)).replaceAll('\\', '/');
        if (!cssFiles.includes(bundleRel)) cssFiles.unshift(bundleRel);
      }
    } else if (ep.endsWith('src/pet-entry.tsx') && rel.endsWith('.js')) {
      petJs = rel;
      if (info.cssBundle) {
        petCss = path.relative(distDir, path.resolve(__dirname, info.cssBundle)).replaceAll('\\', '/');
      }
    } else if (rel.endsWith('.css') && !rel.includes('/pet-') && !cssFiles.includes(rel)) {
      cssFiles.push(rel);
    }
  }

  if (!entryJs) {
    throw new Error('esbuild metafile missing entry JS bundle');
  }

  const cssLinks = cssFiles.map((f) => `  <link rel="stylesheet" href="./${f}" />`).join('\n');

  const html = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="ag-token" content="__AG_SESSION_TOKEN__" />
  <title>__AG_APP_TITLE__</title>
  <script>
    if (location.search.indexOf('petOverlay=1') !== -1) {
      document.documentElement.classList.add('ohlao-pet-overlay-html');
    }
  </script>
  <style>
    html.ohlao-pet-overlay-html,
    html.ohlao-pet-overlay-html body,
    html.ohlao-pet-overlay-html #root {
      background: transparent !important;
      overflow: hidden !important;
      margin: 0;
      padding: 0;
    }
  </style>
${cssLinks}
</head>
<body>
  <div id="root"></div>
  <script type="module" src="./${entryJs}"></script>
</body>
</html>
`;

  fs.writeFileSync(path.join(distDir, 'index.html'), html, 'utf8');

  if (petJs) {
    const petHtml = `<!doctype html>
<html lang="zh-CN" class="ohlao-pet-overlay-html">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="ag-token" content="__AG_SESSION_TOKEN__" />
  <title>__AG_APP_TITLE__ · 桌宠</title>
  ${petCss ? `<link rel="stylesheet" href="./${petCss}" />` : ''}
</head>
<body class="ohlao-pet-overlay-body">
  <div id="root"></div>
  <script type="module" src="./${petJs}"></script>
</body>
</html>
`;
    fs.writeFileSync(path.join(distDir, 'pet.html'), petHtml, 'utf8');
  }

  return { entryJs, entryCss: cssFiles.join(', '), petJs, petCss };
}

/** @type {esbuild.Plugin} */
const htmlPlugin = {
  name: 'ohlao-dist-html',
  setup(build) {
    build.onStart(() => {
      cleanAssetsDir();
    });
    build.onEnd((result) => {
      if (result.errors.length > 0) return;
      const { entryJs, entryCss } = writeIndexHtml(result.metafile);
      const stamp = new Date().toLocaleTimeString('zh-CN', { hour12: false });
      console.log(`[${stamp}] built web/dist -> ${entryJs}${entryCss ? `, ${entryCss}` : ''}`);
    });
  },
};

/** @type {esbuild.BuildOptions} */
const buildOptions = {
  absWorkingDir: __dirname,
  entryPoints: { main: 'src/main.tsx', pet: 'src/pet-entry.tsx' },
  bundle: true,
  format: 'esm',
  splitting: true,
  minify: !isWatch,
  sourcemap: isWatch,
  target: ['chrome114', 'edge114'],
  outdir: distDir,
  entryNames: 'assets/[name]-[hash]',
  chunkNames: 'assets/chunk-[hash]',
  assetNames: 'assets/[name]-[hash]',
  loader: {
    '.woff2': 'file',
    '.woff': 'file',
    '.ttf': 'file',
    '.svg': 'dataurl',
    '.png': 'dataurl',
  },
  define: {
    'process.env.NODE_ENV': JSON.stringify(isWatch ? 'development' : 'production'),
  },
  alias: {
    '@': path.resolve(__dirname, 'src'),
  },
  metafile: true,
  plugins: [htmlPlugin],
};

const t0 = performance.now();
if (isWatch) {
  const ctx = await esbuild.context(buildOptions);
  await ctx.watch();
  console.log('esbuild watching frontend/src -> agapp/ui/dist ...');
} else {
  await esbuild.build(buildOptions);
  console.log(`esbuild finished in ${Math.round(performance.now() - t0)}ms`);
}

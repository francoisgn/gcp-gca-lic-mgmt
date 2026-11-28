#!/usr/bin/env node
// Regenerates the repository visuals from the spec files of this directory:
//
//   architecture.spec.cjs    -> docs/architecture.excalidraw, docs/architecture.svg
//   social-preview.spec.cjs  -> docs/social-preview.excalidraw, docs/social-preview.png
//
//   node render.cjs            render, then update the files of docs/ that changed
//   node render.cjs --check    render, compare with docs/, exit 1 on a difference
//   node render.cjs --out DIR  use DIR instead of docs/ (with or without --check)
//
// Excalidraw's own exporter runs in headless Chromium (bundled here with
// esbuild, driven by Playwright). See README.md.
const fs = require('fs');
const http = require('http');
const path = require('path');

const HERE = __dirname;
const BUILD = path.join(HERE, '.build');
const DOCS = path.resolve(HERE, '..', '..', 'docs');
const SCENES = [
  { name: 'architecture', image: 'svg' },
  { name: 'social-preview', image: 'png' },
];

function loadPlaywright() {
  // Local dependency first (npm ci), then a global install found through NODE_PATH.
  try {
    return require('playwright');
  } catch (e) {
    throw new Error(`Playwright not found (${e.code}). Run "npm ci" in ${HERE}, then "npx playwright install chromium".`);
  }
}

async function bundle() {
  const esbuild = require('esbuild');
  const outdir = path.join(BUILD, 'bundle');
  fs.rmSync(outdir, { recursive: true, force: true });
  await esbuild.build({
    entryPoints: [path.join(HERE, 'entry.js')],
    bundle: true, splitting: true, format: 'esm', outdir, logLevel: 'error',
    define: { 'process.env.NODE_ENV': '"production"', 'process.env.IS_PREACT': '"false"' },
    loader: { '.woff2': 'file' },
  });
  return outdir;
}

// Serves the bundle and Excalidraw's font files to the page; nothing leaves the machine.
function serve(bundleDir) {
  const fonts = path.dirname(require.resolve('@excalidraw/excalidraw')); // …/dist/prod, which holds fonts/
  const mime = { '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2' };
  const srv = http.createServer((req, res) => {
    const u = decodeURIComponent(req.url.split('?')[0]);
    if (u === '/') {
      res.setHeader('content-type', 'text/html');
      return res.end('<!doctype html><script>window.EXCALIDRAW_ASSET_PATH="/";</script><script type="module" src="/entry.js"></script>');
    }
    const base = u.startsWith('/fonts/') ? fonts : bundleDir;
    const f = path.join(base, path.normalize(u));
    if (!f.startsWith(base + path.sep)) { res.statusCode = 403; return res.end(); }
    fs.readFile(f, (err, data) => {
      if (err) { res.statusCode = 404; return res.end(); }
      res.setHeader('content-type', mime[path.extname(f)] || 'application/octet-stream');
      res.end(data);
    });
  });
  return new Promise((resolve) => srv.listen(0, '127.0.0.1', () => resolve(srv)));
}

// Runs in the page. Everything Excalidraw draws at random or from the clock is
// fixed here, so that the same spec always gives the same files:
// ids, roughness seeds, version nonces and timestamps.
function exportScene({ name, sk, pinned }) {
  const hash = (s) => { // FNV-1a, then one mulberry32 step
    let h = 2166136261;
    for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
    let t = (h + 0x6d2b79f5) | 0;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) % 2147483647;
  };
  const els = EX.convertToExcalidrawElements(sk.elements, { regenerateIds: false }).map((e) => ({ ...e }));
  const known = new Set(sk.elements.map((e) => e.id));
  const rename = new Map();
  for (const e of els) {
    if (known.has(e.id)) continue;
    if (!e.containerId) throw new Error(`element without a stable id: ${e.type}`);
    rename.set(e.id, `${e.containerId}-label`); // the text Excalidraw creates for a box label
  }
  els.forEach((e, i) => {
    if (rename.has(e.id)) e.id = rename.get(e.id);
    if (e.boundElements) e.boundElements = e.boundElements.map((b) => ({ ...b, id: rename.get(b.id) || b.id }));
    e.seed = pinned[i] ?? hash(`${name}:seed:${e.id}`);
    e.versionNonce = hash(`${name}:nonce:${e.id}`);
    e.updated = 1;
  });
  const appState = { viewBackgroundColor: sk.background, exportBackground: true, exportWithDarkMode: false };
  return EX.exportToSvg({ elements: els, appState, files: {}, exportPadding: sk.padding }).then((svg) => ({
    svg: svg.outerHTML,
    json: EX.serializeAsJSON(els, appState, {}, 'local'),
  }));
}

// What Excalidraw cannot store: gradient strokes / fills and the background wash.
// Each gradient is drawn with a sentinel colour, replaced by url(#id) in the SVG
// and by a plain fallback colour in the .excalidraw scene.
function postProcess(sk, svg, json) {
  let defs = '';
  sk.grads.forEach((g, i) => {
    const [ox, oy] = g.off;
    if (!svg.includes(g.s)) throw new Error(`gradient sentinel ${g.s} not found in the SVG`);
    defs += `<linearGradient id="gem${i}" gradientUnits="userSpaceOnUse" x1="${ox}" y1="${g.diag ? oy : 0}" x2="${ox + g.w}" y2="${g.diag ? oy + g.h : 0}">` +
      (g.stops || sk.stops).map(([o, c]) => `<stop offset="${o}" stop-color="${c}"/>`).join('') + '</linearGradient>';
    svg = svg.split(g.s).join(`url(#gem${i})`);
    json = json.split(g.s).join(g.fallback);
  });
  // defs + wash go right after the opaque background rectangle
  const m = svg.match(/<rect x="0" y="0" width="[\d.]+" height="[\d.]+" fill="#[0-9a-f]+"><\/rect>/);
  if (!m) throw new Error('background rectangle not found in the SVG');
  svg = svg.replace(m[0], m[0] + `<defs>${defs}${sk.washDefs || ''}</defs>${sk.wash || ''}`);
  if (/#fe1[0-9a-f]{3}/.test(svg + json)) throw new Error('a gradient sentinel colour is left in the output');
  const scene = JSON.parse(json);
  scene.source = 'scripts/visuals'; // instead of the random local port
  return { svg: svg + '\n', json: JSON.stringify(scene, null, 2) + '\n' };
}

// Rasterises through <img>, as GitHub does: scripts and external requests are off.
async function toPng(browser, svg, out) {
  const [, w, h] = svg.match(/width="([\d.]+)" height="([\d.]+)"/).map(Number);
  const page = await browser.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: 1 });
  await page.setContent(`<body style="margin:0"><img src="data:image/svg+xml;base64,${Buffer.from(svg).toString('base64')}" width="${w}" height="${h}" style="display:block">`);
  await page.evaluate(() => document.images[0].decode());
  await page.screenshot({ path: out });
  await page.close();
}

async function main() {
  const args = process.argv.slice(2);
  const check = args.includes('--check');
  const outArg = args.indexOf('--out');
  const target = outArg >= 0 ? path.resolve(args[outArg + 1]) : DOCS;
  const outDir = path.join(BUILD, 'out');
  fs.mkdirSync(outDir, { recursive: true });
  fs.mkdirSync(target, { recursive: true });

  const seeds = JSON.parse(fs.readFileSync(path.join(HERE, 'seeds.json'), 'utf8'));
  const { chromium } = loadPlaywright();
  const srv = await serve(await bundle());
  const browser = await chromium.launch();
  const written = [];
  let drift = 0;
  try {
    const page = await browser.newPage();
    page.on('pageerror', (e) => { throw e; });
    await page.goto(`http://127.0.0.1:${srv.address().port}/`);
    await page.waitForFunction(() => window.EX);
    for (const { name, image } of SCENES) {
      const file = path.join(HERE, `${name}.spec.cjs`);
      delete require.cache[file];
      const sk = require(file);
      sk.elements.forEach((e, i) => { e.id = e.id || `${e.type}-${i}`; });
      const raw = await page.evaluate(exportScene, {
        name, pinned: seeds[name] || [],
        sk: { elements: sk.elements, background: sk.background, padding: sk.padding },
      });
      const { svg, json } = postProcess(sk, raw.svg, raw.json);
      const scene = path.join(outDir, `${name}.excalidraw`);
      const img = path.join(outDir, `${name}.${image}`);
      fs.writeFileSync(scene, json);
      if (image === 'svg') fs.writeFileSync(img, svg);
      else await toPng(browser, svg, img);
      written.push(scene, img);
    }
    drift = await sync(browser, written, target, check);
  } finally {
    await browser.close();
    srv.close();
  }
  if (check && drift) {
    console.error(`${drift} file(s) differ from the render: run "npm run render" and commit the result (see README.md).`);
    process.exit(1);
  }

}

// PNG bytes depend on the browser build (encoder settings); pixels are what matters.
async function samePixels(browser, a, b) {
  const page = await browser.newPage();
  const uri = (f) => `data:image/png;base64,${fs.readFileSync(f).toString('base64')}`;
  const same = await page.evaluate(async (uris) => {
    const data = [];
    for (const u of uris) {
      const img = new Image();
      img.src = u;
      await img.decode();
      const c = new OffscreenCanvas(img.naturalWidth, img.naturalHeight);
      const ctx = c.getContext('2d');
      ctx.drawImage(img, 0, 0);
      data.push({ w: c.width, h: c.height, px: ctx.getImageData(0, 0, c.width, c.height).data });
    }
    const [x, y] = data;
    return x.w === y.w && x.h === y.h && x.px.every((v, i) => v === y.px[i]);
  }, [uri(a), uri(b)]);
  await page.close();
  return same;
}

// Compares the fresh render with the target directory; unless `check`, copies what changed.
// A PNG whose pixels are unchanged is left alone, so that another browser build does not rewrite it.
async function sync(browser, rendered, target, check) {
  let changed = 0;
  for (const f of rendered) {
    const dest = path.join(target, path.basename(f));
    let state = 'changed';
    if (fs.existsSync(dest)) {
      if (fs.readFileSync(dest).equals(fs.readFileSync(f))) state = 'identical';
      else if (f.endsWith('.png') && await samePixels(browser, dest, f)) state = 'identical pixels, other PNG encoding';
    }
    if (state === 'changed') {
      changed++;
      if (check) state = 'DIFFERENT';
      else { fs.copyFileSync(f, dest); state = 'written'; }
    }
    console.log(`${state}: ${path.relative(process.cwd(), dest)}`);
  }
  return changed;
}

async function main() {
  const args = process.argv.slice(2);
  const check = args.includes('--check');
  const outArg = args.indexOf('--out');
  const target = outArg >= 0 ? path.resolve(args[outArg + 1]) : DOCS;
  const outDir = path.join(BUILD, 'out');
  fs.mkdirSync(outDir, { recursive: true });
  fs.mkdirSync(target, { recursive: true });

  const seeds = JSON.parse(fs.readFileSync(path.join(HERE, 'seeds.json'), 'utf8'));
  const { chromium } = loadPlaywright();
  const srv = await serve(await bundle());
  const browser = await chromium.launch();
  const written = [];
  let drift = 0;
  try {
    const page = await browser.newPage();
    page.on('pageerror', (e) => { throw e; });
    await page.goto(`http://127.0.0.1:${srv.address().port}/`);
    await page.waitForFunction(() => window.EX);
    for (const { name, image } of SCENES) {
      const file = path.join(HERE, `${name}.spec.cjs`);
      delete require.cache[file];
      const sk = require(file);
      sk.elements.forEach((e, i) => { e.id = e.id || `${e.type}-${i}`; });
      const raw = await page.evaluate(exportScene, {
        name, pinned: seeds[name] || [],
        sk: { elements: sk.elements, background: sk.background, padding: sk.padding },
      });
      const { svg, json } = postProcess(sk, raw.svg, raw.json);
      const scene = path.join(outDir, `${name}.excalidraw`);
      const img = path.join(outDir, `${name}.${image}`);
      fs.writeFileSync(scene, json);
      if (image === 'svg') fs.writeFileSync(img, svg);
      else await toPng(browser, svg, img);
      written.push(scene, img);
    }
    drift = await sync(browser, written, target, check);
  } finally {
    await browser.close();
    srv.close();
  }
  if (check && drift) {
    console.error(`${drift} file(s) differ from the render: run "npm run render" and commit the result (see README.md).`);
    process.exit(1);
  }

}

// PNG bytes depend on the browser build (encoder settings); pixels are what matters.
async function samePixels(browser, a, b) {
  const page = await browser.newPage();
  const uri = (f) => `data:image/png;base64,${fs.readFileSync(f).toString('base64')}`;
  const same = await page.evaluate(async (uris) => {
    const data = [];
    for (const u of uris) {
      const img = new Image();
      img.src = u;
      await img.decode();
      const c = new OffscreenCanvas(img.naturalWidth, img.naturalHeight);
      const ctx = c.getContext('2d');
      ctx.drawImage(img, 0, 0);
      data.push({ w: c.width, h: c.height, px: ctx.getImageData(0, 0, c.width, c.height).data });
    }
    const [x, y] = data;
    return x.w === y.w && x.h === y.h && x.px.every((v, i) => v === y.px[i]);
  }, [uri(a), uri(b)]);
  await page.close();
  return same;
}

async function compare(browser, written) {
  let drift = 0;
  for (const f of written) {
    const committed = path.join(DOCS, path.basename(f));
    const rel = path.relative(process.cwd(), committed);
    let verdict = 'DIFFERENT';
    if (fs.existsSync(committed)) {
      if (fs.readFileSync(committed).equals(fs.readFileSync(f))) verdict = 'identical';
      else if (f.endsWith('.png') && await samePixels(browser, committed, f)) verdict = 'identical pixels (other PNG encoding)';
    }
    console.log(`${verdict}: ${rel}`);
    if (verdict === 'DIFFERENT') drift++;
  }
  return drift;
}

main().catch((e) => { console.error(e.message || e); process.exit(1); });

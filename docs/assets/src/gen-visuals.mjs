// Generates the two README visuals as self-contained sources (font embedded, no network at render time):
//
//   docs/assets/header.svg           README banner, 1280 x 360 (rendered at 2x)
//   docs/assets/social-preview.html  GitHub social preview, 1280 x 640
//
//   node docs/assets/src/gen-visuals.mjs      (docs/assets/src/render-visuals.sh runs it, then renders the PNGs)
//
// One drawing, two layouts. The drawing is an isometric desk in the family of the portal's landing illustration
// (scripts/gen-hero.mjs: same projection, palette and beige 1980s hardware), telling what the portal does:
// employees (the pawns), the portal (the CRT) and the seat pool (the tray of keycaps, one seat on its way).
// No third-party logo or brand mark, no count, no version: nothing here goes stale with a release.
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const ASSETS = join(HERE, '..');
const FONT = readFileSync(join(HERE, 'fonts', 'JetBrainsMono-latin.woff2')).toString('base64');
const FONT_FACE = `@font-face{font-family:"JBM";font-weight:100 800;src:url(data:font/woff2;base64,${FONT}) format("woff2")}`;

// Palette: Catppuccin Mocha surfaces, faded beige hardware, accent gradient teal -> green -> lime.
const P = {
  crust: '#11111b', mantle: '#181825', base: '#1e1e2e', text: '#cdd6f4', muted: '#a6adc8', faint: '#7f849c',
  teal: '#4fa596', green: '#7dbb86', lime: '#bfd38a', mint: '#8fcfba', phosphor: '#a6e3a1',
};
const beige = { top: '#d8d1c2', front: '#c3bba9', right: '#a59d8c', dark: '#8f8778', key: '#ebe5d8' };

// ---------------------------------------------------------------------------------------------------------------
// The drawing. World axes: x to the right, y towards the viewer, z up. Isometric projection.
// ---------------------------------------------------------------------------------------------------------------
function scene() {
  const C = Math.cos(Math.PI / 6), S = Math.sin(Math.PI / 6);
  let minX = 1e9, minY = 1e9, maxX = -1e9, maxY = -1e9;
  const iso = (x, y, z = 0) => {
    const X = (x - y) * C, Y = (x + y) * S - z;
    minX = Math.min(minX, X); maxX = Math.max(maxX, X); minY = Math.min(minY, Y); maxY = Math.max(maxY, Y);
    return [X, Y];
  };
  const f = (n) => Math.round(n * 10) / 10;
  const pts = (arr) => arr.map((p) => `${f(p[0])},${f(p[1])}`).join(' ');
  const poly = (arr, attrs) => `<polygon points="${pts(arr)}" ${attrs}/>`;
  const top = (x0, y0, x1, y1, z) => [iso(x0, y0, z), iso(x1, y0, z), iso(x1, y1, z), iso(x0, y1, z)];
  const out = [];

  /** Visible faces of a box: right (+x), front (+y), top. */
  function box(x0, y0, z0, x1, y1, z1, { right, front, topFill, extra = '' }) {
    out.push(poly([iso(x1, y0, z1), iso(x1, y1, z1), iso(x1, y1, z0), iso(x1, y0, z0)], `fill="${right}" ${extra}`));
    out.push(poly([iso(x0, y1, z1), iso(x1, y1, z1), iso(x1, y1, z0), iso(x0, y1, z0)], `fill="${front}" ${extra}`));
    out.push(poly(top(x0, y0, x1, y1, z1), `fill="${topFill}" ${extra}`));
  }
  /** Group drawn flat (u right, v down) on a vertical plane facing the viewer (+y), anchored top-left. */
  function onFront(x, y, z, w, h, body) {
    iso(x + w, y, z - h);
    const [e, g] = iso(x, y, z);
    return `<g transform="matrix(${f(C * 1000) / 1000} ${S} 0 1 ${f(e)} ${f(g)})">${body}</g>`;
  }
  /** A seat: one keycap in the accent colours. */
  function seat(x, y, z, s = 30, h = 9, extra = '') {
    box(x, y, z, x + s, y + s, z + h, { right: '#3f8577', front: '#4fa596', topFill: 'url(#m-accent)', extra });
    out.push(poly(top(x + 5, y + 5, x + s - 5, y + s - 5, z + h + 0.1), `fill="#ffffff" opacity=".16" ${extra}`));
  }

  // 1. Desk ------------------------------------------------------------------------------------------------------
  const DX0 = -30, DX1 = 424, DY0 = 0, DY1 = 338, DT = 12;
  for (const [lx, ly] of [[DX1 - 16, DY0 + 4], [DX0 + 4, DY1 - 16], [DX1 - 16, DY1 - 16]]) {
    box(lx, ly, -DT - 30, lx + 12, ly + 12, -DT, { right: 'url(#m-legR)', front: 'url(#m-legF)', topFill: P.base });
  }
  box(DX0, DY0, -DT, DX1, DY1, 0, { right: '#1b1b28', front: '#232334', topFill: 'url(#m-desk)' });
  out.push(poly(top(DX0, DY0, DX1, DY1, 0), 'fill="none" stroke="url(#m-accent)" stroke-width="1.8" stroke-linejoin="round" opacity=".6"'));
  {
    const [gx, gy] = iso(130, 215, 0);
    out.push(`<ellipse cx="${f(gx)}" cy="${f(gy)}" rx="160" ry="66" fill="url(#m-glow)"/>`);
  }

  // 2. The portal: system unit + CRT monitor -----------------------------------------------------------------------
  const U = { x0: 18, x1: 232, y0: 34, y1: 168, h: 44 };
  box(U.x0, U.y0, 0, U.x1, U.y1, U.h, { right: beige.right, front: beige.front, topFill: beige.top });
  {
    const W = U.x1 - U.x0;
    out.push(onFront(U.x0, U.y1, U.h, W, U.h, `
    <rect x="10" y="12" width="34" height="7" rx="1.5" fill="url(#m-accent)" opacity=".85"/>
    <circle cx="16" cy="31" r="2.6" fill="${P.phosphor}"/><circle cx="16" cy="31" r="6" fill="${P.phosphor}" opacity=".18"/>
    ${[0, 1, 2, 3, 4, 5, 6].map((i) => `<rect x="${58 + i * 6}" y="14" width="2.4" height="18" rx="1.2" fill="${beige.dark}"/>`).join('')}
    ${[8, 25].map((y) => `
    <rect x="${W - 104}" y="${y}" width="92" height="13" rx="1.5" fill="${beige.right}"/>
    <rect x="${W - 96}" y="${y + 5.2}" width="62" height="2.6" rx="1.3" fill="#2a2a35"/>
    <rect x="${W - 28}" y="${y + 3}" width="10" height="7" rx="1" fill="${beige.dark}"/>`).join('')}`));
  }
  const M = { x0: 48, x1: 204, yb: 118, yf: 150, z0: U.h + 4, z1: U.h + 150 };
  const T = { x0: 82, x1: 170, y: 52, z0: M.z0 + 26, z1: M.z1 - 30 };
  box(96, 100, U.h, 156, 140, M.z0, { right: beige.dark, front: beige.right, topFill: beige.front });
  out.push(poly([iso(M.x1, M.yb, M.z1), iso(T.x1, T.y, T.z1), iso(T.x1, T.y, T.z0), iso(M.x1, M.yb, M.z0)], `fill="${beige.right}"`));
  out.push(poly([iso(M.x0, M.yb, M.z1), iso(M.x1, M.yb, M.z1), iso(T.x1, T.y, T.z1), iso(T.x0, T.y, T.z1)], `fill="${beige.top}"`));
  for (let i = 0; i < 6; i++) {
    const a = iso(T.x0 + 16 + i * 10, T.y + 18, T.z1 + 2 + (M.z1 - T.z1) * 0.22), b = iso(T.x0 + 16 + i * 10, T.y + 44, T.z1 + 2 + (M.z1 - T.z1) * 0.55);
    out.push(`<line x1="${f(a[0])}" y1="${f(a[1])}" x2="${f(b[0])}" y2="${f(b[1])}" stroke="${beige.dark}" stroke-width="2.2" stroke-linecap="round"/>`);
  }
  box(M.x0, M.yb, M.z0, M.x1, M.yf, M.z1, { right: beige.right, front: beige.front, topFill: beige.top });
  {
    const W = M.x1 - M.x0, H = M.z1 - M.z0;
    const sx = 13, sy = 13, sw = W - 26, sh = H - 40;
    const lines = [['C:\\&gt; gca request', 1], ['ELIGIBLE ..... YES', 0.9], ['SEAT .... ASSIGNED', 0.8]];
    out.push(onFront(M.x0, M.yf, M.z1, W, H, `
    <rect x="${sx - 5}" y="${sy - 5}" width="${sw + 10}" height="${sh + 10}" rx="14" fill="${beige.right}"/>
    <rect x="${sx}" y="${sy}" width="${sw}" height="${sh}" rx="11" fill="url(#m-phosphor)"/>
    <g font-family="JBM, ui-monospace, Menlo, Consolas, monospace" font-size="9.6" font-weight="700" fill="${P.phosphor}">
      ${lines.map(([t, o], i) => `<text x="${sx + 10}" y="${sy + 24 + i * 17}" opacity="${o}">${t}</text>`).join('')}
      <text x="${sx + 10}" y="${sy + 24 + 3 * 17 + 4}">C:\\&gt;</text>
      <rect x="${sx + 40}" y="${sy + 24 + 3 * 17 - 4.5}" width="6" height="9.5"/>
    </g>
    <rect x="${sx}" y="${sy}" width="${sw}" height="${sh}" rx="11" fill="url(#m-scan)"/>
    <path d="M${sx + 8} ${sy + 22} Q${sx + 10} ${sy + 8} ${sx + 30} ${sy + 7}" fill="none" stroke="#ffffff" stroke-width="3" stroke-linecap="round" opacity=".12"/>
    <rect x="14" y="${H - 18}" width="26" height="5" rx="2.5" fill="url(#m-accent)" opacity=".8"/>
    <circle cx="${W - 46}" cy="${H - 15.5}" r="4.4" fill="${beige.dark}"/>
    <circle cx="${W - 32}" cy="${H - 15.5}" r="4.4" fill="${beige.dark}"/>
    <circle cx="${W - 18}" cy="${H - 15.5}" r="2.4" fill="${P.phosphor}"/>`));
  }

  // 3. The seat pool: a tray of keycaps, some already handed out ---------------------------------------------------
  const TR = { x0: 268, y0: 36, s: 30, gap: 11, pad: 11, cols: 3, rows: 4, h: 7 };
  const cell = (c, r) => [TR.x0 + TR.pad + c * (TR.s + TR.gap), TR.y0 + TR.pad + r * (TR.s + TR.gap)];
  TR.x1 = TR.x0 + 2 * TR.pad + TR.cols * TR.s + (TR.cols - 1) * TR.gap;
  TR.y1 = TR.y0 + 2 * TR.pad + TR.rows * TR.s + (TR.rows - 1) * TR.gap;
  box(TR.x0, TR.y0, 0, TR.x1, TR.y1, TR.h, { right: '#0f0f18', front: '#161622', topFill: '#26263a' });
  out.push(poly(top(TR.x0, TR.y0, TR.x1, TR.y1, TR.h), 'fill="none" stroke="#45475a" stroke-width="1.2" stroke-linejoin="round"'));
  const taken = new Set(['0,2', '0,3', '1,3']); // seats handed out: empty slots, nearest to the employees
  for (let r = 0; r < TR.rows; r++) for (let c = 0; c < TR.cols; c++) {
    const [x, y] = cell(c, r);
    if (taken.has(`${c},${r}`)) {
      out.push(poly(top(x, y, x + TR.s, y + TR.s, TR.h + 0.1), 'fill="#0b0b12" stroke="#45475a" stroke-width="1" stroke-dasharray="3 3"'));
    } else seat(x, y, TR.h);
  }

  // 4. Mug (same as the landing illustration) ----------------------------------------------------------------------
  {
    const cx = 384, cy = 292, r = 15, ch = 36;
    const rx = r * Math.SQRT2 * C, ry = r * Math.SQRT2 * S;
    const [bx, by] = iso(cx, cy, 0), [tx, ty] = iso(cx, cy, ch);
    const [hx, hy] = iso(cx + r + 4, cy, ch * 0.5);
    out.push(`<ellipse cx="${f(hx + 2)}" cy="${f(hy)}" rx="7" ry="9" fill="none" stroke="${P.green}" stroke-width="4"/>`);
    out.push(`<path d="M${f(bx - rx)},${f(ty)} L${f(bx - rx)},${f(by)} A${f(rx)},${f(ry)} 0 0 0 ${f(bx + rx)},${f(by)} L${f(bx + rx)},${f(ty)} Z" fill="url(#m-mug)"/>`);
    out.push(`<ellipse cx="${f(tx)}" cy="${f(ty)}" rx="${f(rx)}" ry="${f(ry)}" fill="${P.lime}"/>`);
    out.push(`<ellipse cx="${f(tx)}" cy="${f(ty + 1)}" rx="${f(rx - 3)}" ry="${f(ry - 2)}" fill="#3b2f2a"/>`);
    out.push(`<path d="M${f(tx - 4)},${f(ty - 9)} c-10,-13 9,-21 -2,-37 c-7,-11 4,-19 2,-28" fill="none" stroke="url(#m-steam)" stroke-width="4" stroke-linecap="round"/>`);
  }

  // 5. Employees: three pawns in front of the screen; two hold a seat, the third one is being served ---------------
  const PY = 290, PH = 50, PR = 15;
  const pawnX = [34, 104, 174];
  const headTop = (x) => iso(x, PY, PH + 22);
  function pawn(x) {
    const rx = PR * Math.SQRT2 * C, ry = PR * Math.SQRT2 * S;
    const [bx, by] = iso(x, PY, 0), [nx, ny] = iso(x, PY, PH);
    out.push(`<ellipse cx="${f(bx + 5)}" cy="${f(by + 3)}" rx="${f(rx + 5)}" ry="${f(ry + 2)}" fill="#0b0b12" opacity=".45"/>`);
    out.push(`<path d="M${f(bx - rx)},${f(by)} A${f(rx)},${f(ry)} 0 0 0 ${f(bx + rx)},${f(by)} L${f(nx + 6)},${f(ny)} L${f(nx - 6)},${f(ny)} Z" fill="url(#m-pawn)"/>`);
    out.push(`<circle cx="${f(nx)}" cy="${f(ny - 8)}" r="13" fill="url(#m-head)"/>`);
  }
  pawnX.forEach(pawn);
  // Seats held: a keycap floating above the head, with a soft halo.
  for (const x of pawnX.slice(0, 2)) {
    const [hx, hy] = headTop(x);
    out.push(`<ellipse cx="${f(hx)}" cy="${f(hy - 22)}" rx="46" ry="34" fill="url(#m-halo)"/>`);
    seat(x - 15, PY - 15, PH + 34);
  }
  // The seat on its way: dotted trail from its slot in the pool to the third employee.
  {
    const [sx, sy] = cell(1, 3);
    const a = iso(sx + TR.s / 2, sy + TR.s / 2, TR.h + 2), b = iso(pawnX[2], PY, PH + 34);
    const ctl = [(a[0] + b[0]) / 2 + 4, (a[1] + b[1]) / 2 - 6];
    const at = (t) => [0, 1].map((i) => (1 - t) ** 2 * a[i] + 2 * t * (1 - t) * ctl[i] + t ** 2 * b[i]);
    const k = at(0.5), tip = at(0.97), s = 30, h = 9;
    out.push(`<path d="M${f(a[0])},${f(a[1])} Q${f(ctl[0])},${f(ctl[1])} ${f(tip[0])},${f(tip[1])}" fill="none" stroke="${P.mint}" stroke-width="3.2" stroke-linecap="round" stroke-dasharray="0.1 9.5"/>`);
    out.push(`<path d="M${f(tip[0] + 12)},${f(tip[1] - 6)} L${f(tip[0])},${f(tip[1])} L${f(tip[0] + 5)},${f(tip[1] + 12)}" fill="none" stroke="${P.mint}" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"/>`);
    // The keycap itself, drawn in screen space around k (same faces as seat()).
    const q = (x, y, z) => [k[0] + (x - y) * C, k[1] + (x + y) * S - z];
    const c = s / 2;
    out.push(`<ellipse cx="${f(k[0])}" cy="${f(k[1])}" rx="52" ry="38" fill="url(#m-halo)"/>`);
    out.push(poly([q(c, -c, h), q(c, c, h), q(c, c, 0), q(c, -c, 0)], 'fill="#3f8577"'));
    out.push(poly([q(-c, c, h), q(c, c, h), q(c, c, 0), q(-c, c, 0)], 'fill="#4fa596"'));
    out.push(poly([q(-c, -c, h), q(c, -c, h), q(c, c, h), q(-c, c, h)], 'fill="url(#m-accent)"'));
    out.push(poly([q(-c + 5, -c + 5, h), q(c - 5, -c + 5, h), q(c - 5, c - 5, h), q(-c + 5, c - 5, h)], 'fill="#ffffff" opacity=".16"'));
  }

  const pad = 14;
  const vb = [f(minX - pad), f(minY - pad), f(maxX - minX + 2 * pad), f(maxY - minY + 2 * pad)];
  const defs = `
<linearGradient id="m-accent" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="${P.teal}"/><stop offset=".55" stop-color="${P.green}"/><stop offset="1" stop-color="${P.lime}"/></linearGradient>
<linearGradient id="m-mug" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="${P.teal}"/><stop offset=".6" stop-color="${P.green}"/><stop offset="1" stop-color="#5d9a77"/></linearGradient>
<linearGradient id="m-desk" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#2b2c3f"/><stop offset="1" stop-color="#232435"/></linearGradient>
<linearGradient id="m-legF" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#232334"/><stop offset="1" stop-color="#232334" stop-opacity="0"/></linearGradient>
<linearGradient id="m-legR" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#1b1b28"/><stop offset="1" stop-color="#1b1b28" stop-opacity="0"/></linearGradient>
<linearGradient id="m-pawn" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="${beige.key}"/><stop offset=".55" stop-color="${beige.front}"/><stop offset="1" stop-color="${beige.dark}"/></linearGradient>
<radialGradient id="m-head" cx=".35" cy=".32" r=".8"><stop offset="0" stop-color="${beige.key}"/><stop offset=".6" stop-color="${beige.front}"/><stop offset="1" stop-color="${beige.dark}"/></radialGradient>
<radialGradient id="m-glow"><stop offset="0" stop-color="${P.phosphor}" stop-opacity=".10"/><stop offset="1" stop-color="${P.phosphor}" stop-opacity="0"/></radialGradient>
<radialGradient id="m-halo"><stop offset="0" stop-color="${P.mint}" stop-opacity=".28"/><stop offset="1" stop-color="${P.mint}" stop-opacity="0"/></radialGradient>
<radialGradient id="m-phosphor" cx=".45" cy=".4" r=".75"><stop offset="0" stop-color="#1f3a2d"/><stop offset="1" stop-color="#0d1712"/></radialGradient>
<pattern id="m-scan" width="4" height="3" patternUnits="userSpaceOnUse"><rect width="4" height="1" fill="#000" opacity=".22"/></pattern>
<linearGradient id="m-steam" x1="0" y1="1" x2="0" y2="0"><stop offset="0" stop-color="#9399b2" stop-opacity=".8"/><stop offset="1" stop-color="#9399b2" stop-opacity="0"/></linearGradient>`;
  return { vb, defs, body: out.join('\n') };
}

const SC = scene();
/** The drawing as a nested <svg>, fitted in the given box (bottom-right aligned). */
const motif = (x, y, w, h) =>
  `<svg x="${x}" y="${y}" width="${w}" height="${h}" viewBox="${SC.vb.join(' ')}" preserveAspectRatio="xMidYMid meet">\n${SC.body}\n</svg>`;

const NAME = 'GCA License Portal';
const LINE = 'Self-service Gemini Code Assist seats, reclaimed when unused.';
const GENERATED = 'Generated by docs/assets/src/gen-visuals.mjs: do not edit by hand.';

// ---------------------------------------------------------------------------------------------------------------
// Banner: 1280 x 360, a dark rounded card on a transparent page (reads on light and dark GitHub).
// ---------------------------------------------------------------------------------------------------------------
const header = `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="360" viewBox="0 0 1280 360" role="img" aria-label="${NAME}: ${LINE}">
<!-- ${GENERATED} -->
<style>${FONT_FACE}
text{font-family:"JBM",ui-monospace,Menlo,Consolas,monospace}</style>
<defs>${SC.defs}
<clipPath id="card"><rect width="1280" height="360" rx="28"/></clipPath>
<linearGradient id="bg" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#161622"/><stop offset="1" stop-color="${P.crust}"/></linearGradient>
<radialGradient id="washA" cx=".08" cy="-.1" r=".7"><stop offset="0" stop-color="${P.teal}" stop-opacity=".22"/><stop offset="1" stop-color="${P.teal}" stop-opacity="0"/></radialGradient>
<radialGradient id="washB" cx=".78" cy=".55" r=".5"><stop offset="0" stop-color="${P.lime}" stop-opacity=".08"/><stop offset="1" stop-color="${P.lime}" stop-opacity="0"/></radialGradient>
<linearGradient id="word" gradientUnits="userSpaceOnUse" x1="545" y1="0" x2="780" y2="0"><stop offset="0" stop-color="${P.teal}"/><stop offset=".55" stop-color="${P.green}"/><stop offset="1" stop-color="${P.lime}"/></linearGradient>
</defs>
<g clip-path="url(#card)">
<rect width="1280" height="360" fill="url(#bg)"/>
<rect width="1280" height="360" fill="url(#washA)"/>
<rect width="1280" height="360" fill="url(#washB)"/>
<text x="72" y="112" font-size="17" font-weight="600" fill="${P.faint}" letter-spacing="2.5">C:\\&gt; SEATS ON REQUEST</text>
<text x="70" y="194" font-size="66" font-weight="800" fill="${P.text}" letter-spacing="-1.5">GCA License <tspan fill="url(#word)">Portal</tspan></text>
<rect x="72" y="224" width="88" height="5" rx="2.5" fill="url(#m-accent)"/>
<text x="72" y="272" font-size="21" font-weight="500" fill="${P.muted}">${LINE}</text>
${motif(800, 6, 452, 350)}
</g>
<rect x=".75" y=".75" width="1278.5" height="358.5" rx="27.5" fill="none" stroke="#45475a" stroke-opacity=".7" stroke-width="1.5"/>
</svg>
`;

// ---------------------------------------------------------------------------------------------------------------
// Social preview: 1280 x 640, text on the left, the same drawing on the right.
// ---------------------------------------------------------------------------------------------------------------
const chips = ['Go on Cloud Run', 'Terraform', 'Apache-2.0'];
const social = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>GCA License Portal social preview</title>
<!-- ${GENERATED}
     GitHub social preview, 1280 x 640. Same drawing and name as header.svg. Font: JetBrains Mono (SIL OFL 1.1), embedded. -->
<style>
${FONT_FACE}
*{box-sizing:border-box;margin:0;padding:0}
html,body{width:1280px;height:640px;overflow:hidden}
body{position:relative;font-family:"JBM",ui-monospace,Menlo,Consolas,monospace;color:${P.text};
  background:radial-gradient(900px 520px at 6% -12%,rgba(79,165,150,.26),transparent 62%),
             radial-gradient(700px 520px at 80% 62%,rgba(191,211,138,.09),transparent 62%),
             linear-gradient(135deg,#161622,${P.crust})}
.motif{position:absolute;right:40px;top:70px;width:610px;height:520px}
.text{position:absolute;left:64px;top:60px;width:720px}
.eyebrow{font-size:22px;font-weight:600;letter-spacing:3px;color:${P.faint}}
h1{margin-top:22px;font-size:100px;line-height:104px;font-weight:800;letter-spacing:-3px}
h1 b{font-weight:800;background:linear-gradient(90deg,${P.teal},${P.green} 55%,${P.lime});-webkit-background-clip:text;background-clip:text;color:transparent}
.rule{margin-top:26px;width:120px;height:7px;border-radius:4px;background:linear-gradient(90deg,${P.teal},${P.green} 55%,${P.lime})}
p{margin-top:26px;font-size:32px;line-height:44px;font-weight:500;color:${P.text}}
p span{color:${P.muted}}
.chips{position:absolute;left:64px;bottom:54px;display:flex;gap:14px}
.chips span{font-size:22px;font-weight:600;line-height:1;padding:12px 18px;border-radius:999px;color:${P.text};
  background:rgba(49,50,68,.75);border:1.5px solid #585b70}
</style>
</head>
<body>
<svg class="motif" xmlns="http://www.w3.org/2000/svg" viewBox="${SC.vb.join(' ')}" preserveAspectRatio="xMaxYMid meet" aria-hidden="true">
<style>text{font-family:"JBM",ui-monospace,Menlo,Consolas,monospace}</style>
<defs>${SC.defs}</defs>
${SC.body}
</svg>
<div class="text">
  <div class="eyebrow">C:\\&gt; SEATS ON REQUEST</div>
  <h1>GCA License<br><b>Portal</b></h1>
  <div class="rule"></div>
  <p>Gemini Code Assist seats,<br>self-service: <span>granted in seconds,<br>reclaimed when unused.</span></p>
</div>
<div class="chips">${chips.map((c) => `<span>${c}</span>`).join('')}</div>
</body>
</html>
`;

writeFileSync(join(ASSETS, 'header.svg'), header);
writeFileSync(join(ASSETS, 'social-preview.html'), social);
console.log('ok: header.svg, social-preview.html');

// Shared drawing helpers: Catppuccin-dark sketch + Gemini gradient accents.
const F = 5; // Excalifont
const P = {
  bg: '#181825', base: '#1e1e2e', text: '#cdd6f4', sub: '#bac2de', dim: '#9399b2', line: '#a6adc8',
  blue: '#89b4fa', teal: '#94e2d5', yellow: '#f9e2af', peach: '#fab387', mauve: '#cba6f7', grey: '#9399b2',
  gBlue: '#4796e4', gPurple: '#847ace', gPink: '#c3677f',
};
const hex = (c) => [1, 3, 5].map(i => parseInt(c.slice(i, i + 2), 16));
const mix = (a, b, t) => '#' + hex(a).map((v, i) => Math.round(v * t + hex(b)[i] * (1 - t)).toString(16).padStart(2, '0')).join('');
module.exports = () => {
  const els = [], grads = [];
  // Gradients cannot be stored in Excalidraw elements: a sentinel colour is
  // replaced by url(#id) in the exported SVG and by `fallback` in the JSON.
  // (w, h) is the element's box, (ox, oy) its top-left in element-local space.
  const grad = (w, h, o = {}) => {
    const s = '#fe' + (0x1000 + grads.length).toString(16);
    grads.push({ s, w, h, off: o.off || [0, 0], fallback: o.fallback || P.gPurple, stops: o.stops, diag: o.diag });
    return s;
  };
  const box = (id, x, y, w, h, text, col, o = {}) => els.push({
    type: 'rectangle', id, x, y, width: w, height: h, strokeColor: o.stroke || col,
    backgroundColor: o.fill === undefined ? mix(col, P.bg, o.tint || 0.16) : o.fill, fillStyle: 'solid',
    strokeWidth: o.sw || 2, roughness: o.rough ?? 1, roundness: { type: 3 }, strokeStyle: o.dashed ? 'dashed' : 'solid',
    label: text ? { text, fontSize: o.fs || 18, fontFamily: F, strokeColor: o.ink || P.text } : undefined,
  });
  const txt = (x, y, text, fs = 18, color = P.text, o = {}) => els.push({ type: 'text', x, y, text, fontSize: fs, fontFamily: F, strokeColor: color, ...o });
  const arrow = (pts, o = {}) => {
    const [x0, y0] = pts[0];
    els.push({
      type: 'arrow', x: x0, y: y0, points: pts.map(([x, y]) => [x - x0, y - y0]), strokeColor: o.color || P.line, strokeWidth: o.sw || 2, roughness: o.rough ?? 1,
      strokeStyle: o.dashed ? 'dashed' : 'solid', endArrowhead: 'arrow', startArrowhead: o.both ? 'arrow' : null,
    });
  };
  const line = (pts, color, sw = 4, rough = 2) => els.push({ type: 'line', x: pts[0][0], y: pts[0][1], points: pts.map(([x, y]) => [x - pts[0][0], y - pts[0][1]]), strokeColor: color, strokeWidth: sw, roughness: rough });
  // Four-pointed sparkle with concave edges (same construction as the repo's
  // own internal/web/static/img/gemini-sparkle.svg: four quarter-circle arcs).
  const sparkle = (cx, cy, r, o = {}) => {
    const pts = [], N = o.n || 10;
    const corners = [[1, -1, 180, 90], [1, 1, 270, 180], [-1, 1, 360, 270], [-1, -1, 90, 0]];
    for (const [sx, sy, a0, a1] of corners) for (let i = 0; i < N; i++) {
      const a = (a0 + (a1 - a0) * i / N) * Math.PI / 180;
      pts.push([sx * r + r * Math.cos(a), sy * r + r * Math.sin(a)]); // relative to the centre
    }
    pts.push(pts[0].slice());
    const [fx, fy] = pts[0]; // first point = top tip (0, -r)
    const g = o.color || grad(2 * r, 2 * r, { diag: true, off: [-r - fx, -r - fy] });
    els.push({
      type: 'line', x: cx + fx, y: cy + fy, points: pts.map(([x, y]) => [x - fx, y - fy]),
      strokeColor: g, backgroundColor: o.fill === false ? 'transparent' : g, fillStyle: o.fillStyle || 'solid',
      strokeWidth: o.sw || 1, roughness: o.rough ?? 0, opacity: o.opacity ?? 100,
    });
  };
  return { F, P, mix, els, grads, grad, box, txt, arrow, line, sparkle };
};

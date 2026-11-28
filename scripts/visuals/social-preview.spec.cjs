// Social preview, 1280x640 -> docs/social-preview.excalidraw + docs/social-preview.png (node render.cjs, see README.md).
const L = require('./lib.cjs')();
const { P, els, box, txt, arrow, line, sparkle, grad, mix } = L;
const BG = '#14141f';

els.push({ type: 'rectangle', x: 0, y: 0, width: 1280, height: 640, strokeColor: 'transparent', backgroundColor: 'transparent', strokeWidth: 1, roughness: 0 }); // invisible frame: fixes the export bounds

// sparkle cluster, top right
sparkle(1098, 150, 92, { fillStyle: 'hachure', sw: 2.5, rough: 0.5, n: 14 });
sparkle(1200, 66, 26);
sparkle(992, 248, 17);

txt(70, 56, 'GCA License Portal', 80, P.text);
line([[72, 164], [340, 170], [690, 161]], grad(620, 12), 6, 2);
txt(70, 192, 'Self-service Gemini Code Assist licenses', 34, P.sub);
txt(70, 236, 'for your Google Cloud organization —', 34, P.sub);
txt(70, 280, 'approved in seconds, reclaimed when unused.', 34, P.sub);

const Y = 452; // flow axis
box('emp', 70, Y - 45, 150, 90, 'Employee', P.grey, { fs: 23, rough: 1.3 });
box('iap', 272, Y - 45, 160, 90, 'IAP\nGoogle SSO', P.blue, { fs: 22, rough: 1.3 });
box('app', 484, Y - 62, 250, 124, 'Portal + jobs\non Cloud Run', P.gPurple, { fs: 26, rough: 1.3, sw: 4, stroke: grad(250, 124), tint: 0.22 });
sparkle(734, Y - 62, 20);
const X = 836, W = 374;
box('pool', X, 352, W, 60, 'License pool · Procurement API', P.mauve, { fs: 21, rough: 1.3 });
box('dir', X, 424, W, 84, 'Enterprise directory\n(AD / Entra ID / LDAP …)', P.teal, { fs: 21, rough: 1.3 });
box('sql', X, 520, W, 60, 'Cloud SQL · PostgreSQL', P.yellow, { fs: 21, rough: 1.3 });
const a = { rough: 1.3, sw: 2.5 };
arrow([[226, Y], [265, Y]], a);
arrow([[438, Y], [477, Y]], a);
arrow([[742, Y - 26], [828, 386]], a);
arrow([[742, Y + 6], [828, 464]], a);
arrow([[742, Y + 36], [828, 546]], a);

txt(70, 560, 'Go · Terraform · Cloud Run · Apache-2.0', 23, P.dim);

const glow = (id, c) => `<radialGradient id="${id}"><stop offset="0" stop-color="${c}" stop-opacity="0.3"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></radialGradient>`;
module.exports = {
  elements: els, grads: L.grads, padding: 0, background: BG,
  stops: [[0, '#4796e4'], [0.5, '#847ace'], [1, '#c3677f']],
  washDefs: glow('w1', '#4796e4') + glow('w2', '#847ace') + glow('w3', '#c3677f'),
  wash: '<ellipse cx="120" cy="20" rx="620" ry="360" fill="url(#w1)"/><ellipse cx="1020" cy="120" rx="560" ry="380" fill="url(#w2)"/><ellipse cx="1240" cy="640" rx="560" ry="340" fill="url(#w3)"/>',
};

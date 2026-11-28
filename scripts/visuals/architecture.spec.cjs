// Architecture diagram -> docs/architecture.excalidraw + docs/architecture.svg (node render.cjs, see README.md).
const L = require('./lib.cjs')();
const { P, els, box, txt, arrow, line, sparkle, grad } = L;
const BG = P.bg;

// title
sparkle(64, 50, 26);
txt(104, 26, 'GCA License Portal — architecture', 36, P.text);
line([[106, 80], [330, 85], [690, 78]], grad(590, 10), 5, 2);

box('gcp', 310, 110, 780, 740, null, P.blue, { dashed: true, fill: 'transparent' });
txt(332, 122, 'Google Cloud project', 21, P.blue);

box('user', 40, 200, 190, 90, 'Employee / admin\n(browser)', P.grey, { fs: 19 });
box('iap', 340, 200, 220, 90, 'Identity-Aware Proxy\nGoogle SSO', P.blue, { fs: 19 });
txt(342, 298, 'optional: external HTTPS load\nbalancer + custom domain in front', 15, P.dim);

box('app', 660, 160, 400, 350, null, P.gPurple, { dashed: true, fill: 'transparent', stroke: grad(400, 350) });
txt(680, 171, 'gcalm — one Go binary, one image', 18, grad(290, 20, { stops: [[0, '#6fb0f0'], [0.5, '#a79df0'], [1, '#e08aa2']], fallback: '#a79df0' }));
sparkle(1060, 160, 22);
box('web', 680, 205, 360, 95, 'Cloud Run service  gcalm-web\nportal pages + JSON API', P.gPurple, { fs: 19, sw: 3, stroke: grad(360, 95), tint: 0.24 });
box('jobs', 680, 350, 360, 140, 'Cloud Run jobs  gcalm-*\nbuffer-retry · queue · purge\nsubscription-refresh\ndirectory-recheck · housekeeping', P.gPurple, { fs: 18, sw: 3, stroke: grad(360, 140), tint: 0.24 });

box('sched', 340, 375, 220, 90, 'Cloud Scheduler\n6 cron schedules', P.blue, { fs: 19 });
box('secrets', 340, 590, 220, 90, 'Secret Manager\nDB URL · API keys', P.yellow, { fs: 19 });
box('sql', 680, 590, 190, 90, 'Cloud SQL\nPostgreSQL 16', P.yellow, { fs: 19 });
box('ar', 900, 590, 160, 90, 'Artifact\nRegistry', P.peach, { fs: 19 });
box('wif', 340, 740, 310, 80, 'Workload Identity Federation\nkeyless deployer token', P.peach, { fs: 19 });
box('logs', 850, 740, 210, 80, 'Cloud Logging\n+ Monitoring alerts', P.grey, { fs: 19 });

box('ci', 40, 740, 190, 80, 'GitLab CI/CD\npipeline', P.grey, { fs: 19 });

const X = 1220, W = 380;
txt(X + 2, 76, 'Google APIs', 21, P.mauve);
box('proc', X, 110, W, 130, 'Cloud Commerce\nConsumer Procurement API\norders · license pool\nassign / unassign', P.mauve, { fs: 18 });
box('groups', X, 264, W, 90, 'Cloud Identity Groups API\ngroup holding the Gemini IAM roles', P.mauve, { fs: 18 });
txt(X + 2, 384, 'Your side', 21, P.teal);
box('dir', X, 418, W, 110, 'Enterprise directory\n(AD / Entra ID / LDAP …)\nHTTP API (simulator for dev)', P.teal, { fs: 18 });
box('smtp', X, 552, W, 80, 'SMTP relay\ne-mail notifications', P.teal, { fs: 18 });
box('tracker', X, 656, W, 80, 'GitLab / Jira\nuser feedback issues', P.teal, { fs: 18 });

arrow([[234, 245], [334, 245]]);
txt(242, 212, 'HTTPS', 16, P.sub);
arrow([[564, 245], [674, 250]]);
txt(568, 213, 'signed JWT', 15, P.sub);
arrow([[564, 420], [674, 420]]);
txt(572, 388, 'run (cron)', 15, P.sub);
arrow([[564, 615], [668, 516]], { dashed: true });
txt(556, 536, 'env vars', 16, P.sub);
arrow([[775, 514], [775, 586]], { both: true });
arrow([[980, 586], [980, 514]], { dashed: true });
txt(992, 538, 'roll out', 16, P.sub);
arrow([[234, 780], [334, 780]], { dashed: true });
txt(250, 747, 'OIDC', 16, P.sub);
arrow([[654, 780], [760, 780], [760, 720], [925, 686]], { dashed: true });
txt(664, 716, 'push image', 16, P.sub);
arrow([[1064, 235], [1214, 175]]);
arrow([[1064, 285], [1214, 309]]);
arrow([[1064, 345], [1214, 470]]);
arrow([[1064, 400], [1214, 590]]);
arrow([[1064, 455], [1214, 694]]);

txt(40, 832, 'GitHub Actions: lint, tests,', 16, P.dim);
txt(40, 855, 'image on GHCR (no deploy)', 16, P.dim);

const glow = (id, c, o) => `<radialGradient id="${id}"><stop offset="0" stop-color="${c}" stop-opacity="${o}"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></radialGradient>`;
module.exports = {
  elements: els, grads: L.grads, padding: 32, background: BG,
  stops: [[0, '#4796e4'], [0.5, '#847ace'], [1, '#c3677f']],
  washDefs: glow('w1', '#4796e4', 0.2) + glow('w3', '#c3677f', 0.14),
  wash: '<ellipse cx="6%" cy="0" rx="42%" ry="48%" fill="url(#w1)"/><ellipse cx="100%" cy="100%" rx="40%" ry="50%" fill="url(#w3)"/>',
};

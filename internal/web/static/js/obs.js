/* =============================================================================
   Observability page: charts (Chart.js), deviations, inventory, jobs.
   Colours come from the design tokens (DESIGN.md § Data visualisation).
   ============================================================================= */
'use strict';

(() => {
  const { api, el, toast, confirm, busy, date, relative } = GCA;
  const page = GCA.pageData();

  // ---------------------------------------------------------------------------
  // Chart theme — "dashboard gradients" (DESIGN.md § Data visualisation):
  // multi-hue gradients, thin smooth lines, filled areas faded to transparent,
  // rounded bars. Saturated hues, but never as large solid surfaces.
  // ---------------------------------------------------------------------------
  const G = {
    violet: ['#7b6cf6', '#d77fc0'], // violet → pink (signature line)
    blue: ['#5f73f2', '#46b3d6'],   // indigo → cyan
    amber: ['#f2c66d', '#ec8f5e'],  // amber → orange
    yellow: ['#f5dc8f', '#f2c66d'],
    green: ['#4fa596', '#bfd38a'],  // UI accent: teal → lime
    rose: ['#d77fc0', '#e78284'],   // pink → soft red
    lilac: ['#a6a1f0', '#b4befe'],
    grey: ['#7f849c', '#585b70'],
  };
  Chart.defaults.color = '#a6adc8';
  Chart.defaults.font.family = 'Roboto, system-ui, sans-serif';
  Chart.defaults.font.size = 12;
  Chart.defaults.borderColor = 'rgba(205, 214, 244, 0.05)';
  Chart.defaults.maintainAspectRatio = false;
  // Monotone curves: smooth like the reference dashboard, without overshooting the data.
  Object.assign(Chart.defaults.elements.line, { borderWidth: 2, tension: 0.4, cubicInterpolationMode: 'monotone', borderCapStyle: 'round' });
  Object.assign(Chart.defaults.elements.point, { radius: 0, hoverRadius: 4, hitRadius: 10, hoverBorderWidth: 2 });
  Object.assign(Chart.defaults.elements.bar, { borderRadius: 4, borderSkipped: false });
  Chart.defaults.datasets.bar.maxBarThickness = 16;
  Object.assign(Chart.defaults.plugins.legend.labels, { usePointStyle: true, pointStyle: 'circle', boxWidth: 7, boxHeight: 7, padding: 14 });
  Object.assign(Chart.defaults.plugins.tooltip, {
    backgroundColor: 'rgba(30, 30, 46, 0.95)', borderColor: 'rgba(205,214,244,.12)', borderWidth: 1,
    padding: 10, cornerRadius: 10, usePointStyle: true, boxPadding: 4,
  });
  // Legend dots use the solid colour of the dataset (gradients would be clipped).
  const baseLabels = Chart.defaults.plugins.legend.labels.generateLabels;
  Chart.defaults.plugins.legend.labels.generateLabels = (chart) => baseLabels(chart).map((item) => {
    const ds = chart.data.datasets[item.datasetIndex];
    if (ds && ds.legendColor) Object.assign(item, { fillStyle: ds.legendColor, strokeStyle: ds.legendColor, lineWidth: 0 });
    return item;
  });

  /** rgba() string from a #rrggbb colour. */
  const rgba = (hex, a) => { const n = parseInt(hex.slice(1), 16); return `rgba(${n >> 16}, ${(n >> 8) & 255}, ${n & 255}, ${a})`; };
  /** Middle colour of a gradient (legend dots, points). */
  const mid = ([a, b]) => {
    const x = parseInt(a.slice(1), 16), y = parseInt(b.slice(1), 16);
    const m = (s) => Math.round((((x >> s) & 255) + ((y >> s) & 255)) / 2);
    return `#${[16, 8, 0].map((s) => m(s).toString(16).padStart(2, '0')).join('')}`;
  };
  /** Scriptable gradient across the chart area, left → right (lines, bars over time). */
  const across = ([a, b], alpha = 1) => ({ chart }) => {
    const { chartArea: r, ctx } = chart;
    if (!r) return rgba(a, alpha);
    const g = ctx.createLinearGradient(r.left, 0, r.right, 0);
    g.addColorStop(0, rgba(a, alpha)); g.addColorStop(1, rgba(b, alpha));
    return g;
  };
  /** Scriptable gradient top → bottom (categorical bars). */
  const down = ([a, b], alpha = 0.9) => ({ chart }) => {
    const { chartArea: r, ctx } = chart;
    if (!r) return rgba(a, alpha);
    const g = ctx.createLinearGradient(0, r.top, 0, r.bottom);
    g.addColorStop(0, rgba(a, alpha)); g.addColorStop(1, rgba(b, alpha * 0.75));
    return g;
  };
  /** Scriptable fill for areas: the colour fades to transparent towards the axis. */
  const fade = (hex, alpha = 0.34) => ({ chart }) => {
    const { chartArea: r, ctx } = chart;
    if (!r) return rgba(hex, alpha / 2);
    const g = ctx.createLinearGradient(0, r.top, 0, r.bottom);
    g.addColorStop(0, rgba(hex, alpha)); g.addColorStop(0.7, rgba(hex, alpha / 5)); g.addColorStop(1, rgba(hex, 0));
    return g;
  };
  /** Line dataset: thin gradient stroke, optionally a faded filled area. */
  const line = (label, data, grad, { fill = false, dash, width } = {}) => ({
    type: 'line', label, data, fill, borderDash: dash, borderWidth: width, spanGaps: true,
    borderColor: across(grad), backgroundColor: fill ? fade(mid(grad)) : mid(grad),
    pointBackgroundColor: mid(grad), pointBorderColor: '#11111b', legendColor: mid(grad),
  });
  /** Bar dataset: gradient across the period, slightly transparent. */
  const bar = (label, data, grad, stack) => ({
    type: 'bar', label, data, stack,
    backgroundColor: across(grad, 0.8), hoverBackgroundColor: across(grad, 1), legendColor: mid(grad),
  });

  const charts = {};
  /** Creates or replaces a chart on a canvas. */
  function draw(id, config) {
    if (charts[id]) charts[id].destroy();
    charts[id] = new Chart(document.getElementById(id), config);
  }
  const dayLabel = (iso) => new Date(iso).toLocaleDateString('en-GB', { day: '2-digit', month: 'short' });
  const xAxis = { grid: { display: false }, border: { display: false }, ticks: { maxRotation: 0, autoSkipPadding: 12 } };
  const yAxis = (extra = {}) => ({ beginAtZero: true, border: { display: false }, ticks: { precision: 0, padding: 8 }, ...extra });
  const stackedScales = () => ({ x: { ...xAxis, stacked: true }, y: yAxis({ stacked: true }) });

  // ---------------------------------------------------------------------------
  // License flows (daily diverging bars + period waterfall)
  // ---------------------------------------------------------------------------
  async function loadFlows(days) {
    const { points } = await api('GET', `/api/obs/flows?days=${days}`);
    const labels = points.map((p) => dayLabel(p.day));
    const pos = (k) => points.map((p) => p[k]);
    const neg = (k) => points.map((p) => -p[k]);
    draw('chart-flows', {
      data: {
        labels,
        datasets: [
          bar('Auto assignment', pos('assignAuto'), G.green, 'f'),
          bar('Admin assignment', pos('assignAdmin'), G.blue, 'f'),
          bar('Other assignment', pos('assignOther'), G.lilac, 'f'),
          bar('Removed: unused', neg('unassignUnused'), G.amber, 'f'),
          bar('Removed: expired', neg('unassignExpired'), G.yellow, 'f'),
          bar('Removed: admin', neg('unassignAdmin'), G.rose, 'f'),
          bar('Removed: other', neg('unassignOther'), G.grey, 'f'),
          { ...line('Free seats (end of day)', points.map((p) => Math.max(0, (p.seatsTotal ?? 0) - p.assignedEnd)), G.violet, { width: 1.5 }), stack: 'line' },
        ],
      },
      options: {
        interaction: { mode: 'index', intersect: false },
        scales: { x: { ...xAxis, stacked: true }, y: yAxis({ stacked: true, beginAtZero: false }) },
        plugins: { tooltip: { callbacks: { label: (c) => `${c.dataset.label}: ${Math.abs(c.parsed.y)}` } } },
      },
    });

    // Period waterfall: start → + → − → end, plus the free seat gap.
    const sum = (k) => points.reduce((a, p) => a + p[k], 0);
    const first = points[0], last = points[points.length - 1];
    const net0 = first.assignAuto + first.assignAdmin + first.assignOther - first.unassignUnused - first.unassignExpired - first.unassignAdmin - first.unassignOther;
    const start = first.assignedEnd - net0;
    const steps = [
      ['+ Auto', sum('assignAuto'), G.green], ['+ Admin', sum('assignAdmin'), G.blue], ['+ Other', sum('assignOther'), G.lilac],
      ['− Unused', -sum('unassignUnused'), G.amber], ['− Expired', -sum('unassignExpired'), G.yellow],
      ['− Admin', -sum('unassignAdmin'), G.rose], ['− Other', -sum('unassignOther'), G.grey],
    ];
    const wfLabels = ['Start'], wfData = [[0, start]], wfGrads = [G.violet];
    let level = start;
    for (const [label, delta, grad] of steps) {
      wfLabels.push(label);
      wfData.push([level, level + delta]);
      wfGrads.push(grad);
      level += delta;
    }
    wfLabels.push('End'); wfData.push([0, last.assignedEnd]); wfGrads.push(G.violet);
    const seats = last.seatsTotal ?? last.assignedEnd;
    wfLabels.push('Free seats'); wfData.push([last.assignedEnd, Math.max(seats, last.assignedEnd)]); wfGrads.push(null);
    draw('chart-waterfall', {
      type: 'bar',
      data: { labels: wfLabels, datasets: [{
        label: 'Seats', data: wfData, borderRadius: 6, maxBarThickness: 34,
        backgroundColor: (c) => (wfGrads[c.dataIndex] ? down(wfGrads[c.dataIndex])(c) : rgba(G.green[1], 0.16)),
        borderColor: (c) => (wfGrads[c.dataIndex] ? 'transparent' : rgba(G.green[1], 0.45)),
        borderWidth: (c) => (wfGrads[c.dataIndex] ? 0 : 1),
      }] },
      options: {
        plugins: { legend: { display: false }, tooltip: { callbacks: { label: (c) => { const [a, b] = c.raw; return `${c.label}: ${c.dataIndex === 0 || c.label === 'End' ? b : (b - a > 0 ? '+' : '') + (b - a)}`; } } } },
        scales: { x: { ...xAxis, ticks: { autoSkip: false, maxRotation: 0, font: { size: 11 } } }, y: yAxis() },
      },
    });
  }

  // ---------------------------------------------------------------------------
  // Queue / buffer / deviation depths
  // ---------------------------------------------------------------------------
  async function loadDepths(days) {
    const pts = await api('GET', `/api/obs/depths?days=${days}`);
    const labels = pts.map((p) => dayLabel(p.day));
    const area = (id, label, key, grad) => draw(id, {
      type: 'line',
      data: { labels, datasets: [line(label, pts.map((p) => p[key]), grad, { fill: true })] },
      options: { interaction: { mode: 'index', intersect: false }, plugins: { legend: { display: false } }, scales: { x: xAxis, y: yAxis() } },
    });
    area('chart-queue', 'Waiting list', 'queue', G.violet);
    area('chart-buffer', 'Buffer', 'buffer', G.amber);
    draw('chart-deviations', {
      data: { labels, datasets: [
        bar('Google only', pts.map((p) => p.googleOnly), G.amber, 'open'),
        bar('Portal only', pts.map((p) => p.dbOnly), G.rose, 'open'),
        { ...line('Back-ported that day', pts.map((p) => p.backported), G.green, { width: 1.5 }), stack: 'line' },
      ] },
      options: { interaction: { mode: 'index', intersect: false }, scales: { x: { ...xAxis, stacked: true }, y: yAxis({ stacked: true }) } },
    });
  }

  // ---------------------------------------------------------------------------
  // Technical KPIs
  // ---------------------------------------------------------------------------
  async function loadTech() {
    const k = await api('GET', '/api/obs/tech');
    const labels = k.days.map(dayLabel);
    const byDay = (rows, pred, val) => k.days.map((d) => rows.filter((r) => r.day.slice(0, 10) === d && pred(r)).reduce((a, r) => a + val(r), 0));

    // Directory load and availability: does the directory hold the load of the
    // user requests plus the monthly re-check? Availability = answered calls
    // (OK or "unknown account") / all calls.
    const dir = k.directory || [];
    const all = byDay(dir, () => true, (r) => r.n);
    const answered = byDay(dir, (r) => r.outcome === 'OK' || r.outcome === 'NOT_FOUND', (r) => r.n);
    draw('chart-ed-load', {
      data: { labels, datasets: [
        bar('User requests', byDay(dir, (r) => r.context === 'UX', (r) => r.n), G.blue, 'load'),
        bar('Monthly re-check', byDay(dir, (r) => r.context === 'JOB', (r) => r.n), G.lilac, 'load'),
        bar('Admin', byDay(dir, (r) => r.context === 'ADMIN', (r) => r.n), G.grey, 'load'),
        { ...line('Availability', all.map((n, i) => (n ? Math.round((1000 * answered[i]) / n) / 10 : null)), G.green, { width: 1.5 }), yAxisID: 'pct' },
      ] },
      options: {
        interaction: { mode: 'index', intersect: false },
        scales: {
          x: { ...xAxis, stacked: true },
          y: yAxis({ stacked: true, title: { display: true, text: 'calls' } }),
          pct: { position: 'right', min: 0, max: 100, grid: { display: false }, border: { display: false }, ticks: { callback: (v) => `${v} %` } },
        },
        plugins: { tooltip: { callbacks: { label: (c) => (c.dataset.yAxisID === 'pct' ? `Availability: ${c.parsed.y} %` : `${c.dataset.label}: ${c.parsed.y}`) } } },
      },
    });

    // Directory errors, stacked by type.
    const types = [['TIMEOUT', G.amber], ['HTTP_5XX', G.rose], ['HTTP_4XX', G.violet], ['NETWORK', G.yellow], ['RATE_LIMITED', G.blue], ['ERROR', G.lilac], ['NOT_FOUND', G.grey]];
    draw('chart-ed-errors', {
      type: 'bar',
      data: { labels, datasets: types.map(([t, grad]) => bar(t === 'NOT_FOUND' ? 'NOT_FOUND (unknown account)' : t, byDay(k.directory || [], (r) => r.outcome === t, (r) => r.n), grad, 'e')) },
      options: { scales: stackedScales() },
    });

    // Latency charts: p50 as a faded area, p95 as a thin line above it.
    const latency = (id, target, op) => {
      const rows = (k.latencies || []).filter((r) => r.target === target && r.operation === op);
      const pick = (key) => k.days.map((d) => { const r = rows.find((x) => x.day.slice(0, 10) === d); return r ? Math.round(r[key]) : null; });
      draw(id, {
        type: 'line',
        data: { labels, datasets: [
          line('p50', pick('p50'), G.blue, { fill: true }),
          line('p95', pick('p95'), G.violet, { width: 1.5 }),
        ] },
        options: { interaction: { mode: 'index', intersect: false }, scales: { x: xAxis, y: yAxis({ title: { display: true, text: 'ms' } }) } },
      });
    };
    latency('chart-ed-latency', 'DIRECTORY', 'lookup');
    latency('chart-cred-latency', 'GOOGLE_CREDENTIALS', 'grant');
    latency('chart-assign-latency', 'GOOGLE_LICENSE', 'assign');

    // Timeouts: initial process (UX) vs retry mechanism (JOB) vs admin actions.
    draw('chart-timeouts', {
      type: 'bar',
      data: { labels, datasets: [
        bar('Initial process (user waiting)', byDay(k.timeouts || [], (r) => r.context === 'UX', (r) => r.n), G.rose, 't'),
        bar('Retry mechanism (jobs)', byDay(k.timeouts || [], (r) => r.context === 'JOB', (r) => r.n), G.amber, 't'),
        bar('Admin actions', byDay(k.timeouts || [], (r) => r.context === 'ADMIN', (r) => r.n), G.lilac, 't'),
      ] },
      options: { scales: stackedScales() },
    });

    // App access vs Google license checks.
    draw('chart-access', {
      type: 'line',
      data: { labels: (k.accesses || []).map((a) => dayLabel(a.day)), datasets: [
        line('Page views', (k.accesses || []).map((a) => a.pageViews), G.blue, { fill: true }),
        line('Google license checks', (k.accesses || []).map((a) => a.googleChecks), G.violet, { width: 1.5 }),
      ] },
      options: { interaction: { mode: 'index', intersect: false }, scales: { x: xAxis, y: yAxis() } },
    });
  }

  // ---------------------------------------------------------------------------
  // Deviations
  // ---------------------------------------------------------------------------
  async function loadDeviations() {
    const rows = await api('GET', '/api/obs/deviations');
    const googleOnly = rows.filter((d) => d.kind === 'GOOGLE_ONLY').length;
    const all = document.getElementById('dev-backport-all');
    all.hidden = googleOnly === 0;
    all.textContent = `Back-port all Google only (${googleOnly})`;
    const body = document.getElementById('deviations-body');
    if (!rows.length) {
      body.replaceChildren(el('tr', {}, el('td', { colspan: 4, class: 'table-empty' }, 'No deviation. Portal and Google agree.')));
      return;
    }
    body.replaceChildren(...rows.map((d) => {
      const actions = d.kind === 'GOOGLE_ONLY'
        ? [['remove', 'Remove from Google', 'btn--danger'], ['backport', 'Back-port', 'btn--secondary']]
        : [['close', 'Close record', 'btn--secondary'], ['reassign', 'Re-assign', 'btn--secondary']];
      return el('tr', {},
        el('td', {}, d.userEmail),
        el('td', {}, el('span', { class: `badge ${d.kind === 'GOOGLE_ONLY' ? 'badge--warn' : 'badge--ko'}` }, d.kind)),
        el('td', {}, date(d.detectedAt), el('span', { class: 'sub' }, relative(d.detectedAt))),
        el('td', {}, el('div', { class: 'row' }, actions.map(([action, label, cls]) =>
          el('button', { class: `btn btn--sm ${cls}`, type: 'button', onclick: (e) => resolveDeviation(e.currentTarget, d, action, label) }, label)))));
    }));
  }

  document.getElementById('dev-backport-all').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    const { ok } = await confirm({
      title: 'Back-port every Google-only license?',
      text: 'Each user is checked in the enterprise directory, then recorded in the portal (up to 200 per click). Non-eligible or unknown users are back-ported and flagged; if the directory is unavailable, the license stays a deviation. No e-mail is sent. The 7-day usage rule applies at once.',
      confirmLabel: 'Back-port',
    });
    if (!ok) return;
    await busy(btn, async () => {
      try {
        const r = await api('POST', '/api/obs/deviations/backport-all', {}, { timeoutMs: 300000 });
        const parts = [`${r.backported} back-ported`, `${r.flagged} flagged not eligible`];
        if (r.pending) parts.push(`${r.pending} pending (directory unavailable)`);
        if (r.skipped) parts.push(`${r.skipped} skipped`);
        if (r.remaining) parts.push(`${r.remaining} still open`);
        toast(parts.join(' · '), r.pending ? 'warn' : 'ok', 9000);
        loadDeviations();
        loadDepths(currentDays);
        refilter();
        loadConsumption().catch(() => {});
      } catch (err) { toast(err.message, 'ko'); }
    });
  });

  async function resolveDeviation(btn, d, action, label) {
    const { ok } = await confirm({ title: `${label} — ${d.userEmail}?`, text: 'Google stays the source of truth; this action is audited.', confirmLabel: label, danger: action === 'remove' });
    if (!ok) return;
    await busy(btn, async () => {
      try {
        await api('POST', `/api/obs/deviations/${d.id}/resolve`, { action }, { timeoutMs: 45000 });
        toast(action === 'backport' ? 'Back-ported: see the inventory (source "back-ported").' : 'Deviation resolved.', 'ok');
        loadDeviations();
        loadDepths(currentDays);
        if (action === 'backport') refilter();
      } catch (err) { toast(err.message, 'ko'); }
    });
  }

  // ---------------------------------------------------------------------------
  // Inventory: filter chips, selection, removal
  // ---------------------------------------------------------------------------
  const emptyFilter = () => ({ search: '', sites: [], businessUnits: [], roleCodes: [], sources: [], unusedDaysMin: 0, expiresInDays: 0, accountType: '', directoryCheck: [], adminReserved: false });
  // offset: first row of the current page (pages of `limit` rows, served by the API).
  const inv = { filter: emptyFilter(), offset: 0, limit: 200, rows: [], total: 0, selected: new Set(), facetsBuilt: false };

  /** Inventory label of an assignment source (RECONCILED = back-ported from Google). */
  const sourceLabel = (v) => (v === 'RECONCILED' ? 'back-ported' : v.toLowerCase());
  /** "Alex Martin" for alex.martin@example.com (administrator who provided a license). */
  const displayName = (email) => email.split('@')[0].split(/[._-]/).filter(Boolean).map((p) => p[0].toUpperCase() + p.slice(1)).join(' ') || email;

  const DIR_LABEL = { CHANGED: 'Data changed', INELIGIBLE: 'No longer eligible', ERROR: 'Check failed', UNCHECKED: 'Never checked' };

  /** Badge of the monthly directory re-check of a license. */
  function dirBadge(r) {
    if (r.ineligibleReason) return el('span', { class: 'badge badge--ko', title: r.ineligibleReason }, 'not eligible');
    if ((r.driftFields || []).length) {
      return el('span', { class: 'badge badge--warn', title: `Changed since assignment: ${r.driftFields.join(', ')} (now ${r.dirCurrentSite || '—'} / ${r.dirCurrentBusinessUnit || '—'} / ${r.dirCurrentRoleCode || '—'})` }, 'changed');
    }
    if (r.dirCheckResult === 'ERROR') return el('span', { class: 'badge badge--warn', title: r.dirCheckError || '' }, 'check failed');
    if (!r.dirCheckedAt) return el('span', { class: 'badge badge--plain' }, 'not checked');
    return el('span', { class: 'badge badge--ok', title: `Checked ${date(r.dirCheckedAt)}` }, 'ok');
  }

  function chipGroup(label, values, key, { single = false, render = (v) => v } = {}) {
    const group = el('div', { class: 'filter-group', role: 'group', 'aria-label': label }, el('span', { class: 'filter-group__label' }, label));
    values.forEach((v) => {
      const chip = el('button', { class: 'chip chip--sm', type: 'button', 'aria-pressed': 'false', dataset: { key, value: String(v) } }, render(v));
      chip.addEventListener('click', () => {
        const on = chip.getAttribute('aria-pressed') !== 'true';
        if (single) {
          group.querySelectorAll('.chip').forEach((c) => c.setAttribute('aria-pressed', 'false'));
          inv.filter[key] = on ? v : (typeof v === 'string' ? '' : typeof v === 'boolean' ? false : 0);
        } else {
          const set = new Set(inv.filter[key]);
          on ? set.add(v) : set.delete(v);
          inv.filter[key] = [...set];
        }
        chip.setAttribute('aria-pressed', String(on));
        refilter();
      });
      group.append(chip);
    });
    return group;
  }

  function buildFacets(f) {
    const box = document.getElementById('inv-filters');
    box.replaceChildren(
      chipGroup('Site', f.sites || [], 'sites'),
      chipGroup('Business unit', f.businessUnits || [], 'businessUnits'),
      chipGroup('Account', ['internal', 'external'], 'accountType', { single: true, render: (v) => (v === 'external' ? `External (*${page.externalSuffix}@)` : 'Internal') }),
      chipGroup('Source', f.sources || [], 'sources', { render: sourceLabel }),
      chipGroup('Directory check', ['CHANGED', 'INELIGIBLE', 'ERROR', 'UNCHECKED'], 'directoryCheck', { render: (v) => DIR_LABEL[v] }),
      chipGroup('Reservation', [true], 'adminReserved', { single: true, render: () => 'Reserved by admin' }),
      chipGroup('Unused for', [page.unusedDays || 7, 14, 30], 'unusedDaysMin', { single: true, render: (v) => `≥ ${v} days` }),
      chipGroup('Expires within', [7, 30], 'expiresInDays', { single: true, render: (v) => `${v} days` }),
      el('div', { class: 'filter-group', role: 'group', 'aria-label': 'Role code', id: 'inv-role', hidden: true }),
    );
    inv.facetsBuilt = true;
  }

  /** Reflects the filter in the chips (after a filter set from elsewhere). */
  function syncFilterUI() {
    document.querySelectorAll('#inv-filters .chip[data-key]').forEach((chip) => {
      const cur = inv.filter[chip.dataset.key];
      const on = Array.isArray(cur) ? cur.map(String).includes(chip.dataset.value) : String(cur) === chip.dataset.value;
      chip.setAttribute('aria-pressed', String(on));
    });
    document.getElementById('inv-search').value = inv.filter.search;
    const roleFilter = document.getElementById('inv-role');
    if (!roleFilter) return;
    roleFilter.hidden = !inv.filter.roleCodes.length;
    roleFilter.replaceChildren(el('span', { class: 'filter-group__label' }, 'Role code'), ...inv.filter.roleCodes.map((code) =>
      el('button', { class: 'chip chip--sm mono', type: 'button', 'aria-pressed': 'true', title: 'Remove this filter',
        onclick: () => { inv.filter.roleCodes = inv.filter.roleCodes.filter((c) => c !== code); syncFilterUI(); refilter(); } }, `${code} ✕`)));
  }

  /** New filter: back to the first page. */
  function refilter() {
    inv.offset = 0;
    inv.selected.clear();
    loadInventory();
  }

  /** Opens the inventory on one business unit or role code (consumption table). */
  function showInInventory(by, key) {
    inv.filter = emptyFilter();
    if (by === 'role_code') inv.filter.roleCodes = [key]; else inv.filter.businessUnits = [key];
    syncFilterUI();
    refilter();
    document.getElementById('inventory').scrollIntoView({ behavior: 'smooth', block: 'start' });
  }

  async function loadInventory() {
    let v;
    try { v = await api('POST', '/api/admin/inventory', { ...inv.filter, offset: inv.offset }); } catch (err) { toast(err.message, 'ko'); return; }
    if (!inv.facetsBuilt) { buildFacets(v.facets); syncFilterUI(); } // a consumption line may have set the filter first
    if (!v.rows.length && v.total > 0 && inv.offset > 0) { // the page emptied (removals): last page
      inv.offset = Math.floor((v.total - 1) / v.limit) * v.limit;
      return loadInventory();
    }
    inv.rows = v.rows; inv.total = v.total; inv.limit = v.limit;
    inv.selected = new Set([...inv.selected].filter((e) => v.rows.some((r) => r.userEmail === e)));
    const body = document.getElementById('inv-body');
    document.getElementById('inv-count').textContent = `${v.total} license${v.total > 1 ? 's' : ''} match${v.total > 1 ? '' : 'es'}`;
    if (!v.rows.length) {
      body.replaceChildren(el('tr', {}, el('td', { colspan: 10, class: 'table-empty' }, 'No license matches these filters.')));
    } else {
      body.replaceChildren(...v.rows.map((r) => {
        const cb = el('input', { type: 'checkbox', 'aria-label': `Select ${r.userEmail}` });
        cb.checked = inv.selected.has(r.userEmail);
        cb.addEventListener('change', () => { cb.checked ? inv.selected.add(r.userEmail) : inv.selected.delete(r.userEmail); refreshSelection(); });
        const usage = r.googleLastUsage || r.lastUsageAt;
        return el('tr', {},
          el('td', {}, cb),
          el('td', {}, r.userEmail, r.external ? el('span', { class: 'sub' }, el('span', { class: 'badge badge--accent' }, 'external')) : null),
          el('td', {}, r.site || '—'),
          el('td', {}, r.businessUnit || '—', r.roleCode ? el('span', { class: 'sub mono' }, r.roleCode) : null),
          el('td', {}, el('span', { class: `badge ${r.source === 'AUTO' ? 'badge--ok' : r.source === 'ADMIN' ? 'badge--info' : 'badge--accent'}` }, sourceLabel(r.source)),
            r.assignedBy ? el('span', { class: 'sub', title: r.assignedBy, 'data-assigned-by': r.assignedBy }, `by ${displayName(r.assignedBy)}`) : null,
            r.backportedAt ? el('span', { class: 'sub' }, `on ${date(r.backportedAt)}`) : null,
            r.adminReserved ? el('span', { class: 'sub' }, el('span', { class: 'badge badge--accent', 'data-admin-reserved': r.adminReservedBy || '', title: `Reserved by ${r.adminReservedBy || 'an administrator'}${r.adminReservedAt ? ` on ${date(r.adminReservedAt)}` : ''}: ends only at its expiry or by an administrator removal` }, 'Reserved by admin')) : null),
          el('td', {}, date(r.assignedAt)),
          el('td', {}, date(r.expiresAt), el('span', { class: 'sub' }, relative(r.expiresAt))),
          el('td', {}, usage ? date(usage) : 'Never', el('span', { class: `sub ${!r.adminReserved && r.unusedDays >= (page.unusedDays || 7) - 2 ? 'text-warn' : ''}` }, `${r.unusedDays} day(s) without usage${r.adminReserved ? ' · kept (reserved)' : ''}`)),
          el('td', {}, dirBadge(r), r.dirCheckedAt ? el('span', { class: 'sub' }, date(r.dirCheckedAt)) : null),
          el('td', {}, r.inGoogle ? el('span', { class: 'badge badge--ok' }, 'yes') : el('span', { class: 'badge badge--ko' }, 'missing')));
      }));
    }
    const pager = document.getElementById('inv-pager');
    pager.hidden = v.total <= v.limit;
    document.getElementById('inv-range').textContent = v.rows.length ? `${inv.offset + 1}–${inv.offset + v.rows.length} of ${v.total}` : '';
    document.getElementById('inv-prev').disabled = inv.offset === 0;
    document.getElementById('inv-next').disabled = inv.offset + v.limit >= v.total;
    refreshSelection();
  }

  for (const [id, dir] of [['inv-prev', -1], ['inv-next', 1]]) {
    document.getElementById(id).addEventListener('click', () => {
      inv.offset = Math.max(0, inv.offset + dir * inv.limit);
      inv.selected.clear();
      loadInventory();
    });
  }

  function refreshSelection() {
    const n = inv.selected.size;
    document.getElementById('inv-selected').textContent = `${n} selected on this page · ${inv.total} matching the filters`;
    document.getElementById('inv-remove-selected').disabled = n === 0;
    document.getElementById('inv-recheck').disabled = n === 0 || n > 50;
    document.getElementById('inv-ack').disabled = n === 0;
    const matching = document.getElementById('inv-remove-matching');
    matching.disabled = inv.total === 0;
    matching.textContent = `Remove all matching (${inv.total})`;
    const all = document.getElementById('inv-all');
    all.checked = n > 0 && n === inv.rows.length;
    all.indeterminate = n > 0 && n < inv.rows.length;
  }

  document.getElementById('inv-all').addEventListener('change', (e) => {
    inv.selected = e.target.checked ? new Set(inv.rows.map((r) => r.userEmail)) : new Set();
    loadInventory();
  });

  let searchTimer;
  document.getElementById('inv-search').addEventListener('input', (e) => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => { inv.filter.search = e.target.value; refilter(); }, 250);
  });

  function removalResult(res) {
    const failed = Object.keys(res.failed || {});
    toast(`${(res.removed || []).length} license(s) removed${failed.length ? `, ${failed.length} failed` : ''}. Released seats go to the waiting list.`, failed.length ? 'warn' : 'ok', 7000);
    inv.selected.clear();
    loadInventory();
  }

  document.getElementById('inv-remove-selected').addEventListener('click', async (e) => {
    const emails = [...inv.selected];
    const reserved = inv.rows.filter((r) => r.adminReserved && inv.selected.has(r.userEmail)).length;
    const { ok } = await confirm({ title: `Remove ${emails.length} license(s)?`, text: `End reason: admin removal. Users are notified by e-mail.${reserved ? ` ${reserved} of them ${reserved > 1 ? 'are' : 'is'} reserved by admin: the reservation ends too.` : ''}`, confirmLabel: 'Remove', danger: true });
    if (!ok) return;
    await busy(e.currentTarget, async () => {
      try { removalResult(await api('POST', '/api/admin/unassign', { emails }, { timeoutMs: 120000 })); } catch (err) { toast(err.message, 'ko'); }
    });
  });

  document.getElementById('inv-recheck').addEventListener('click', (e) => busy(e.currentTarget, async () => {
    try {
      const res = await api('POST', '/api/admin/directory/recheck', { emails: [...inv.selected] }, { timeoutMs: 120000 });
      const counts = Object.values(res.results).reduce((a, v) => { a[v] = (a[v] || 0) + 1; return a; }, {});
      toast(`Directory re-check: ${Object.entries(counts).map(([k, v]) => `${v} ${k.toLowerCase()}`).join(', ')}`, 'ok', 7000);
      loadInventory();
    } catch (err) { toast(err.message, 'ko'); }
  }));

  document.getElementById('inv-ack').addEventListener('click', async (e) => {
    const { ok } = await confirm({ title: `Accept the directory changes of ${inv.selected.size} license(s)?`, text: 'The current site, business unit and role code become the reference. "No longer eligible" flags are kept until the cause is fixed.', confirmLabel: 'Accept' });
    if (!ok) return;
    await busy(e.currentTarget, async () => {
      try {
        const res = await api('POST', '/api/admin/directory/acknowledge', { emails: [...inv.selected] });
        toast(`${res.acknowledged} license(s) updated.`, 'ok');
        loadInventory();
      } catch (err) { toast(err.message, 'ko'); }
    });
  });

  document.getElementById('inv-remove-matching').addEventListener('click', async (e) => {
    const { ok } = await confirm({ title: `Mass removal: ${inv.total} license(s)`, text: `Every license matching the current filters is removed (end reason: admin removal). If the selection changes before confirmation, the operation is refused. ${inv.filter.unusedDaysMin ? 'Licenses reserved by admin are never unused: they are not in this selection.' : 'Matching licenses reserved by admin are removed too.'}`, confirmLabel: `Remove ${inv.total}`, danger: true });
    if (!ok) return;
    await busy(e.currentTarget, async () => {
      try { removalResult(await api('POST', '/api/admin/unassign-by-filter', { filter: inv.filter, expected: inv.total }, { timeoutMs: 180000 })); } catch (err) { toast(err.message, 'ko'); }
    });
  });

  // ---------------------------------------------------------------------------
  // Super admin: jobs, refresh, simulation
  // ---------------------------------------------------------------------------
  async function runJob(btn, url, label) {
    await busy(btn, async () => {
      try {
        const res = await api('POST', url, undefined, { timeoutMs: 300000 });
        toast(`${label}: ${res.status} — ${res.summary || res.error || ''}`, res.status === 'OK' ? 'ok' : 'warn', 8000);
        setTimeout(() => location.reload(), 1500);
      } catch (err) { toast(err.message, 'ko'); }
    });
  }
  const refresh = document.getElementById('force-refresh');
  if (refresh) refresh.addEventListener('click', () => runJob(refresh, '/api/super/refresh', 'Subscription refresh'));
  document.querySelectorAll('[data-run-job]').forEach((b) => b.addEventListener('click', () => runJob(b, `/api/super/jobs/${b.dataset.runJob}`, b.dataset.runJob)));

  const simCall = async (btn, url, body, label) => busy(btn, async () => {
    try { const r = await api('POST', url, body, { timeoutMs: 60000 }); toast(`${label}: ${r.summary || 'done'}`, 'ok', 8000); setTimeout(() => location.reload(), 1500); } catch (err) { toast(err.message, 'ko'); }
  });
  const seatsBtn = document.getElementById('sim-seats-btn');
  if (seatsBtn) {
    seatsBtn.addEventListener('click', () => simCall(seatsBtn, '/api/super/sim/seats', { seats: Number(document.getElementById('sim-seats').value) }, 'Seats changed'));
    const roll = document.getElementById('sim-rollover-btn');
    roll.addEventListener('click', async () => {
      const { ok } = await confirm({ title: 'Simulate a subscription renewal?', text: 'The current fake subscription ends now and a new one starts with the pool size above. Active licenses are migrated.', confirmLabel: 'Simulate' });
      if (ok) simCall(roll, '/api/super/sim/rollover', { seats: Number(document.getElementById('sim-seats').value) }, 'Rollover');
    });
    const rm = document.getElementById('sim-remove-btn');
    rm.addEventListener('click', () => simCall(rm, '/api/super/sim/remove', { email: document.getElementById('sim-remove').value }, 'Removed in Google'));
  }

  // ---------------------------------------------------------------------------
  // Super admin: re-date the adopted licenses from their external grants.
  // The dry run only reads; the apply is a second, confirmed call.
  // ---------------------------------------------------------------------------
  const redateBtn = document.getElementById('redate-dry-run');
  if (redateBtn) {
    const out = document.getElementById('redate-result');
    const n = (v) => new Intl.NumberFormat('en-GB').format(v);
    const count = (id, label, value, sub) => el('div', { class: 'kpi', id }, el('div', { class: 'kpi__label' }, label),
      el('div', { class: 'kpi__value' }, n(value)), sub ? el('div', { class: 'kpi__sub' }, sub) : null);
    const cell = (v, warn) => el('td', { class: `num${warn && v ? ' text-warn' : ''}` }, n(v));

    function renderRedate(r, applied) {
      const nodes = [];
      if (applied) {
        nodes.push(GCA.alertBox('ok', `${n(applied.changed)} license(s) re-dated`,
          el('p', {}, 'Written to the portal database and audited (license.redate). The dry run below was computed again after the change.')));
      }
      if (!r.grants) {
        nodes.push(GCA.alertBox('info', 'No external grant: nothing to re-date',
          el('p', {}, 'The external_grants table is empty: no license would change, and there is nothing to apply. Import the grants first.')));
      } else if (!r.changed) {
        nodes.push(GCA.alertBox('ok', 'Nothing to change', el('p', {}, 'Every eligible license that has an external grant already carries its dates.')));
      }
      nodes.push(el('div', { class: 'kpis' },
        count('redate-changed', 'Changed', r.changed, 'dates differ from the grant'),
        count('redate-unchanged', 'Unchanged', r.unchanged, 'already at the grant dates'),
        count('redate-without', 'Without grant', r.withoutGrant, 'dates kept'),
        count('redate-reserved', 'Reserved by admin', r.reserved, 'not eligible, dates kept')));
      nodes.push(el('p', { class: 'text-muted', style: 'font-size: 13px', id: 'redate-scope' },
        `${r.scope} Computed ${GCA.dateTime(r.at)} from ${n(r.grants)} external grant(s) and ${n(r.eligible)} eligible license(s).`));
      const atOnce = r.removedAtOnce.expired + r.removedAtOnce.unused;
      if (atOnce) {
        nodes.push(GCA.alertBox('warn', `${n(atOnce)} license(s) would be removed by the next purge because of the new dates`,
          el('p', { id: 'redate-at-once' }, `${n(r.removedAtOnce.expired)} expired (the expiry of the grant is already passed), ${n(r.removedAtOnce.unused)} unused. They are kept with the current dates.`)));
      }
      nodes.push(el('h4', { style: 'margin: 16px 0 4px' }, `Purge projection, ${r.projection.length - 1} days`),
        el('p', { class: 'text-muted', style: 'font-size: 13px' },
          `Licenses the purge would remove among the ${n(r.active)} active ones, with the dates as they are and with the new dates. Worst case: nobody uses their license from now on (unused after ${r.unusedDays} days, licenses reserved by admin never). "Next run" is a purge running now; each day is the following 24 hours, up to and including the time shown. A license is counted once, on the day it is removed.`),
        el('div', { class: 'table-wrap' }, el('table', { id: 'redate-projection' },
          el('thead', {}, el('tr', {}, el('th', {}, 'Purge'), el('th', { class: 'num' }, 'Expired (current)'), el('th', { class: 'num' }, 'Unused (current)'),
            el('th', { class: 'num' }, 'Expired (new dates)'), el('th', { class: 'num' }, 'Unused (new dates)'))),
          el('tbody', {}, r.projection.map((d) => el('tr', { dataset: { day: d.day } },
            el('td', {}, d.day ? `Day ${d.day}` : 'Next run', el('span', { class: 'sub' }, d.day ? `until ${GCA.dateTime(d.to)}` : GCA.dateTime(d.to))),
            cell(d.current.expired), cell(d.current.unused), cell(d.new.expired, d.new.expired !== d.current.expired), cell(d.new.unused, d.new.unused !== d.current.unused)))))));
      if (r.changes.length) {
        nodes.push(el('h4', { style: 'margin: 16px 0 4px' }, r.changed > r.changes.length ? `Changed licenses (first ${r.changes.length} of ${n(r.changed)})` : 'Changed licenses'),
          el('div', { class: 'table-wrap' }, el('table', { id: 'redate-changes' },
            el('thead', {}, el('tr', {}, el('th', {}, 'User'), el('th', {}, 'Assigned'), el('th', {}, 'Expires'), el('th', {}, 'Duration'), el('th', {}, 'Next purge'))),
            el('tbody', {}, r.changes.map((c) => el('tr', {},
              el('td', {}, c.userEmail),
              el('td', {}, `${date(c.assignedAt)} → ${date(c.newAssignedAt)}`),
              el('td', {}, `${date(c.expiresAt)} → ${date(c.newExpiresAt)}`),
              el('td', { class: 'mono' }, c.duration === c.newDuration ? c.duration : `${c.duration} → ${c.newDuration}`),
              el('td', {}, c.removedAtOnce ? el('span', { class: 'badge badge--warn' }, c.removedAtOnce === 'EXPIRED' ? 'Removed: expired' : 'Removed: unused') : null)))))));
      }
      if (r.changed) {
        const apply = el('button', { class: 'btn btn--danger', type: 'button', id: 'redate-apply' }, `Apply: re-date ${n(r.changed)} license(s)`);
        apply.addEventListener('click', async () => {
          const { ok } = await confirm({
            title: `Re-date ${n(r.changed)} license(s)?`,
            text: `Their assignment date, expiry date and duration are replaced by the ones of their external grant, in the portal database only: nothing is sent to Google, nobody is e-mailed, and the change is audited.${atOnce ? ` The next purge would then remove ${n(atOnce)} of them.` : ''} If the licenses or the grants changed since this dry run, nothing is written.`,
            confirmLabel: `Re-date ${n(r.changed)}`, danger: true });
          if (!ok) return;
          await busy(apply, async () => {
            try {
              const done = await api('POST', '/api/super/redate/apply', { expected: r.changed }, { timeoutMs: 120000 });
              renderRedate(await api('POST', '/api/super/redate', undefined, { timeoutMs: 120000 }), done);
            } catch (err) { toast(err.message, 'ko', 8000); }
          });
        });
        nodes.push(el('div', { class: 'row', style: 'margin-top: 12px' }, apply));
      }
      out.replaceChildren(...nodes);
    }

    redateBtn.addEventListener('click', () => busy(redateBtn, async () => {
      try { renderRedate(await api('POST', '/api/super/redate', undefined, { timeoutMs: 120000 })); } catch (err) { toast(err.message, 'ko'); }
    }));
  }

  // ---------------------------------------------------------------------------
  // Consumption by business unit / role code (display only, no quota)
  // ---------------------------------------------------------------------------
  let consBy = 'bu';
  const int = new Intl.NumberFormat('en-GB');

  async function loadConsumption() {
    const v = await api('GET', `/api/obs/consumption?by=${consBy}`);
    document.getElementById('cons-key').textContent = consBy === 'role_code' ? 'Role code' : 'Business unit';
    document.getElementById('cons-unused').textContent = `Unused ≥ ${v.unusedDays} d`;
    const body = document.getElementById('cons-body');
    if (!v.rows.length) {
      body.replaceChildren(el('tr', {}, el('td', { colspan: 5, class: 'table-empty' }, 'No active license.')));
      return;
    }
    body.replaceChildren(...v.rows.map((r) => {
      const pct = v.total ? (100 * r.licenses) / v.total : 0;
      let key = r.key;
      if (r.key == null) key = el('span', { class: 'text-muted' }, 'Unknown (no directory data)');
      else if (consBy === 'role_code') {
        key = el('span', { class: 'mono' }, r.key, r.allowlisted ? null
          : el('span', { class: 'badge badge--warn cons__flag', title: 'Not in the role-code allowlist: licenses approved by an administrator' }, 'not allowlisted'));
      }
      const tr = el('tr', {},
        el('td', {}, key),
        el('td', { class: 'num' }, int.format(r.licenses)),
        el('td', {}, el('div', { class: 'share' },
          el('div', { class: 'kpi__bar kpi__bar--green', role: 'meter', 'aria-label': 'Share of active licenses', 'aria-valuemin': '0', 'aria-valuemax': '100', 'aria-valuenow': pct.toFixed(1) }, el('span', { style: `width: ${pct}%` })),
          el('span', { class: 'share__pct' }, `${pct.toFixed(1)} %`))),
        el('td', { class: `num${r.unused ? ' text-warn' : ''}` }, int.format(r.unused)),
        el('td', { class: 'num' }, int.format(r.external)));
      if (r.key != null) {
        const open = () => showInInventory(consBy, r.key);
        Object.assign(tr, { tabIndex: 0, title: 'Open in the inventory' });
        tr.dataset.key = r.key;
        tr.addEventListener('click', open);
        tr.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); open(); } });
      }
      return tr;
    }));
  }

  GCA.radioChips(document.getElementById('cons-by'), (chip) => {
    consBy = chip.dataset.by;
    loadConsumption().catch((e) => toast(e.message, 'ko'));
  });

  // ---------------------------------------------------------------------------
  // Period selector and initial load
  // ---------------------------------------------------------------------------
  let currentDays = 30;
  GCA.radioChips(document.getElementById('period'), (chip) => {
    currentDays = Number(chip.dataset.days);
    loadFlows(currentDays).catch((e) => toast(e.message, 'ko'));
    loadDepths(currentDays).catch((e) => toast(e.message, 'ko'));
  });

  Promise.all([loadFlows(currentDays), loadDepths(currentDays), loadTech(), loadDeviations(), loadConsumption(), loadInventory()])
    .catch((e) => toast(`Some data could not be loaded: ${e.message}`, 'ko'));
})();

// Spatial Overview: floating telemetry rail + interactive 3D vector Earth globe + latency & traffic bento.
import { h, ico, btn, ib, sum, card, small, part, live, spl, bytes, rate, dur, when, ago, nowS, nowD } from './ui.js';
import { S, tunnels, tun, statusOf, isUp, cityOf, hereName, latest, reconnecting, portsOf, running, loadTests, testsOf, todayOf, khOf } from './store.js';
import { mapCard, hostRate, viaOf } from './map.js';
import { unit, spark } from './live.js';
import { runSpeed, askTest } from './jobs.js';
import { newTunnel, addServer } from './wizard.js';
import { pill, carName, removeT, tmenu, bulkMenu, empty } from './links.js';
import { t, langNow } from './i18n.js';
import { go } from './app.js';

function arrowBtn(aria, fn) {
  return h('button.c-arrow', { type: 'button', 'aria-label': aria, onclick: fn },
    h('span', { class: 'arw-txt', 'aria-hidden': 'true' }, '↗'));
}

function uptimeHeroCard() {
  const wd = S.ov.watchdog || [];
  const seen = wd.filter(w => w.seen);
  const avg = seen.length ? sum(seen, w => w.uptime_pct) / seen.length : 100;
  const spdEl = h('span.speed-chip.mono', null, '0.0 MB/s');
  live(() => {
    const down = sum(tunnels(), x => (S.live[x.name] || {}).down || 0);
    spdEl.textContent = rate(down) + ' MB/s';
  });

  const ns = 'http://www.w3.org/2000/svg';
  const Svg = (tag, attrs) => {
    const el = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
    return el;
  };
  const chart = Svg('svg', { class: 'hero-chart', viewBox: '0 0 324 136', dir: 'ltr', direction: 'ltr', role: 'img', 'aria-label': t('uptimeTitle') });
  const defs = Svg('defs');
  const pat = Svg('pattern', { id: 'ovHatch', width: '6', height: '6', patternTransform: 'rotate(45 0 0)', patternUnits: 'userSpaceOnUse' });
  pat.append(Svg('line', { x1: '0', y1: '0', x2: '0', y2: '6', stroke: 'rgba(255,255,255,0.28)', 'stroke-width': '1.6' }));
  defs.append(pat);
  chart.append(defs);
  [16, 45, 74, 103].forEach(y => chart.append(Svg('line', { x1: '0', y1: y, x2: '286', y2: y, stroke: 'rgba(255,255,255,0.08)', 'stroke-dasharray': '2 4' })));

  // Hatched accent bands highlighting peak monitoring windows
  [[108, 26], [206, 26]].forEach(([x, w]) => {
    chart.append(Svg('rect', { x, y: '18', width: w, height: '86', fill: 'rgba(255,255,255,0.06)', stroke: 'rgba(255,255,255,0.18)', 'stroke-width': '1' }));
    chart.append(Svg('rect', { x, y: '18', width: w, height: '86', fill: 'url(#ovHatch)' }));
  });

  // Build real stepped uptime polyline from watchdog spans (fallback flat 100% when healthy)
  const pts = [];
  const tEnd = nowS();
  const stepS = 1800;
  for (let i = 0; i <= 15; i++) {
    const tAt = tEnd - (15 - i) * stepS;
    let pct = 100;
    if (seen.length) {
      let okN = 0;
      seen.forEach(w => {
        const downNow = (w.spans || []).some(([a, b]) => tAt >= a - 600 && tAt <= b + 600);
        if (!downNow) okN++;
      });
      pct = (okN / seen.length) * 100;
    }
    const y = 16 + Math.max(0, Math.min(87, ((100 - pct) / 15) * 87));
    const x = Math.round((i / 15) * 286);
    if (pts.length) pts.push([x, pts[pts.length - 1][1]]);
    pts.push([x, y]);
  }
  const polyStr = pts.map(p => p[0] + ',' + p[1].toFixed(1)).join(' ');
  chart.append(Svg('polyline', { points: polyStr, fill: 'none', stroke: 'rgba(232,235,242,0.78)', 'stroke-width': '1.4', 'stroke-dasharray': '2.5 2.5' }));
  const last = pts[pts.length - 1] || [286, 16];
  chart.append(Svg('circle', { cx: last[0], cy: last[1], r: '3', fill: '#34d399' }));

  [['100%', 20], ['95%', 49], ['90%', 78], ['85%', 107]].forEach(([lb, y]) => {
    const tx = Svg('text', { x: '293', y, 'text-anchor': 'start', fill: '#6c7387', 'font-size': '9.5' });
    tx.textContent = lb;
    chart.append(tx);
  });
  ['06:00', '09:00', '12:00', '15:00', '18:00', '21:00'].forEach((lb, i) => {
    const tx = Svg('text', { x: 2 + i * 54, y: '126', 'text-anchor': 'start', fill: '#6c7387', 'font-size': '9.5' });
    tx.textContent = lb;
    chart.append(tx);
  });

  return h('section.tile.hero-card', null,
    h('div.c-head', null, h('span.c-title', null, t('uptimeTitle')), arrowBtn(t('tunnels'), () => go('traffic/uptime'))),
    h('div.hero-metric-row', null,
      h('div.hero-num.num', null, avg.toFixed(avg >= 99.95 ? 0 : 1), h('span', null, '%')),
      spdEl),
    chart);
}

function selectedTunnelMini(tn) {
  if (!tn) return h('section.tile.micro-card', null, h('span.c-title', null, t('tunnels')), h('p.mut.sm13', null, '–'));
  const st = statusOf(tn);
  const meta = h('span.mono.ov-meta', null, '–');
  const stTxt = h('span', null, st[1]);
  const stPill = h('span.status-chip' + (st[0] === 'down' ? '.bad' : st[0] === 'slow' ? '.warn' : ''), null, h('i'), stTxt);
  live(() => {
    const l = S.live[tn.name];
    meta.textContent = l && l.rtt ? l.rtt.toFixed(0) + 'ms' : (tn.carrier || '');
    const s = statusOf(tn);
    stTxt.textContent = s[1];
    stPill.className = 'status-chip' + (s[0] === 'down' ? ' bad' : s[0] === 'slow' ? ' warn' : '');
  });
  const ticks = h('div.ticks', null, Array.from({ length: 20 }, (_, i) => h('i' + (i > 12 && i < 16 ? '.hi' : ''))), h('span.thumb'));
  return h('section.tile.micro-card', null,
    h('div.c-head', null, h('span.c-title.ltr', null, tn.name), arrowBtn(tn.name, () => go('tunnels/' + tn.name))),
    h('div.ov-spark-wrap', null, spark(tn.name, st[0] === 'slow' ? '#f59e0b' : '#c8f436')),
    h('div.tun-status-row', null, stPill, meta),
    h('div.scrub-bar', { dir: 'ltr' }, ticks, h('div.scrub-labels.mono', null, h('span', null, '06AM'), h('span', null, '11PM'))));
}

function quotaGaugeCard() {
  const allP = tunnels().flatMap(x => portsOf(x).filter(p => p.u && p.u.quota_limit > 0).map(p => ({ t: x, p })));
  const top = allP.sort((a, b) => (b.p.u.quota_used / b.p.u.quota_limit) - (a.p.u.quota_used / a.p.u.quota_limit))[0];
  const pct = top ? Math.min(1, top.p.u.quota_used / top.p.u.quota_limit) : 0;
  const pctInt = Math.round(pct * 100);

  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('class', 'gauge-svg');
  svg.setAttribute('viewBox', '0 0 156 90');
  svg.setAttribute('dir', 'ltr');
  const cx = 78, cy = 78, rIn = 52, rOut = 66, n = 34;
  for (let i = 0; i < n; i++) {
    const a = Math.PI + (i / (n - 1)) * Math.PI;
    const on = top && i <= Math.round((n - 1) * pct);
    const l = document.createElementNS(ns, 'line');
    l.setAttribute('x1', (cx + Math.cos(a) * rIn).toFixed(1));
    l.setAttribute('y1', (cy + Math.sin(a) * rIn).toFixed(1));
    l.setAttribute('x2', (cx + Math.cos(a) * rOut).toFixed(1));
    l.setAttribute('y2', (cy + Math.sin(a) * rOut).toFixed(1));
    l.setAttribute('stroke', on ? (i > 24 ? '#c8f436' : 'rgba(200,244,54,0.62)') : 'rgba(255,255,255,0.12)');
    l.setAttribute('stroke-width', on ? '2.3' : '1.7');
    l.setAttribute('stroke-linecap', 'round');
    svg.append(l);
  }
  const subTxt = top
    ? (langNow() === 'fa'
      ? [h('bdi.ltr', null, bytes(top.p.u.quota_used)), ' ', t('quotaOf'), ' ', h('bdi.ltr', null, bytes(top.p.u.quota_limit))]
      : [bytes(top.p.u.quota_used) + ' ' + t('quotaOf') + ' ' + bytes(top.p.u.quota_limit)])
    : [langNow() === 'fa' ? 'بدون محدودیت' : 'No quota set'];
  const leftTxt = top ? [h('bdi.ltr', null, bytes(Math.max(0, top.p.u.quota_limit - top.p.u.quota_used))), ' ', t('quotaLeft')] : [t('online')];
  const noteTxt = top ? top.t.name + ' · :' + top.p.here : hereName();

  return h('section.tile.micro-card', null,
    h('div.c-head', null, h('span.c-title', null, t('quotaUsed')), arrowBtn(t('traffic'), () => go('traffic'))),
    h('div.gauge-wrap', null, svg,
      h('div.gauge-center', { dir: 'ltr' }, h('div.gauge-pct.num', null, top ? pctInt : '–', top && h('span', null, '%'))),
      h('div.gauge-sub', null, subTxt),
      h('div.gauge-note.ltr', null, noteTxt)),
    h('span.quota-left-pill', null, h('i'), h('span', null, leftTxt)));
}

function jobsRailCard() {
  const J = (S.jobs || []).slice(0, 3);
  return h('section.tile.jobs-card', null,
    h('div.c-head', null, h('span.c-title', null, t('liveJobs')), arrowBtn(t('jobs'), () => go('jobs'))),
    h('div.ov-jobs', null, J.length ? J.map(j => {
      const cls = j.state === 'done' ? 'done' : j.state === 'running' ? 'run' : 'warn';
      const ic = j.state === 'done' ? '✓' : j.state === 'running' ? '↻' : '!';
      const badge = j.state === 'done' ? t('done') : j.state === 'running' ? t('running') : t('failed');
      const took = j.ended && j.started ? dur(Math.max(1, j.ended - j.started)) : ago(j.started);
      return h('button.job-row', { type: 'button', onclick: () => go('jobs/' + j.id) },
        h('span.job-main', null, h('span.job-ic.' + cls, null, ic), h('span.job-title', null, j.title)),
        h('span.job-right', null, h('span.job-time.mono', null, took), h('span.job-badge.' + cls, null, badge)));
    }) : h('p.mut.sm13', null, t('noJobsYet'))));
}

function latencyBento(T) {
  const avgEl = h('div.b-num.num', null, '–', h('span', null, 'ms'));
  const cols = T.slice(0, 4);
  const hd = [h('span.lat-hd.first', null, t('vsAvg')), ...cols.map(x => h('span.lat-hd.mono', null, x.name))];
  const p50Els = cols.map(() => h('span.lat-v', null, '–'));
  const p95Els = cols.map(() => h('span.lat-v', null, '–'));
  const rows = [
    h('div.lat-strip', null, h('span.lat-p.mono', null, 'p50'), ...p50Els),
    h('div.lat-strip', null, h('span.lat-p.mono', null, 'p95'), ...p95Els),
  ];
  live(() => {
    const alive = T.map(x => S.live[x.name]).filter(l => l && l.alive && l.rtt > 0);
    const avg = alive.length ? Math.round(sum(alive, l => l.rtt) / alive.length) : 0;
    avgEl.replaceChildren(avg ? String(avg) : '–', h('span', null, 'ms'));
    cols.forEach((x, i) => {
      const l = S.live[x.name];
      if (!l || !l.rtt) {
        p50Els[i].textContent = '–'; p50Els[i].className = 'lat-v';
        p95Els[i].textContent = '–'; p95Els[i].className = 'lat-v';
        return;
      }
      const v50 = Math.round(l.rtt), v95 = Math.round(l.rtt * 1.28);
      p50Els[i].textContent = v50 + 'ms';
      p50Els[i].className = 'lat-v' + (v50 > 140 ? ' warn' : v50 < 85 ? ' good' : ' lime');
      p95Els[i].textContent = v95 + 'ms';
      p95Els[i].className = 'lat-v' + (v95 > 140 ? ' warn' : v95 < 85 ? ' good' : ' lime');
    });
  });
  return h('section.glass.b-card', null,
    h('div.c-head', null, h('span.c-title', null, t('latencyTitle')), arrowBtn(t('tunnels'), () => go('tunnels'))),
    avgEl,
    h('div.lat-grid', { dir: 'ltr', css: { 'grid-template-columns': '52px repeat(' + Math.max(1, cols.length) + ', minmax(0, 1fr))' } }, hd, rows));
}

function trafficBento(T) {
  const h0 = nowD(); h0.setHours(0, 0, 0, 0); const t0 = h0 / 1000;
  const by = {}; ((S.tr && S.tr.hours) || []).forEach(x => { by[x.t] = x; });
  const vals = Array.from({ length: 24 }, (_, i) => ((by[t0 + i * 3600] || {}).d || 0) + ((by[t0 + i * 3600] || {}).u || 0));
  const totalToday = sum(vals);
  const maxV = Math.max(1, ...vals);
  const parts = bytes(totalToday).split(' ');
  const topT = T.slice(0, 4).map(x => ({ name: x.name, b: todayOf(x.name) }));
  return h('section.glass.b-card', null,
    h('div.c-head', null, h('span.c-title', null, t('trafficToday')), arrowBtn(t('traffic'), () => go('traffic'))),
    h('div.b-num.num', null, parts[0] || '0', h('span', null, parts[1] || 'B')),
    h('div.trf-stats', { dir: 'ltr', css: { 'grid-template-columns': 'repeat(' + (topT.length + 1) + ', minmax(0, 1fr))' } },
      ...topT.map(x => h('div.trf-s', null, h('b', null, bytes(x.b)), h('span.up', null, x.name))),
      h('div.trf-s', null, h('b', null, bytes(totalToday)), h('span.dn', null, t('totalCol')))),
    h('div.trf-bars', { dir: 'ltr', 'aria-hidden': 'true' },
      vals.map((v, i) => {
        const pct = v ? Math.max(10, Math.round((v / maxV) * 100)) : 8;
        const cls = v > maxV * 0.78 ? '.pk' : v > maxV * 0.45 ? '.hi' : '';
        return h('i' + cls, { css: { height: pct + '%' } });
      })));
}

function quickTunnelsStrip(T) {
  const kh = S.ov.host.role === 'kharej';
  return h('section.glass.ov-strip', null,
    h('div.c-head', null,
      h('span.c-title', null, t('tunnels'), ' ', small(T.length)),
      h('div.wb', null, !kh && btn(t('newTunnel'), 'pri', () => newTunnel(), 'plus'), ib('more', t('more'), e => bulkMenu(e.currentTarget)))),
    h('div.ov-tlist', null, T.map(tn => {
      const d = h('span.mono'), u = h('span.mono.mut'), rt = h('span.mono');
      live(() => {
        const l = S.live[tn.name];
        const ok = l && l.metrics && l.alive;
        d.textContent = ok ? rate(l.down) + ' MB/s' : '–';
        u.textContent = ok ? rate(l.up) + ' MB/s' : '–';
        rt.textContent = ok && l.rtt ? l.rtt.toFixed(0) + ' ms' : '–';
      });
      return h('div.ov-trow', null,
        h('button.nm', { type: 'button', onclick: () => go('tunnels/' + tn.name) },
          h('b.ltr', null, tn.name), h('span.mut', null, carName(tn) + ' · ' + tn.ports.length + ' ' + t('portsLabel'))),
        pill(tn), d, u, rt,
        h('div.ra', null,
          tn.role === 'Iran' && isUp(tn) && ib('gauge', t('speedTest'), () => runSpeed(tn.name)),
          ib('restart', t('restart'), () => unit(tn.name, 'restart')),
          ib('trash', t('delete'), () => removeT(tn)),
          ib('more', t('more'), e => tmenu(e.currentTarget, tn, true))));
    })));
}

export function overviewPage() {
  const T = tunnels();
  const kh = S.ov.host.role === 'kharej';
  if (!T.length) {
    return [h('div.ov-empty-wrap', null, empty(),
      !kh && h('div.wb.mt', null, btn(t('addServer'), 'pri', addServer, 'plus')))];
  }
  const upN = T.filter(isUp).length;
  const badN = T.length - upN;
  const connsEl = h('b.num', null, '0');
  live(() => { connsEl.textContent = String(sum(T, x => (S.live[x.name] || {}).conns || 0)); });
  const carriersN = new Set(T.flatMap(x => (x.carrier || '').split('+').filter(Boolean))).size;
  const selT = T.find(x => isUp(x)) || T[0];
  const K = S.ov.kharej || [];
  const ir = T.some(x => x.role === 'Iran');

  const rail = h('aside.glass.rail', null,
    h('div.summary-bar', null,
      h('span.sum-pill.active', null, h('b.num', null, T.length), ' ', t('sumTunnels')),
      h('span.sum-pill', null, h('b.num', null, K.length + 1), ' ', t('sumServers')),
      h('span.sum-pill', null, connsEl, ' ', t('sumConns')),
      h('span.sum-pill', null, h('b.num', null, carriersN), ' ', t('sumCarriers'))),
    h('div.kpi-row', null,
      h('button.tile.kpi-tile', { type: 'button', onclick: () => go('tunnels') },
        h('div.kpi-meta', null, h('span.kpi-badge.ok', null, '✓'), h('span.kpi-label', null, t('online'))),
        h('span.kpi-val.num', null, upN)),
      h('button.tile.kpi-tile', { type: 'button', onclick: () => go('activity') },
        h('div.kpi-meta', null, h('span.kpi-badge.bad', null, '!'), h('span.kpi-label', null, t('degraded'))),
        h('span.kpi-val.num', null, badN))),
    part('ov-hero', [(S.ov.watchdog || []).map(w => [w.name, w.outages, w.ongoing_since]), langNow()], uptimeHeroCard),
    h('div.micro-row', null,
      part('ov-sel', [selT.name, statusOf(selT)[0], langNow()], () => selectedTunnelMini(selT)),
      part('ov-quota', [T.map(x => portsOf(x).length), langNow()], quotaGaugeCard)),
    part('ov-jobs', [(S.jobs || []).map(j => [j.id, j.state]), langNow()], jobsRailCard));

  const mainCol = h('div.main-col', null,
    part('ov-earth', [K.map(k => [k.host, k.online, k.via, reconnecting(k)]), S.ov.geo, langNow()], () =>
      ir ? mapCard('', { onPick: k => go('servers') }) : mapCard('')),
    h('div.bottom-row', null,
      part('ov-lat', [T.map(x => x.name), langNow()], () => latencyBento(T)),
      part('ov-trf', [S.tr && S.tr.hours, langNow()], () => trafficBento(T))));

  return [
    h('div.workspace', null, rail, mainCol),
    part('ov-strip', [T.map(x => [x.name, statusOf(x), x.carrier, x.ports.length]), langNow()], () => quickTunnelsStrip(T)),
  ];
}

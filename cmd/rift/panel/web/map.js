// Interactive 3D Vector Earth Globe & 2D Map (Natural Earth 110m offline borders)
// with 4-layer living animated tunnel conduits, fanned arcs, and non-overlapping callouts.
import { WORLD_TOPO } from './world-countries.js';
import { h, sum, mb, rate, card, small, live, onLeave, dur } from './ui.js';
import { S, tunnels, isUp, colOf, cityOf, hereName, reconnecting } from './store.js';
import { t, langNow } from './i18n.js';
import { go } from './app.js';

// ISO 3166-1 alpha-2 -> Natural Earth numeric ID for active exit country highlights
const CC_TO_ID = {
  IR: '364', GB: '826', UK: '826', DE: '276', NL: '528', FR: '250', FI: '246', SE: '752',
  TR: '792', US: '840', CA: '124', CH: '756', AT: '040', PL: '616', RO: '642', BG: '100',
  IT: '380', ES: '724', PT: '620', NO: '578', DK: '208', BE: '056', CZ: '203', HU: '348',
  AE: '784', JP: '392', KR: '410', HK: '156', SG: '', RU: '643', UA: '804', GR: '300',
};
const IRAN_LL = [51.389, 35.689];
const ANCHORS = [[8.68, 50.11], [24.94, 60.17], [4.9, 52.37], [2.35, 48.86], [13.4, 52.52], [-0.13, 51.51], [16.37, 48.21], [18.07, 59.33]];

// Decode TopoJSON once at module load (safe in Node if WORLD_TOPO absent)
const COUNTRIES = (() => {
  if (!WORLD_TOPO || !WORLD_TOPO.objects || !WORLD_TOPO.objects.countries) return [];
  const sx = WORLD_TOPO.transform ? WORLD_TOPO.transform.scale[0] : 1;
  const sy = WORLD_TOPO.transform ? WORLD_TOPO.transform.scale[1] : 1;
  const tx = WORLD_TOPO.transform ? WORLD_TOPO.transform.translate[0] : 0;
  const ty = WORLD_TOPO.transform ? WORLD_TOPO.transform.translate[1] : 0;
  const decodedArcs = WORLD_TOPO.arcs.map(arc => {
    let x = 0, y = 0;
    return arc.map(([dx, dy]) => {
      x += dx; y += dy;
      return [x * sx + tx, y * sy + ty];
    });
  });
  function ringDeg(indices) {
    const pts = [];
    for (const idx of indices) {
      const rev = idx < 0;
      const src = decodedArcs[rev ? ~idx : idx];
      const len = src.length;
      for (let i = 0; i < len; i++) {
        if (pts.length && i === 0) continue;
        pts.push(src[rev ? len - 1 - i : i]);
      }
    }
    const out = [];
    for (let i = 0; i < pts.length; i++) {
      const a = pts[i];
      out.push([a[0] * Math.PI / 180, a[1] * Math.PI / 180, a[0], a[1]]);
      const b = pts[(i + 1) % pts.length];
      let dLon = b[0] - a[0];
      if (dLon > 180) dLon -= 360;
      if (dLon < -180) dLon += 360;
      const dLat = b[1] - a[1];
      const span = Math.max(Math.abs(dLon), Math.abs(dLat));
      if (span > 4.5 && Math.abs(b[0] - a[0]) < 170) {
        const n = Math.min(20, Math.ceil(span / 4.5));
        for (let k = 1; k < n; k++) {
          const f = k / n;
          const lo = a[0] + dLon * f;
          const la = a[1] + dLat * f;
          out.push([lo * Math.PI / 180, la * Math.PI / 180, lo, la]);
        }
      }
    }
    return out;
  }
  return WORLD_TOPO.objects.countries.geometries.map(g => {
    const polys = g.type === 'Polygon' ? [g.arcs] : (g.type === 'MultiPolygon' ? g.arcs : []);
    const rings = [];
    for (const poly of polys) if (poly && poly[0]) rings.push(ringDeg(poly[0]));
    return { id: String(g.id || ''), name: (g.properties && g.properties.name) || '', rings };
  });
})();

const IRAN_POLY = COUNTRIES.find(c => c.id === '364');

export function places() {
  const o = S.ov, g = (o.geo || {})[o.host.ip], ir = o.host.role === 'iran' || (!o.host.role && o.tunnels.some(x => x.role === 'Iran'));
  return {
    me: { ll: g ? [g.lon, g.lat] : ir ? IRAN_LL : ANCHORS[0], ir: g ? g.cc === 'IR' : ir, cc: g ? g.cc : (ir ? 'IR' : '') },
    kh: o.kharej.map((k, i) => {
      const q = (o.geo || {})[k.host];
      return { k, ll: q ? [q.lon, q.lat] : ANCHORS[i % ANCHORS.length], cc: q ? q.cc : '' };
    }),
  };
}
export const viaOf = k => tunnels().filter(x => (k.via || []).includes(x.name) && x.name !== k.link);
export const hostRate = k => sum(k.via || [], n => (S.live[n] || {}).down || 0);
export const hostRtt = k => {
  const a = (k.via || []).map(n => S.live[n]).filter(l => l && l.alive && l.rtt);
  return a.length ? sum(a, l => l.rtt) / a.length : 0;
};

// Spherical math helpers
function orth(lon, lat, l0, p0, alt) {
  const cl = Math.cos(lat);
  return [
    cl * Math.sin(lon - l0) * alt,
    (Math.cos(p0) * Math.sin(lat) - Math.sin(p0) * cl * Math.cos(lon - l0)) * alt,
    Math.sin(p0) * Math.sin(lat) + Math.cos(p0) * cl * Math.cos(lon - l0),
  ];
}
function llToVec(lonDeg, latDeg) {
  const lo = lonDeg * Math.PI / 180, la = latDeg * Math.PI / 180;
  return [Math.cos(la) * Math.cos(lo), Math.cos(la) * Math.sin(lo), Math.sin(la)];
}
function vecNorm(v) { const m = Math.hypot(v[0], v[1], v[2]) || 1; return [v[0] / m, v[1] / m, v[2] / m]; }
function vecCross(a, b) { return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]]; }
function slerpBent(a, b, s, bend) {
  const A = llToVec(a[0], a[1]), B = llToVec(b[0], b[1]);
  const dot = Math.max(-1, Math.min(1, A[0] * B[0] + A[1] * B[1] + A[2] * B[2]));
  const d = Math.acos(dot);
  let v;
  if (d < 1e-4) v = A.slice();
  else {
    const k = Math.sin((1 - s) * d) / Math.sin(d), q = Math.sin(s * d) / Math.sin(d);
    v = [A[0] * k + B[0] * q, A[1] * k + B[1] * q, A[2] * k + B[2] * q];
  }
  if (bend) {
    const n = vecNorm(vecCross(A, B));
    const o = Math.sin(Math.PI * s) * bend;
    v = vecNorm([v[0] + n[0] * o, v[1] + n[1] * o, v[2] + n[2] * o]);
  }
  return [Math.atan2(v[1], v[0]), Math.asin(Math.max(-1, Math.min(1, v[2])))];
}

function traceFilledRing(ctx, ring, cx, cy, R, l0, p0) {
  const n = ring.length;
  if (n < 3) return false;
  const proj = new Array(n);
  let anyVis = false, anyHid = false;
  for (let i = 0; i < n; i++) {
    const q = orth(ring[i][0], ring[i][1], l0, p0, 1);
    proj[i] = q;
    if (q[2] >= 0) anyVis = true; else anyHid = true;
  }
  if (!anyVis) return false;
  if (!anyHid) {
    ctx.moveTo(cx + proj[0][0] * R, cy - proj[0][1] * R);
    for (let i = 1; i < n; i++) ctx.lineTo(cx + proj[i][0] * R, cy - proj[i][1] * R);
    ctx.closePath();
    return true;
  }
  const out = [];
  let exitAng = null;
  const pushRimArc = (a0, a1) => {
    let d = a1 - a0;
    while (d > Math.PI) d -= Math.PI * 2;
    while (d < -Math.PI) d += Math.PI * 2;
    const steps = Math.max(1, Math.ceil(Math.abs(d) / 0.14));
    for (let k = 1; k <= steps; k++) {
      const ang = a0 + d * (k / steps);
      out.push([Math.cos(ang), Math.sin(ang)]);
    }
  };
  for (let i = 0; i < n; i++) {
    const a = proj[i], b = proj[(i + 1) % n];
    const aVis = a[2] >= 0, bVis = b[2] >= 0;
    if (aVis) {
      if (exitAng !== null) { pushRimArc(exitAng, Math.atan2(a[1], a[0])); exitAng = null; }
      out.push([a[0], a[1]]);
    }
    if (aVis !== bVis) {
      const f = a[2] / (a[2] - b[2]);
      let rx = a[0] + (b[0] - a[0]) * f, ry = a[1] + (b[1] - a[1]) * f;
      const m = Math.hypot(rx, ry) || 1;
      rx /= m; ry /= m;
      const ang = Math.atan2(ry, rx);
      if (aVis) { out.push([rx, ry]); exitAng = ang; }
      else { if (exitAng !== null) { pushRimArc(exitAng, ang); exitAng = null; } out.push([rx, ry]); }
    }
  }
  if (out.length < 3) return false;
  ctx.moveTo(cx + out[0][0] * R, cy - out[0][1] * R);
  for (let i = 1; i < out.length; i++) ctx.lineTo(cx + out[i][0] * R, cy - out[i][1] * R);
  ctx.closePath();
  return true;
}

function traceBorderRing(ctx, ring, cx, cy, R, l0, p0) {
  const n = ring.length;
  if (n < 2) return;
  let drawing = false;
  for (let i = 0; i < n; i++) {
    const a = orth(ring[i][0], ring[i][1], l0, p0, 1);
    const b = orth(ring[(i + 1) % n][0], ring[(i + 1) % n][1], l0, p0, 1);
    if (a[2] >= 0 && b[2] >= 0) {
      if (!drawing) { ctx.moveTo(cx + a[0] * R, cy - a[1] * R); drawing = true; }
      ctx.lineTo(cx + b[0] * R, cy - b[1] * R);
    } else if (a[2] >= 0 && b[2] < 0) {
      const f = a[2] / (a[2] - b[2]);
      if (!drawing) ctx.moveTo(cx + a[0] * R, cy - a[1] * R);
      ctx.lineTo(cx + (a[0] + (b[0] - a[0]) * f) * R, cy - (a[1] + (b[1] - a[1]) * f) * R);
      drawing = false;
    } else if (a[2] < 0 && b[2] >= 0) {
      const f = a[2] / (a[2] - b[2]);
      ctx.moveTo(cx + (a[0] + (b[0] - a[0]) * f) * R, cy - (a[1] + (b[1] - a[1]) * f) * R);
      ctx.lineTo(cx + b[0] * R, cy - b[1] * R);
      drawing = true;
    } else drawing = false;
  }
}

function strokeVisiblePts(ctx, pts) {
  let started = false;
  ctx.beginPath();
  for (let i = 0; i < pts.length; i++) {
    const [x, y, z] = pts[i];
    if (z < -0.04) { started = false; continue; }
    if (!started) { ctx.moveTo(x, y); started = true; } else ctx.lineTo(x, y);
  }
  ctx.stroke();
}

function drawLivingConduit(ctx, pts, rgb, rateMB, idx, phase, opts = {}) {
  const isWarn = !!opts.warn;
  const isDown = !!opts.down;
  const isSel = !!opts.sel;
  const speed = isDown ? 0.25 : 0.72 + Math.min(2.2, rateMB / 22);
  const breath = 0.5 + 0.5 * Math.sin(phase * 4.5 + idx * 1.3);
  const flicker = isWarn ? (0.72 + 0.28 * Math.sin(phase * 12.0)) : 1.0;

  ctx.save();
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';

  // Breathing neon halo
  ctx.strokeStyle = `rgba(${rgb},${((isSel ? 0.16 : 0.09) + 0.055 * breath) * flicker})`;
  ctx.lineWidth = isSel ? 10 : 7.5;
  strokeVisiblePts(ctx, pts);

  ctx.strokeStyle = `rgba(${rgb},${((isSel ? 0.42 : 0.28) + 0.1 * breath) * flicker})`;
  ctx.lineWidth = isSel ? 3.8 : 2.8;
  strokeVisiblePts(ctx, pts);

  // Flowing forward animated energy dashes
  ctx.setLineDash(isWarn || isDown ? [5, 11] : [9, 9]);
  ctx.lineDashOffset = -(phase * speed * 120);
  ctx.strokeStyle = `rgba(${rgb},${(isSel ? 0.96 : 0.84) * flicker})`;
  ctx.lineWidth = isSel ? 2.1 : 1.6;
  strokeVisiblePts(ctx, pts);

  // Reverse counter-stream micro-dash
  if (opts.reverse && !isDown) {
    ctx.setLineDash([2.5, 21]);
    ctx.lineDashOffset = phase * speed * 85;
    ctx.strokeStyle = `rgba(255,255,255,${0.66 * flicker})`;
    ctx.lineWidth = 1.1;
    strokeVisiblePts(ctx, pts);
  }
  ctx.setLineDash([]);

  // 3 staggered luminous comets with white-hot leading heads
  if (!isDown) {
    const steps = pts.length - 1;
    for (let c = 0; c < 3; c++) {
      const head = (phase * speed * 0.85 + idx * 0.21 + c / 3) % 1;
      for (let j = 15; j >= 0; j--) {
        const s = head - j * 0.0085;
        if (s < 0 || s > 1) continue;
        const [x, y, z] = pts[Math.min(steps, Math.round(s * steps))];
        if (z < -0.02) continue;
        if (j === 0) {
          ctx.fillStyle = `rgba(${rgb},${(0.42 * flicker).toFixed(3)})`;
          ctx.beginPath(); ctx.arc(x, y, isSel ? 7.2 : 5.8, 0, Math.PI * 2); ctx.fill();
          ctx.fillStyle = '#ffffff';
          ctx.beginPath(); ctx.arc(x, y, isSel ? 2.6 : 2.1, 0, Math.PI * 2); ctx.fill();
        } else {
          const al = (1 - j / 16) * flicker;
          ctx.fillStyle = `rgba(${rgb},${(al * 0.9).toFixed(3)})`;
          ctx.beginPath(); ctx.arc(x, y, 0.9 + 1.5 * al, 0, Math.PI * 2); ctx.fill();
        }
      }
    }
  }
  ctx.restore();
}

const ROUTE_PALETTE = [
  ['#34d399', '52,211,153'],
  ['#a78bfa', '167,139,250'],
  ['#38bdf8', '56,189,248'],
  ['#f472b6', '244,114,182'],
];

function drawCountriesSphere(ctx, cx, cy, R, l0, p0, byCountry, light) {
  const ocean = ctx.createRadialGradient(cx - R * 0.28, cy - R * 0.26, R * 0.06, cx, cy, R);
  if (light) {
    ocean.addColorStop(0, '#eef1f8');
    ocean.addColorStop(0.68, '#dfe5f2');
    ocean.addColorStop(1, '#cfd7e8');
  } else {
    ocean.addColorStop(0, '#13172a');
    ocean.addColorStop(0.62, '#0a0c16');
    ocean.addColorStop(1, '#05060b');
  }
  ctx.fillStyle = ocean;
  ctx.beginPath(); ctx.arc(cx, cy, R, 0, Math.PI * 2); ctx.fill();

  ctx.save();
  ctx.beginPath(); ctx.arc(cx, cy, R, 0, Math.PI * 2); ctx.clip();

  // Graticule
  ctx.strokeStyle = light ? 'rgba(30,41,59,0.08)' : 'rgba(200,212,255,0.065)';
  ctx.lineWidth = 0.7;
  for (let lat = -60; lat <= 60; lat += 30) {
    ctx.beginPath(); let s = false;
    for (let lon = -180; lon <= 180; lon += 4) {
      const q = orth(lon * Math.PI / 180, lat * Math.PI / 180, l0, p0, 1);
      if (q[2] < 0) { s = false; continue; }
      if (!s) { ctx.moveTo(cx + q[0] * R, cy - q[1] * R); s = true; } else ctx.lineTo(cx + q[0] * R, cy - q[1] * R);
    }
    ctx.stroke();
  }
  for (let lon = -180; lon < 180; lon += 30) {
    ctx.beginPath(); let s = false;
    for (let lat = -80; lat <= 80; lat += 4) {
      const q = orth(lon * Math.PI / 180, lat * Math.PI / 180, l0, p0, 1);
      if (q[2] < 0) { s = false; continue; }
      if (!s) { ctx.moveTo(cx + q[0] * R, cy - q[1] * R); s = true; } else ctx.lineTo(cx + q[0] * R, cy - q[1] * R);
    }
    ctx.stroke();
  }

  // Base countries
  ctx.beginPath();
  for (const c of COUNTRIES) {
    if (c.id === '364' || byCountry[c.id]) continue;
    for (const r of c.rings) traceFilledRing(ctx, r, cx, cy, R, l0, p0);
  }
  ctx.fillStyle = light ? 'rgba(255,255,255,0.88)' : 'rgba(24,29,44,0.88)';
  ctx.fill();

  // Exit highlights
  for (const c of COUNTRIES) {
    const info = byCountry[c.id];
    if (!info) continue;
    ctx.beginPath();
    for (const r of c.rings) traceFilledRing(ctx, r, cx, cy, R, l0, p0);
    ctx.fillStyle = `rgba(${info.rgb},0.28)`;
    ctx.fill();
  }
  // Iran violet hub highlight
  if (IRAN_POLY) {
    ctx.beginPath();
    for (const r of IRAN_POLY.rings) traceFilledRing(ctx, r, cx, cy, R, l0, p0);
    ctx.fillStyle = light ? 'rgba(124,92,255,0.28)' : 'rgba(139,124,255,0.36)';
    ctx.fill();
  }

  // Crisp white borders (or slate in light mode)
  ctx.beginPath();
  for (const c of COUNTRIES) for (const r of c.rings) traceBorderRing(ctx, r, cx, cy, R, l0, p0);
  ctx.strokeStyle = light ? 'rgba(30,41,59,0.26)' : 'rgba(240,245,255,0.44)';
  ctx.lineWidth = 0.85;
  ctx.lineJoin = 'round';
  ctx.stroke();

  for (const c of COUNTRIES) {
    const info = byCountry[c.id];
    if (!info) continue;
    ctx.beginPath();
    for (const r of c.rings) traceBorderRing(ctx, r, cx, cy, R, l0, p0);
    ctx.strokeStyle = info.hex;
    ctx.lineWidth = 1.45;
    ctx.stroke();
  }
  if (IRAN_POLY) {
    ctx.beginPath();
    for (const r of IRAN_POLY.rings) traceBorderRing(ctx, r, cx, cy, R, l0, p0);
    ctx.strokeStyle = light ? '#6d4aff' : '#d4cbff';
    ctx.lineWidth = 1.55;
    ctx.stroke();
  }
  ctx.restore();

  ctx.strokeStyle = light ? 'rgba(109,74,255,0.35)' : 'rgba(196,181,253,0.36)';
  ctx.lineWidth = 1.15;
  ctx.beginPath(); ctx.arc(cx, cy, R, 0, Math.PI * 2); ctx.stroke();
}

// ==================== Spatial Earth Stage Card (Overview) ====================
export function mapCard(cls, opts = {}) {
  const c = h('canvas', { class: 'earth-cv', dir: 'ltr', role: 'img', 'aria-label': t('earthView') });
  const leaders = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  leaders.setAttribute('class', 'leaders-svg');
  leaders.setAttribute('dir', 'ltr');
  leaders.setAttribute('aria-hidden', 'true');
  const callouts = h('div.callouts-layer');

  let viewMode = 'globe';
  let filterHost = 'all';
  let rotLon = 36, rotLat = 34, zoom = 1.0, drag = null, phase = 0.32;
  let cw = 800, ch = 580;

  const modeLbl = h('span', null, t('earthView'));
  const liveLbl = h('span.stage-live-lbl', null, t('live'));
  const modeBtn = h('button.stage-pill', {
    type: 'button',
    onclick: () => {
      viewMode = viewMode === 'globe' ? 'map' : 'globe';
      modeLbl.textContent = viewMode === 'globe' ? t('earthView') : t('mapView');
      draw();
    }
  }, h('span.stage-globe-ic'), modeLbl, h('span.live-dot'), liveLbl);

  const fltLbl = h('span', null, t('allTunnels'));
  const fltMenu = h('div.filter-menu', { hidden: true });
  const fltBtn = h('button.stage-pill', {
    type: 'button',
    onclick: e => {
      e.stopPropagation();
      buildFilter();
      fltMenu.hidden = !fltMenu.hidden;
    }
  }, fltLbl);
  const closeMenu = () => { fltMenu.hidden = true; };
  document.addEventListener('click', closeMenu);
  onLeave(() => document.removeEventListener('click', closeMenu));

  function buildFilter() {
    const P = places();
    const list = [['all', t('allTunnels')], ...P.kh.map(x => [x.k.host, cityOf(x.k.host) || x.k.host])];
    fltMenu.replaceChildren(...list.map(([v, l]) => h('button' + (filterHost === v ? '.sel' : ''), {
      type: 'button',
      onclick: () => {
        filterHost = v;
        fltLbl.textContent = l;
        fltMenu.hidden = true;
        draw();
      }
    }, l)));
  }

  const zIn = h('button.z-btn', { type: 'button', 'aria-label': 'Zoom in', onclick: () => { zoom = Math.min(1.8, zoom + 0.14); draw(); } }, '+');
  const zReset = h('button.z-btn', { type: 'button', 'aria-label': 'Reset view', onclick: () => { rotLon = 36; rotLat = 34; zoom = 1.0; draw(); } }, '↺');
  const zOut = h('button.z-btn', { type: 'button', 'aria-label': 'Zoom out', onclick: () => { zoom = Math.max(0.75, zoom - 0.14); draw(); } }, '−');

  const stage = h('section.earth-stage' + (cls ? '.' + cls : ''), null,
    h('div.earth-controls-top', null, modeBtn, h('div.filter-wrap', null, fltBtn, fltMenu)),
    c, leaders, callouts,
    h('div.stage-zoom', { dir: 'ltr' }, zIn, zReset, zOut),
    h('div.stage-legend', null, h('div', null, t('legend1')), h('div', null, t('legend2')))
  );

  // Drag & wheel zoom
  c.addEventListener('pointerdown', e => { drag = { x: e.clientX, y: e.clientY, lon: rotLon, lat: rotLat }; c.setPointerCapture(e.pointerId); });
  c.addEventListener('pointermove', e => {
    if (!drag) return;
    rotLon = drag.lon - (e.clientX - drag.x) * 0.24;
    rotLat = Math.max(-25, Math.min(72, drag.lat + (e.clientY - drag.y) * 0.2));
    draw();
  });
  c.addEventListener('pointerup', () => { drag = null; });
  c.addEventListener('wheel', e => {
    e.preventDefault();
    zoom = Math.max(0.75, Math.min(1.8, zoom + (e.deltaY < 0 ? 0.08 : -0.08)));
    draw();
  }, { passive: false });

  const fit = () => {
    const r = stage.getBoundingClientRect();
    if (r.width < 10 || r.height < 10) return;
    const dpr = Math.min(2, devicePixelRatio || 1);
    cw = r.width; ch = r.height;
    c.width = Math.round(cw * dpr);
    c.height = Math.round(ch * dpr);
    c.getContext('2d').setTransform(dpr, 0, 0, dpr, 0, 0);
  };

  function renderCallouts(anchors) {
    const W = 176, H = 48, pad = 14, topSafe = 66, botSafe = 72;
    const boxes = anchors.map(a => {
      let x = Math.max(pad, Math.min(cw - W - pad, a.px + a.dx));
      let y = Math.max(topSafe, Math.min(ch - H - botSafe, a.py + a.dy));
      return { ...a, x, y, w: W, h: H };
    });
    for (let iter = 0; iter < 12; iter++) {
      for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
        const A = boxes[i], B = boxes[j];
        const ox = Math.min(A.x + A.w + 10, B.x + B.w + 10) - Math.max(A.x, B.x);
        const oy = Math.min(A.y + A.h + 8, B.y + B.h + 8) - Math.max(A.y, B.y);
        if (ox > 0 && oy > 0) {
          if (oy < ox) {
            const s = (A.y < B.y ? -1 : 1) * oy * 0.52;
            A.y = Math.max(topSafe, Math.min(ch - A.h - botSafe, A.y + s));
            B.y = Math.max(topSafe, Math.min(ch - B.h - botSafe, B.y - s));
          } else {
            const s = (A.x < B.x ? -1 : 1) * ox * 0.52;
            A.x = Math.max(pad, Math.min(cw - A.w - pad, A.x + s));
            B.x = Math.max(pad, Math.min(cw - B.w - pad, B.x - s));
          }
        }
      }
    }
    const ns = 'http://www.w3.org/2000/svg';
    leaders.replaceChildren();
    callouts.replaceChildren();
    boxes.forEach(b => {
      const cx = Math.max(b.x, Math.min(b.x + b.w, b.px));
      const cy = Math.max(b.y, Math.min(b.y + b.h, b.py));
      const mx = b.px + (cx - b.px) * 0.55;
      const pl = document.createElementNS(ns, 'polyline');
      pl.setAttribute('points', `${b.px.toFixed(1)},${b.py.toFixed(1)} ${mx.toFixed(1)},${cy.toFixed(1)} ${cx.toFixed(1)},${cy.toFixed(1)}`);
      pl.setAttribute('fill', 'none');
      pl.setAttribute('stroke', b.hex);
      pl.setAttribute('stroke-opacity', '0.58');
      pl.setAttribute('stroke-width', '1');
      const dot = document.createElementNS(ns, 'circle');
      dot.setAttribute('cx', b.px.toFixed(1));
      dot.setAttribute('cy', b.py.toFixed(1));
      dot.setAttribute('r', '2.5');
      dot.setAttribute('fill', b.hex);
      leaders.append(pl, dot);

      const btn = h('button.node-card' + (b.isHub ? '.hub' : '') + (b.warn ? '.warn' : '') + (b.down ? '.down' : ''), {
        type: 'button',
        css: { left: Math.round(b.x) + 'px', top: Math.round(b.y) + 'px' },
        onclick: b.onclick,
      },
      h('div.node-card-top', null,
        h('span.node-dot', { css: { background: b.hex, 'box-shadow': '0 0 8px ' + b.hex } }),
        h('span', null, b.title)),
      h('div.node-sub' + (b.warn ? '.warn-txt' : b.ok ? '.ok-txt' : ''), null, b.sub));
      callouts.append(btn);
    });
  }

  function draw() {
    if (!c.isConnected || cw < 10) return;
    const ctx = c.getContext('2d');
    const light = document.documentElement.dataset.theme === 'light';
    ctx.clearRect(0, 0, cw, ch);

    const P = places();
    const list = filterHost === 'all' ? P.kh : P.kh.filter(x => x.k.host === filterHost);
    const byCountry = {};
    const exitMeta = list.map((item, i) => {
      const { k, ll, cc } = item;
      const vts = viaOf(k);
      const anyDown = !k.online && !reconnecting(k);
      const warn = vts.some(x => x.active && (!isUp(x) || ((S.live[x.name] || {}).loss || 0) >= 3));
      const [hex, rgb] = anyDown ? ['#f43f5e', '244,63,94'] : warn ? ['#f59e0b', '245,158,11'] : ROUTE_PALETTE[i % ROUTE_PALETTE.length];
      const cid = CC_TO_ID[cc] || '';
      if (cid) byCountry[cid] = { hex, rgb };
      const bends = [0.09, -0.09, 0.0, 0.05, -0.05];
      const alts = [0.21, 0.175, 0.14, 0.19, 0.16];
      const offSet = [[-228, -14], [46, -98], [-192, -138], [-168, -82], [58, 36]];
      return {
        k, ll, vts, hex, rgb, warn, down: anyDown,
        bend: bends[i % bends.length], arcAlt: alts[i % alts.length],
        offset: offSet[i % offSet.length],
        rateMB: mb(hostRate(k)),
        rtt: hostRtt(k),
        rev: vts.some(x => x.reverse),
      };
    });

    const anchors = [];
    if (viewMode === 'globe') {
      const R = Math.min(cw * 0.43, ch * 0.56) * zoom;
      const cx = cw * 0.5, cy = ch * 0.57;
      const l0 = rotLon * Math.PI / 180, p0 = rotLat * Math.PI / 180;

      const glow = ctx.createRadialGradient(cx, cy, R * 0.56, cx, cy, R * 1.22);
      glow.addColorStop(0, light ? 'rgba(124,92,255,0.10)' : 'rgba(124,92,255,0.22)');
      glow.addColorStop(0.6, light ? 'rgba(124,92,255,0.03)' : 'rgba(84,62,198,0.09)');
      glow.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = glow;
      ctx.beginPath(); ctx.arc(cx, cy, R * 1.22, 0, Math.PI * 2); ctx.fill();

      drawCountriesSphere(ctx, cx, cy, R, l0, p0, byCountry, light);

      exitMeta.forEach((m, idx) => {
        const steps = 76, airPts = [], gPts = [];
        let visEnd = true;
        for (let i = 0; i <= steps; i++) {
          const s = i / steps;
          const ll = slerpBent(P.me.ll, m.ll, s, m.bend);
          const qa = orth(ll[0], ll[1], l0, p0, 1 + m.arcAlt * Math.sin(Math.PI * s));
          const qg = orth(ll[0], ll[1], l0, p0, 1.003);
          airPts.push([cx + qa[0] * R, cy - qa[1] * R, qa[2]]);
          gPts.push([cx + qg[0] * R, cy - qg[1] * R, qg[2]]);
          if (i === steps && qg[2] < -0.05) visEnd = false;
        }
        ctx.save();
        ctx.strokeStyle = `rgba(${m.rgb},0.22)`;
        ctx.lineWidth = 1.1;
        ctx.setLineDash([3, 5]);
        strokeVisiblePts(ctx, gPts);
        ctx.restore();

        drawLivingConduit(ctx, airPts, m.rgb, m.rateMB, idx, phase, { warn: m.warn, down: m.down, reverse: m.rev, sel: idx === 0 });
        if (visEnd) {
          const ep = airPts[steps];
          for (let ri = 0; ri < 2; ri++) {
            const p = (phase * 1.15 + idx * 0.28 + ri * 0.5) % 1;
            ctx.strokeStyle = `rgba(${m.rgb},${((1 - p) * 0.72).toFixed(3)})`;
            ctx.lineWidth = 1.25;
            ctx.beginPath(); ctx.arc(ep[0], ep[1], 4 + p * 18, 0, Math.PI * 2); ctx.stroke();
          }
          ctx.fillStyle = m.hex;
          ctx.beginPath(); ctx.arc(ep[0], ep[1], 4.2, 0, Math.PI * 2); ctx.fill();
          ctx.fillStyle = '#fff';
          ctx.beginPath(); ctx.arc(ep[0], ep[1], 1.7, 0, Math.PI * 2); ctx.fill();

          const name = cityOf(m.k.host) || m.k.host;
          const rStr = m.down ? (langNow() === 'fa' ? 'غیرقابل دسترس' : 'Unreachable') : `${rate(hostRate(m.k))} MB/s` + (m.rtt ? ` · ${m.rtt.toFixed(0)} ms` : '');
          anchors.push({
            title: name, sub: rStr, hex: m.hex, warn: m.warn, down: m.down, ok: !m.warn && !m.down,
            px: ep[0], py: ep[1], dx: m.offset[0], dy: m.offset[1],
            onclick: () => opts.onPick ? opts.onPick(m.k) : go('servers'),
          });
        }
      });

      const hq = orth(P.me.ll[0] * Math.PI / 180, P.me.ll[1] * Math.PI / 180, l0, p0, 1);
      if (hq[2] > 0) {
        const hx = cx + hq[0] * R, hy = cy - hq[1] * R;
        for (let ri = 0; ri < 2; ri++) {
          const ph = (phase * 1.1 + ri * 0.5) % 1;
          ctx.strokeStyle = `rgba(167,139,250,${((1 - ph) * 0.85).toFixed(3)})`;
          ctx.lineWidth = 1.4;
          ctx.beginPath(); ctx.arc(hx, hy, 5.5 + ph * 26, 0, Math.PI * 2); ctx.stroke();
        }
        ctx.fillStyle = '#8b7cff'; ctx.beginPath(); ctx.arc(hx, hy, 5, 0, Math.PI * 2); ctx.fill();
        ctx.fillStyle = '#fff'; ctx.beginPath(); ctx.arc(hx, hy, 2, 0, Math.PI * 2); ctx.fill();
        anchors.push({
          isHub: true, title: hereName(), sub: t('entryHub') + ' · ' + (S.ov.host.ip || ''), hex: '#8b7cff',
          px: hx, py: hy, dx: 24, dy: 58, onclick: () => go('servers'),
        });
      }
    } else {
      // 2D Equirectangular Vector Map
      const L0 = -18, L1 = 118, A0 = -8, A1 = 68;
      const pr = (lon, lat) => [(lon - L0) / (L1 - L0) * cw, (A1 - lat) / (A1 - A0) * ch];
      ctx.fillStyle = light ? '#eef1f8' : '#090b14';
      ctx.fillRect(0, 0, cw, ch);
      const fill2D = ring => {
        let s = false;
        for (let i = 0; i < ring.length; i++) {
          if (i > 0 && Math.abs(ring[i][2] - ring[i - 1][2]) > 180) s = false;
          const [x, y] = pr(ring[i][2], ring[i][3]);
          if (!s) { ctx.moveTo(x, y); s = true; } else ctx.lineTo(x, y);
        }
        ctx.closePath();
      };
      const trace2D = ring => {
        for (let i = 0; i < ring.length; i++) {
          const a = ring[i], b = ring[(i + 1) % ring.length];
          if (Math.abs(b[2] - a[2]) > 180) continue;
          const [x0, y0] = pr(a[2], a[3]), [x1, y1] = pr(b[2], b[3]);
          if (i === 0) ctx.moveTo(x0, y0); else ctx.lineTo(x0, y0);
          ctx.lineTo(x1, y1);
        }
      };
      ctx.beginPath();
      for (const co of COUNTRIES) if (co.id !== '364' && !byCountry[co.id]) for (const r of co.rings) fill2D(r);
      ctx.fillStyle = light ? '#fff' : 'rgba(24,29,44,0.92)';
      ctx.fill();
      for (const co of COUNTRIES) {
        const info = byCountry[co.id];
        if (!info) continue;
        ctx.beginPath(); for (const r of co.rings) fill2D(r);
        ctx.fillStyle = `rgba(${info.rgb},0.26)`; ctx.fill();
      }
      if (IRAN_POLY) {
        ctx.beginPath(); for (const r of IRAN_POLY.rings) fill2D(r);
        ctx.fillStyle = 'rgba(139,124,255,0.34)'; ctx.fill();
      }
      ctx.beginPath();
      for (const co of COUNTRIES) for (const r of co.rings) trace2D(r);
      ctx.strokeStyle = light ? 'rgba(30,41,59,0.28)' : 'rgba(240,245,255,0.42)';
      ctx.lineWidth = 0.85; ctx.stroke();

      const [hx, hy] = pr(P.me.ll[0], P.me.ll[1]);
      exitMeta.forEach((m, idx) => {
        const [bx, by] = pr(m.ll[0], m.ll[1]);
        const dx = bx - hx, dy = by - hy, dist = Math.hypot(dx, dy) || 1;
        const nx = -dy / dist, ny = dx / dist, curve = m.bend * dist * 1.9 - 26;
        const mx = (hx + bx) / 2 + nx * curve, my = (hy + by) / 2 + ny * curve;
        const pts = [];
        for (let i = 0; i <= 60; i++) {
          const s = i / 60, u = 1 - s;
          pts.push([u * u * hx + 2 * u * s * mx + s * s * bx, u * u * hy + 2 * u * s * my + s * s * by, 1]);
        }
        drawLivingConduit(ctx, pts, m.rgb, m.rateMB, idx, phase, { warn: m.warn, down: m.down, reverse: m.rev, sel: idx === 0 });
        ctx.fillStyle = m.hex; ctx.beginPath(); ctx.arc(bx, by, 4, 0, Math.PI * 2); ctx.fill();
        ctx.fillStyle = '#fff'; ctx.beginPath(); ctx.arc(bx, by, 1.6, 0, Math.PI * 2); ctx.fill();
        anchors.push({
          title: cityOf(m.k.host) || m.k.host, sub: `${rate(hostRate(m.k))} MB/s`,
          hex: m.hex, warn: m.warn, down: m.down, ok: !m.warn && !m.down,
          px: bx, py: by, dx: m.offset[0] * 0.72, dy: m.offset[1] * 0.72,
          onclick: () => opts.onPick ? opts.onPick(m.k) : go('servers'),
        });
      });
      ctx.fillStyle = '#8b7cff'; ctx.beginPath(); ctx.arc(hx, hy, 5, 0, Math.PI * 2); ctx.fill();
      anchors.push({ isHub: true, title: hereName(), sub: t('entryHub'), hex: '#8b7cff', px: hx, py: hy, dx: 20, dy: 34, onclick: () => go('servers') });
    }
    renderCallouts(anchors);
  }

  const ro = new ResizeObserver(() => { fit(); draw(); });
  ro.observe(stage);

  // Always animate live tunnel flow even when OS sets prefers-reduced-motion: reduce;
  // only pause idle globe rotation sway when reduced motion is preferred.
  const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
  let raf = 0, last = performance.now();
  const loop = now => {
    raf = requestAnimationFrame(loop);
    if (document.hidden || !c.isConnected) { last = now; return; }
    const dt = Math.min(0.05, (now - last) / 1000); last = now;
    phase += dt * (reduced ? 0.34 : 0.56);
    if (!reduced && !drag && viewMode === 'globe') rotLon += Math.sin(now * 0.00014) * dt * 0.6;
    draw();
  };
  raf = requestAnimationFrame(loop);
  onLeave(() => { cancelAnimationFrame(raf); ro.disconnect(); });
  live(() => {});
  return stage;
}

// ==================== Login 3D Vector Earth Globe ====================
let stopG = null;
export const stopGlobe = () => { if (stopG) stopG(); stopG = null; };
export function startGlobe() {
  if (stopG) return;
  const c = document.querySelector('#globe');
  if (!c) return;
  let w = 800, H = 800;
  const fit = () => {
    const r = Math.min(2, devicePixelRatio || 1);
    w = c.clientWidth || 800; H = c.clientHeight || 800;
    c.width = Math.max(1, w * r); c.height = Math.max(1, H * r);
    c.getContext('2d').setTransform(r, 0, 0, r, 0, 0);
  };
  fit();
  const ro = new ResizeObserver(fit);
  ro.observe(c);
  const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
  const demoExits = [[-0.13, 51.51, '52,211,153', 0.09, 0.21], [8.68, 50.11, '167,139,250', -0.09, 0.17], [103.82, 1.35, '56,189,248', 0.04, 0.19]];
  let raf = 0, phase = 0, last = performance.now();
  const loop = now => {
    raf = requestAnimationFrame(loop);
    if (document.hidden) { last = now; return; }
    const dt = Math.min(0.05, (now - last) / 1000); last = now;
    phase += dt * (reduced ? 0.3 : 0.5);
    const ctx = c.getContext('2d');
    ctx.clearRect(0, 0, w, H);
    const R = Math.min(w * 0.52, H * 0.62), cx = w * 0.5, cy = H * 0.56;
    const l0 = (34 + (reduced ? 0 : Math.sin(now * 0.00012) * 14)) * Math.PI / 180;
    const p0 = 32 * Math.PI / 180;
    const glow = ctx.createRadialGradient(cx, cy, R * 0.56, cx, cy, R * 1.24);
    glow.addColorStop(0, 'rgba(124,92,255,0.22)');
    glow.addColorStop(1, 'rgba(0,0,0,0)');
    ctx.fillStyle = glow; ctx.beginPath(); ctx.arc(cx, cy, R * 1.24, 0, Math.PI * 2); ctx.fill();
    drawCountriesSphere(ctx, cx, cy, R, l0, p0, { '826': { hex: '#34d399', rgb: '52,211,153' }, '276': { hex: '#a78bfa', rgb: '167,139,250' } }, false);
    demoExits.forEach(([lon, lat, rgb, bend, alt], idx) => {
      const pts = [];
      for (let i = 0; i <= 64; i++) {
        const s = i / 64, ll = slerpBent(IRAN_LL, [lon, lat], s, bend);
        const q = orth(ll[0], ll[1], l0, p0, 1 + alt * Math.sin(Math.PI * s));
        pts.push([cx + q[0] * R, cy - q[1] * R, q[2]]);
      }
      drawLivingConduit(ctx, pts, rgb, 14, idx, phase, { reverse: idx !== 1, sel: idx === 0 });
    });
    const hq = orth(IRAN_LL[0] * Math.PI / 180, IRAN_LL[1] * Math.PI / 180, l0, p0, 1);
    if (hq[2] > 0) {
      const hx = cx + hq[0] * R, hy = cy - hq[1] * R;
      ctx.fillStyle = '#8b7cff'; ctx.beginPath(); ctx.arc(hx, hy, 5, 0, Math.PI * 2); ctx.fill();
      ctx.fillStyle = '#fff'; ctx.beginPath(); ctx.arc(hx, hy, 2, 0, Math.PI * 2); ctx.fill();
    }
  };
  raf = requestAnimationFrame(loop);
  stopG = () => { cancelAnimationFrame(raf); ro.disconnect(); };
}

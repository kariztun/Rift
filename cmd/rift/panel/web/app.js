// Panel shell: floating obsidian topbar, router, mobile bar, bilingual EN/FA toggle, instant Ctrl+K, theme, login.
import { $, $$, h, ico, btn, ib, spin, modal, closeAll, dlg, leave, renew, place as put, tickLive, tipOff, store, nowD, menu, toast } from './ui.js';
import { S, api, act, get, hooks, tunnels, statusOf, isUp, loadOverview, openLive, stopStore, pollJobs, running, behind, latest, loadAllPorts, loadTraffic, loadTests, loadUptime, loadRange, loadHosts, cityOf, hereName, firstJob, jobsKnown } from './store.js';
import { startGlobe, stopGlobe } from './map.js';
import { openJob, jobsPage } from './jobs.js';
import { overviewPage } from './overview.js';
import { tunnelsPage, edits, quickTunnel } from './links.js';
import { serversPage, updateAll, quickHere, quickExit } from './servers.js';
import { trafficPage } from './traffic.js';
import { activityPage, needs } from './activity.js';
import { settingsPage } from './settings.js';
import { initLang, langNow, setLang, t } from './i18n.js';

initLang();

/* ================= router: #page/part/part ================= */
const activityKey = () => JSON.stringify([(S.ov.alerts || []).map(a => a.key), (S.ov.watchdog || []).map(w => [w.outages, w.ongoing_since]), S.ov.twofa, langNow()]);
const PG = {
  overview: [overviewPage, null, () => [loadAllPorts(), loadTraffic(30), loadTests()]],
  tunnels: [tunnelsPage, null, () => [loadAllPorts(), loadTraffic(30)]],
  servers: [serversPage, null, () => [loadHosts()]],
  traffic: [trafficPage, null, () => [loadTraffic(30), loadUptime(), loadAllPorts(), loadTests(), loadRange(24)]],
  jobs: [jobsPage, () => jobsKnown() + ':' + langNow(), () => [firstJob()]],
  activity: [activityPage, activityKey, () => [loadUptime()]],
  settings: [settingsPage, () => JSON.stringify([S.me && S.me.twofa, langNow()]), () => []],
};
const ORDER = Object.keys(PG);
let page = '', parts = [], shownAt = '', key = '', late = false, turn = 0;

export const go = p => {
  closeAll();
  const x = '#' + p.split('/').map(encodeURIComponent).join('/');
  if (location.hash === x) route(); else location.hash = x;
};
const parse = () => {
  let a; try { a = location.hash.slice(1).split('/').map(decodeURIComponent); } catch (e) { a = []; }
  const p = { kharej: 'servers', system: 'servers' }[a[0]] || a[0];
  return [PG[p] ? p : 'overview', PG[p] ? a.slice(1).filter(Boolean) : []];
};

async function route() {
  if (!S.ov) return;
  const was = page, at = location.hash, same0 = shownAt === at, me = ++turn;
  [page, parts] = parse();
  const same = was === page && same0;
  shownAt = at;
  topBar();
  await Promise.race([Promise.allSettled(PG[page][2]()), new Promise(r => setTimeout(r, 450))]);
  if (me !== turn || !S.ov) return;
  render(same ? '' : 'in');
  if (!same) scrollTo(0, 0);
  topBar();
  reload();
}
const reload = () => {
  const me = turn, p = PG[page];
  p[2]().forEach(x => x.then(ok => ok && me === turn && !p[1] && redraw()));
};
function render(enter) {
  late = false;
  const y = scrollY, m = $('#main'), p = PG[page];
  clearTimeout(rt); rt = 0;
  if (enter || p[1]) leave(); else renew();
  if (enter) { edits.n = 0; m.className = 'main'; }
  key = p[1] ? p[1]() : '';
  put(m, p[0](...parts).flat(9).filter(x => x != null && x !== false && x !== ''));
  if (!enter && scrollY !== y) scrollTo(0, y);
}
const held = force => modal() || !force && !!PG[page][1] && (document.activeElement && $('#main').contains(document.activeElement) && /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName) && document.activeElement.type !== 'hidden');
let rt = 0;
export function redraw(force) {
  if (!S.ov || !S.me || !page || rt) return;
  rt = setTimeout(() => { rt = 0; if (held(force)) { late = true; return; } render(''); }, 60);
}
const check = () => { const p = PG[page]; if (!p[1] || p[1]() !== key) redraw(); };
addEventListener('dialogclosed', () => setTimeout(() => late && redraw(), 60));
document.addEventListener('focusout', () => setTimeout(() => late && !held() && redraw(), 60));
document.addEventListener('toggle', e => { if (e.newState === 'closed' && late) setTimeout(() => late && redraw(), 80); }, true);

/* ================= floating spatial topbar ================= */
let TB = null;
const NAV_KEYS = ['overview', 'tunnels', 'servers', 'traffic', 'jobs', 'activity', 'settings'];

function brandMark() {
  const ns = 'http://www.w3.org/2000/svg';
  const s = document.createElementNS(ns, 'svg');
  s.setAttribute('viewBox', '0 0 26 22');
  s.setAttribute('width', '26');
  s.setAttribute('height', '22');
  s.setAttribute('aria-hidden', 'true');
  [['M5 19L12.5 3H16L8.5 19H5Z', '#fff'], ['M11.5 19L17.5 6.2H21L15 19H11.5Z', '#fff'], ['M1 12.2L5.3 3H8.6L4.3 12.2H1Z', '#c8f436']].forEach(([d, f]) => {
    const p = document.createElementNS(ns, 'path'); p.setAttribute('d', d); p.setAttribute('fill', f); s.append(p);
  });
  return s;
}

function buildTopBar() {
  const nav = h('nav.topnav', { 'aria-label': 'Pages' });
  const navBtns = {};
  NAV_KEYS.forEach(k => {
    const cnt = h('span.nav-cnt.n', { hidden: true });
    const b = h('button', { type: 'button', onclick: () => go(k) }, h('span.nav-lbl', null, t(k)), cnt);
    navBtns[k] = { b, cnt, lbl: b.firstChild };
    nav.append(b);
  });
  const langBtn = h('button.icon-pill.lang-pill', { type: 'button', 'aria-label': 'Switch language', onclick: () => setLang(langNow() === 'fa' ? 'en' : 'fa') }, langNow() === 'fa' ? 'EN' : 'فا');
  const qBtn = h('button.icon-pill', { type: 'button', 'aria-label': t('quickActions'), onclick: quick }, ico('bolt'));
  const thBtn = h('button.icon-pill', { type: 'button', 'aria-label': 'Theme', onclick: flip }, ico(themeNow() === 'light' ? 'moon' : 'sun'));
  const bellDot = h('span.bell-dot', { hidden: true });
  const bellBtn = h('button.icon-pill', { type: 'button', 'aria-label': t('activity'), onclick: () => go('activity') }, ico('bell'), bellDot);
  const upBtn = h('button.icon-pill.up-pill', { type: 'button', hidden: true, onclick: () => updateAll() }, ico('down'), h('span', null, t('updateBtn')));
  const lvDot = h('i.lv-dot');
  const profUser = h('span.ltr.prof-user', null, '');
  const profRole = h('span.role-chip.mono.ltr', null, '');
  const profAvatar = h('span.host-avatar.ltr', null, 'U');
  const profBtn = h('button.host-pill.profile-pill', {
    type: 'button',
    'aria-label': t('profileMenu'),
    onclick: () => {
      if (!S.ov) return;
      const isKh = S.ov.host.role === 'kharej';
      const next = isKh ? 'iran' : 'kharej';
      menu(profBtn, [
        ['swap', isKh ? t('switchToEntry') : t('switchToExit'), async () => {
          const r = await act('settings/role', { method: 'PUT', body: { role: next } });
          if (r) { toast(isKh ? t('roleSetEntry') : t('roleSetExit')); await loadOverview(); }
        }],
        ['user', t('accountSecurity'), () => go('settings/account')],
        null,
        ['out', t('signOut'), logout, 1],
      ]);
    }
  }, profAvatar, profUser, profRole, lvDot);
  const outBtn = ib('out', t('signOut'), logout);
  const brandVer = h('span.brand-ver.mono', null, '');
  const brand = h('button.brand-btn', { type: 'button', onclick: () => go('overview') },
    brandMark(), h('span.brand-name.ltr', null, (S.me && S.me.product) || 'Rift'), brandVer);

  $('#side').replaceChildren(
    brand,
    nav,
    h('div.top-actions', null,
      upBtn,
      langBtn,
      qBtn,
      thBtn,
      bellBtn,
      profBtn,
      outBtn));
  TB = { navBtns, langBtn, thBtn, bellDot, upBtn, lvDot, profUser, profRole, profAvatar, brandVer, qBtn, bellBtn };
  themeIcon();
}

function roleChipText(o) {
  const cc = (S.ov && S.ov.geo && o.ip && S.ov.geo[o.ip] && S.ov.geo[o.ip].cc) || '';
  if (o.role === 'kharej') return 'EXIT' + (cc ? ' · ' + cc : '');
  if (o.role === 'iran') return 'ENTRY' + (cc ? ' · ' + cc : '');
  if (o.role === 'mixed') return 'MIXED';
  return cc || 'AUTO';
}

function userMonogram(u) {
  const clean = String(u || '').replace(/[^a-zA-Z0-9]/g, '').toUpperCase();
  return clean.slice(0, 2) || 'OP';
}

function topBar() {
  if (!S.ov || !S.me) return;
  if (!TB) buildTopBar();
  const o = S.ov, T = tunnels(), nd = needs(), B = behind(), r = running();
  NAV_KEYS.forEach(k => {
    const item = TB.navBtns[k];
    item.lbl.textContent = t(k);
    if (page === k) item.b.setAttribute('aria-current', 'page');
    else item.b.removeAttribute('aria-current');
    let v = '', bad = false;
    if (k === 'tunnels') { const dn = T.filter(x => statusOf(x)[0] === 'down').length; if (dn) { v = String(dn); bad = true; } }
    if (k === 'jobs' && r.length) v = String(r.length);
    if (k === 'activity' && nd.length) { v = String(nd.length); bad = nd.some(x => x[0] === 'bad'); }
    item.cnt.hidden = !v;
    item.cnt.textContent = v;
    item.cnt.classList.toggle('bad', bad);
  });
  TB.langBtn.textContent = langNow() === 'fa' ? 'EN' : 'فا';
  TB.bellDot.hidden = !nd.length;
  TB.upBtn.hidden = !B.length || r.some(x => /^update/.test(x.kind));
  TB.upBtn.lastChild.textContent = t('updateBtn') + ' ' + (latest() || '');
  const uName = (S.me && S.me.user) || 'admin';
  TB.profUser.textContent = uName;
  TB.profAvatar.textContent = userMonogram(uName);
  TB.profRole.textContent = roleChipText(o.host);
  TB.profRole.className = 'role-chip mono ltr' + (o.host.role === 'kharej' ? ' exit' : o.host.role === 'iran' ? ' entry' : '');
  TB.brandVer.textContent = 'v' + (o.host.version || '1.0.0');
  TB.lvDot.classList.toggle('off', !S.on);
  TB.lvDot.title = S.on ? t('live') : t('reconnecting');
  themeIcon();
  bot();
}

/* ================= phone bar ================= */
function bot() {
  const b = $('#bot');
  const N = [['overview', 'grid', t('overview')], ['tunnels', 'route', t('tunnels')], ['plus', 'bolt', ''], ['servers', 'server', t('servers')], ['more', 'more', t('more')]];
  b.replaceChildren(...N.map(([k, i, l]) => h('button' + (k === 'plus' ? '.plus' : ''), {
    type: 'button', 'data-k': k, 'aria-label': l || t('quickActions'),
    'aria-current': (['overview', 'tunnels', 'servers'].includes(page) ? page : 'more') === k ? 'page' : null,
    onclick: () => k === 'plus' ? quick() : k === 'more' ? more() : go(k),
  }, ico(i), l && h('span', null, l))));
}
function more() {
  const d = dlg('sheet', h('h2', null, t('more')),
    h('div.mlist', null, [['traffic', 'bars', t('traffic')], ['jobs', 'list', t('jobs')], ['activity', 'pulse', t('activity')], ['settings', 'gear', t('settings')]].map(([k, i, l]) =>
      h('button', { type: 'button', onclick: () => { d.close(); go(k); } }, ico(i), h('span', null, l)))),
    h('div.wb.mt', null,
      btn(langNow() === 'fa' ? 'English' : 'فارسی', '', () => { d.close(); setLang(langNow() === 'fa' ? 'en' : 'fa'); }),
      btn(t('signOut'), '', () => { d.close(); logout(); }, 'out')));
}

/* ================= instant 0ms quick actions (Ctrl+K) ================= */
function quick() {
  const X = S.ov.kharej, T = tunnels();
  const L = [
    ['here', hereName(), 'violet', quickHere],
    ...X.map(k => ['x:' + k.host, cityOf(k.host) || k.host, k.online ? 'green' : 'red', () => quickExit(S.ov.kharej.find(x => x.host === k.host) || k)]),
    ...T.slice(0, 12).map(x => ['t:' + x.name, x.name, isUp(x) ? 'green' : x.active ? 'red' : 'dim', () => quickTunnel(tunnels().find(q => q.name === x.name) || x)]),
  ];
  let cur = Math.max(0, L.findIndex(x => x[0] === (page === 'tunnels' && parts[0] ? 't:' + parts[0] : 'here')));
  const box = h('div.tiles');
  const sel = h('div.qsel', { role: 'group', 'aria-label': t('quickActions') });
  const paintSel = () => sel.replaceChildren(...L.map((x, i) => h('button.qt', {
    type: 'button', 'aria-pressed': i === cur,
    onclick: () => { cur = i; paintSel(); fill(); }
  }, h('i.d', { css: { color: 'var(--' + x[2] + ')' } }), x[1])));
  const fill = () => box.replaceChildren(...L[cur][3]().map(([i, a, b, f, off]) =>
    h('button.tile', { type: 'button', disabled: !!off, onclick: () => { d.close(); f(); } }, ico(i), h('span', null, a, h('span', null, b)))));
  const d = dlg('q.instant', h('div.qw', null, sel, box));
  paintSel(); fill();
}
addEventListener('keydown', e => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && S.me && !modal()) { e.preventDefault(); quick(); }
});

/* ================= theme ================= */
export const themeNow = () => store.get('panel-theme') || 'dark';
const themeIcon = () => {
  if (!TB) return;
  TB.thBtn.replaceChildren(ico(themeNow() === 'light' ? 'moon' : 'sun'));
  TB.thBtn.setAttribute('aria-label', themeNow() === 'light' ? t('darkTheme') : t('lightTheme'));
};
export function setTheme(k) {
  store.set('panel-theme', k);
  document.documentElement.dataset.theme = k;
  themeIcon();
  dispatchEvent(new Event('theme'));
}
export function flip() {
  setTheme(themeNow() === 'dark' ? 'light' : 'dark');
}

/* ================= bilingual login ================= */
function syncLoginText() {
  const s = (id, k) => { const e = document.getElementById(id); if (e) e.textContent = t(k); };
  s('lgH1', 'signInTitle'); s('lgP1', 'signInSub');
  s('lblUser', 'username'); s('lblPass', 'password');
  s('lgLim', 'loginLimit'); s('lgH2', 'twoStepTitle');
  s('f2p', 'twoStepSub'); s('lblRec', 'recoveryCode');
  const lb = document.getElementById('lgLang'); if (lb) lb.textContent = langNow() === 'fa' ? 'EN' : 'فا';
  const bk = document.getElementById('back'); if (bk) bk.textContent = t('back');
  const ur = document.getElementById('useRec');
  if (ur) ur.textContent = $('#recWrap').hidden ? t('useRecovery') : t('use6Digit');
  const pl = document.getElementById('protoLab');
  if (pl) pl.textContent = location.protocol === 'https:' ? 'TLS' : 'HTTP';
}
const lgLangBtn = document.getElementById('lgLang');
if (lgLangBtn) lgLangBtn.addEventListener('click', () => setLang(langNow() === 'fa' ? 'en' : 'fa'));
addEventListener('langchange', () => {
  syncLoginText();
  if (S.ov && S.me) { topBar(); redraw(true); }
});

const pre = /^ip-\d+-\d+-\d+-\d+$/i.test(document.title) ? 'Rift' : (document.title || 'Rift');
document.title = pre;
let ticket = '', ck = 0, ov = 0;
const f1 = $('#f1'), f2 = $('#f2');
const otp = Array.from({ length: 6 }, (_, i) => h('input', { inputmode: 'numeric', maxlength: 1, 'aria-label': 'Digit ' + (i + 1), autocomplete: i ? 'off' : 'one-time-code' }));
$('.otp').append(...otp);
$$('.brand-mark').forEach(m => m.replaceChildren(brandMark()));

function showLogin() {
  clearInterval(ov); leave(); closeAll(); stopStore(); TB = null; page = ''; shownAt = ''; primed = false; seen.clear();
  $('#side').replaceChildren(); $('#main').replaceChildren(); $('#bot').replaceChildren();
  document.title = pre; document.documentElement.dataset.theme = 'dark';
  $('#app').hidden = true; $('#login').hidden = false; f2.hidden = true; f1.hidden = false;
  $('#p2').classList.remove('on'); $('#e1').textContent = ''; $('#pass').value = '';
  syncLoginText();
  startGlobe();
  const tk = () => { const c = $('#clock'); if (c) c.textContent = nowD().toISOString().slice(11, 19) + ' UTC'; };
  tk(); clearInterval(ck); ck = setInterval(tk, 1000);
  $('#user').focus();
}
export const signOut = showLogin;
const logout = async () => { await api('logout', { method: 'POST' }).catch(() => {}); showLogin(); };
const back1 = m => { f2.hidden = true; f1.hidden = false; $('#p2').classList.remove('on'); if (m) { $('#pass').value = ''; $('#e1').textContent = m; $('#pass').focus(); } };

f1.addEventListener('submit', async e => {
  e.preventDefault();
  const u = $('#user').value.trim(), p = $('#pass').value, er = $('#e1');
  if (!u || !p) { er.textContent = langNow() === 'fa' ? 'نام کاربری و رمز عبور را وارد کنید.' : 'Enter your username and password.'; return; }
  const b = f1.querySelector('.go'); b.disabled = true;
  try {
    const r = await api('login', { method: 'POST', body: { user: u, pass: p }, auth: true });
    if (r.status === 404) er.textContent = langNow() === 'fa' ? 'تلاش بیش از حد. ۱۵ دقیقه صبر کنید.' : 'Too many tries. Wait 15 minutes.';
    else if (!r.ok) er.textContent = r.j.error || 'Sign-in failed.';
    else if (r.j.need2fa) {
      ticket = r.j.ticket; $('#recWrap').hidden = true; $('.otp').hidden = false;
      syncLoginText(); f1.hidden = true; f2.hidden = false; $('#p2').classList.add('on');
      $('#e2').textContent = ''; otp.forEach(o => o.value = ''); $('#rec').value = ''; otp[0].focus();
    } else await enter();
  } catch (x) { er.textContent = langNow() === 'fa' ? 'پاسخی از سرور دریافت نشد.' : 'No answer from the server.'; }
  finally { b.disabled = false; }
});
$('#back').addEventListener('click', () => back1());
$('#useRec').addEventListener('click', () => {
  const on = $('#recWrap').hidden;
  $('#recWrap').hidden = !on; $('.otp').hidden = on; syncLoginText();
  (on ? $('#rec') : otp[0]).focus();
});
otp.forEach((o, i) => {
  o.addEventListener('input', () => {
    o.value = o.value.replace(/[\u06F0-\u06F9]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x06F0 + 48))
      .replace(/[\u0660-\u0669]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x0660 + 48)).replace(/\D/g, '').slice(-1);
    if (o.value && otp[i + 1]) otp[i + 1].focus();
    if (otp.every(x => x.value)) f2.requestSubmit();
  });
  o.addEventListener('keydown', e => { if (e.key === 'Backspace' && !o.value && otp[i - 1]) otp[i - 1].focus(); });
  o.addEventListener('paste', e => {
    const raw = (e.clipboardData.getData('text') || '')
      .replace(/[\u06F0-\u06F9]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x06F0 + 48))
      .replace(/[\u0660-\u0669]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0x0660 + 48))
      .replace(/\D/g, '').slice(0, 6);
    if (!raw) return;
    e.preventDefault(); [...raw].forEach((c, k) => otp[k].value = c);
    otp[Math.min(5, raw.length)].focus(); if (raw.length === 6) f2.requestSubmit();
  });
});
let sending = false;
f2.addEventListener('submit', async e => {
  e.preventDefault();
  const code = $('#recWrap').hidden ? otp.map(o => o.value).join('') : $('#rec').value.trim();
  if (!code || sending) return;
  sending = true;
  try {
    const r = await api('2fa', { method: 'POST', body: { ticket, code }, auth: true });
    if (r.ok) return await enter();
    if (r.status === 404) return back1('Too many tries. Wait 15 minutes.');
    back1((r.j.error || 'Wrong code.') + ' Sign in again.');
  } catch (x) { $('#e2').textContent = 'No answer from the server.'; }
  finally { sending = false; }
});

/* ================= lifecycle ================= */
const seen = new Set(); let primed = false;
function notify() {
  const a = S.ov.alerts || [];
  if (primed && store.get('notify') === '1' && window.Notification && Notification.permission === 'granted') {
    a.forEach(x => { if (!seen.has(x.key)) try { new Notification(document.title, { body: x.text, tag: x.key }); } catch (e) {} });
  }
  a.forEach(x => seen.add(x.key)); primed = true;
}
hooks.signedOut = () => { if ($('#login').hidden) showLogin(); };
hooks.openJob = openJob;
hooks.jobs = () => S.ov && topBar();
hooks.overview = () => { if (!S.me) return; notify(); if (!page) return route(); topBar(); check(); reload(); };
hooks.live = ch => { if (!page || !S.ov) return; if (ch) { topBar(); check(); } };

async function enter(m) {
  m = m || await get('me');
  if (!m) return showLogin();
  S.me = m; stopGlobe(); clearInterval(ck);
  document.documentElement.dataset.theme = themeNow();
  if (m.product) document.title = m.product;
  $('#login').hidden = true; $('#app').hidden = false;
  await loadOverview(); openLive(); pollJobs();
  clearInterval(ov); ov = setInterval(() => !document.hidden && loadOverview(), 10000);
  if (!S.ov) $('#main').replaceChildren(h('p.mut.hollow', null, 'No answer from the server. Trying again.'));
}
addEventListener('hashchange', () => { if (S.me && S.ov) { tipOff(); route(); } });
document.addEventListener('visibilitychange', () => { if (!document.hidden && S.me) { loadOverview(); tickLive(); } });
$$('[data-title]').forEach(e => e.textContent = document.title);
syncLoginText();
api('me', { auth: true }).then(r => r.ok ? enter(r.j) : showLogin(), showLogin);

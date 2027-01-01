// New tunnel between paired servers (no manual tunnel tokens), with pre-test port availability checks.
import { h, ico, btn, seg, dlg, fx, pickOne, small, toggle } from './ui.js';
import { S, api, act, jobStarted, usedPorts, cityOf, hereName, newer, may, hooks } from './store.js';
import { SOLO } from './jobs.js';
import { CAR, GAMING_CARS, carLabel, testPick, carrierPick } from './carriers.js';
import { t as tr } from './i18n.js';

const CDN = new Set(['wss', 'grpc', 'ws', 'xhttp']);
const V4 = new Set(['icmp', 'ptcp', 'spray', 'gre', 'reverse-gre', 'ipip', 'ipip+gre', 'sit', '6to4', 'xfrm-ipsec', 'etherip', 'l2tpv3', 'gre-tcp', 'ipip-tcp']);

/* a rift1: token's fields (carrier|peer|key|path|sni|icmp-type|allowed-ports|reverse|auto-plan|pair): only what the dialog
   shows; the key never leaves this function */
export function decodeTok(t) {
  t = (t || '').trim();
  if (!/^rift1:\S+$/.test(t)) return null;
  try {
    const f = atob(t.slice(6).replace(/-/g, '+').replace(/_/g, '/')).split('|');
    if (f.length < 6) return null;
    const plan = f[8] || '', d = (/(?:^|;)d=([^;]*)/.exec(plan) || [])[1] || '';
    return {
      carrier: f[0],
      peer: (f[1] || '').replace(/^\[(.*)\](:\d+)?$|^([^:]*):\d+$/, '$1$3'),
      ports: f[6] || '',
      reverse: f[7] === '1' || f[7] === 'true',
      auto: f[0] === 'auto' || !!plan,
      ext: d.split(',').some(e => SOLO.has(e.split(':')[0])),
      pairing: (f[6] || '') === '1' && f.some(x => /^pair=/.test(x)),
    };
  } catch (e) { return null; }
}

export const addServer = () => act('kharej-add', {
  title: tr('addExitServer'),
  ok: tr('addServerBtn'),
  confirm: tr('addServerConfirm'),
  fields: [
    {
      k: 'token',
      label: tr('pairTokenLabel'),
      area: true,
      rows: 3,
      ph: 'rift1:',
      hint: tr('pairTokenHint'),
    },
    {
      k: 'mode',
      label: tr('pairModeLabel'),
      value: 'auto',
      options: [
        ['auto', tr('pairModeAuto')],
        ['direct', tr('pairModeDirect')],
        ['reverse', tr('pairModeReverse')],
        ['anti', tr('pairModeAnti')],
        ['cdn', tr('pairModeCDN')],
        ['tls', 'tls'],
        ['vision', 'vision'],
        ['xhttp', 'xhttp'],
        ['udp', 'udp'],
        ['tcp', 'tcp'],
        ['wss', 'wss'],
        ['stealth', 'stealth'],
        ['sudoku', 'sudoku'],
        ['chameleon', 'chameleon'],
        ['gre', 'gre'],
        ['ipip', 'ipip'],
        ['icmp', 'icmp'],
      ],
    },
    {
      k: 'sni',
      label: tr('pairSNILabel'),
      ph: 'cf.example.com',
      hint: tr('pairSNIHint'),
    },
  ],
});

const testCards = () => [
  ['normal', 'Normal', 'Default', 'Direct, CDN and reverse carriers', '2-9 min'],
  ['gaming', tr('gamingPresetTitle'), tr('gamingBadge'), tr('gamingPresetDesc'), '1-2 min'],
  ['all', 'All', 'Full', 'Every carrier, raw and 13 disguises', '3-11 min'],
  ['direct', 'Direct only', '', 'This server dials the exit server', '1-3 min'],
  ['reverse', 'Reverse only', '', 'Exit dials here incl. ICMP & UDP', '1-7 min'],
  ['fast', 'Anti-censor', 'DPI', 'rst/synrst across tcp, tls, wss & SNIs', '1-3 min'],
  ['custom', 'Custom', '', 'Tick exact carriers & directions', ''],
];

export function newTunnel(pre = {}) {
  const vias = S.ov.kharej.filter(k => k.online && may(k, 'create'));
  const old = k => !!(k && k.version && !/^1\./.test(k.version) && newer('3.6.0', k.version));
  const used = usedPorts();
  const hereCC = (S.ov.geo && S.ov.host.ip && S.ov.geo[S.ov.host.ip] && S.ov.geo[S.ov.host.ip].cc) || '';

  const st = {
    where: vias.length ? 'both' : 'none',
    via: pre.via && vias.some(k => k.host === pre.via) ? pre.via : (vias[0] || {}).host || '',
    token: '',
    tok: null,
    ports: [],
    v6: false,
    gaming: false,
    how: pre.use && pre.use.length ? 'use' : 'test',
    use: pre.use || [],
    preset: 'normal',
    customPick: null,
    car: 'tls',
    rev: false,
    domain: '',
    name: '',
    proto: '',
    checks: null,
    checking: false,
  };

  const err = h('p.err', { role: 'alert' });
  const chips = h('div.chips.ltr', { dir: 'ltr', onclick: e => { if (e.target === chips) inp.focus(); } });
  const inp = h('input.ltr', { dir: 'ltr', 'aria-label': 'Ports', spellcheck: 'false', autocomplete: 'off' });
  const pCheckBox = h('div.nt2-pchecks');
  const pairBar = h('div.nt2-pair');
  const tokWrap = h('div.nt2-tokwrap');
  const connBox = h('div.nt2-conn');
  const sixBox = h('div');
  const submitBtn = btn(tr('checkPortsAndTest'), 'pri', create);

  const city = x => cityOf(x) || x;
  const parts = p => { const m = /^(\d+)(?::(\d+))?(\/udp)?$/.exec(p); return { a: m[1], b: m[2] || m[1], u: !!m[3] }; };
  const label = p => { const x = parts(p); return x.a + (x.b !== x.a ? ' → ' + x.b : '') + (x.u ? ' udp' : ''); };

  const isPortBusyLocal = p => { const x = parts(p); return used.has(x.a + (x.u ? '/udp' : '')); };
  const isPortBusyChecked = p => {
    if (!Array.isArray(st.checks)) return false;
    const x = parts(p), pr = x.u ? 'udp' : 'tcp';
    return st.checks.some(pc => !pc.free && pc.local === +x.a && (pc.proto || 'tcp') === pr);
  };
  const syncSubmitState = () => {
    const hasBusyCheck = Array.isArray(st.checks) && st.checks.some(pc => !pc.free);
    const hasBusyLocal = st.ports.some(isPortBusyLocal);
    submitBtn.disabled = !!(st.checking || hasBusyCheck || hasBusyLocal);
  };
  const syncChipStates = () => {
    st.ports.forEach((p, idx) => {
      const el = chips.children[idx];
      if (el && el.tagName === 'SPAN') el.classList.toggle('bad', isPortBusyLocal(p) || isPortBusyChecked(p));
    });
  };

  let checkTimer = 0, checkSeq = 0;
  function renderPortChecks() {
    if (!st.ports.length) { pCheckBox.replaceChildren(); syncChipStates(); syncSubmitState(); return; }
    if (st.checking) {
      pCheckBox.replaceChildren(h('span.nt2-pchip.wait', null, tr('checkingPorts')));
      syncChipStates();
      syncSubmitState();
      return;
    }
    if (!st.checks) {
      const localBusy = st.ports.filter(isPortBusyLocal);
      pCheckBox.replaceChildren(...localBusy.map(p => {
        const x = parts(p);
        return h('span.nt2-pchip.bad', { title: 'used by another tunnel here' }, `✘ ${x.a}/${x.u ? 'udp' : 'tcp'} · ${tr('portNotAvailable')}`);
      }));
      syncChipStates();
      syncSubmitState();
      return;
    }
    pCheckBox.replaceChildren(...st.checks.map(pc => {
      const tag = pc.local > 0 ? `${pc.local}/${pc.proto}` : pc.spec;
      return h('span.nt2-pchip' + (pc.free ? '.ok' : '.bad'), { title: pc.reason || '' },
        (pc.free ? '✓ ' : '✘ ') + tag + ' · ' + (pc.free ? tr('portAvailable') : tr('portNotAvailable')));
    }));
    syncChipStates();
    syncSubmitState();
  }

  function schedulePortCheck() {
    clearTimeout(checkTimer);
    st.checks = null;
    if (!st.ports.length) { st.checking = false; renderPortChecks(); return; }
    const seq = ++checkSeq;
    st.checking = true;
    renderPortChecks();
    checkTimer = setTimeout(async () => {
      try {
        const r = await api('ports/check', { method: 'POST', body: { map: st.ports.join(',') } });
        if (seq !== checkSeq || !d.open) return;
        st.checks = (r.ok && r.j && r.j.ports) || null;
      } catch (e) {
        if (seq !== checkSeq) return;
        st.checks = null;
      } finally {
        if (seq === checkSeq) { st.checking = false; renderPortChecks(); }
      }
    }, 280);
  }

  function drawPorts() {
    chips.replaceChildren(...st.ports.map(p => h('span' + (isPortBusyLocal(p) || isPortBusyChecked(p) ? '.bad' : ''), null, label(p),
      h('button', { type: 'button', 'aria-label': 'Remove ' + label(p), onclick: () => {
        st.ports = st.ports.filter(x => x !== p); drawPorts(); schedulePortCheck(); inp.focus();
      } }, ico('x')))), inp);
    inp.placeholder = st.ports.length ? 'another port' : '443, 8443:443, 51820/udp';
    syncSubmitState();
  }

  function add(raw) {
    const bad = [];
    let added = false;
    String(raw).replace(/\s*(?:→|->)\s*/g, ':').replace(/(\d)\s+(tcp|udp|both|tcp\+udp|udp\+tcp)(?=[\s,]|$)/gi, '$1/$2')
      .split(/[\s,]+/).filter(Boolean).forEach(tk => {
        let low = tk.toLowerCase();
        if (!low.includes('/')) low += st.proto;
        const bm = /^(.+)\/(both|tcp\+udp|udp\+tcp)$/.exec(low);
        (bm ? [bm[1], bm[1] + '/udp'] : [low.replace(/\/tcp$/, '')]).forEach(x => {
          const m = /^(\d+)(?::(\d+))?(\/udp)?$/.exec(x);
          if (!m || [m[1], m[2]].some(p => p != null && (+p < 1 || +p > 65535))) return bad.push(tk + ' is not a port');
          const k = m[1] + (m[3] || '');
          if (st.ports.some(p => { const q = parts(p); return q.a + (q.u ? '/udp' : '') === k; })) return bad.push(k + ' is already in the list');
          st.ports.push(m[1] + (m[2] && m[2] !== m[1] ? ':' + m[2] : '') + (m[3] || ''));
          added = true;
        });
      });
    err.textContent = bad.join('. ');
    drawPorts();
    if (added) schedulePortCheck();
  }

  const commit = () => { if (inp.value.trim()) { const v = inp.value; inp.value = ''; add(v); } };
  inp.addEventListener('keydown', e => {
    if (e.key === 'Enter' || e.key === ',' || e.key === ' ') { e.preventDefault(); commit(); }
    if (e.key === 'Backspace' && !inp.value && st.ports.length) { st.ports.pop(); drawPorts(); schedulePortCheck(); inp.focus(); }
  });
  inp.addEventListener('input', () => {
    const m = /^(.*)[\s,]+([^\s,]*)$/.exec(inp.value);
    if (m) { inp.value = m[2]; if (m[1].trim()) { add(m[1]); inp.focus(); } }
  });
  inp.addEventListener('blur', () => setTimeout(() => d.open && commit(), 0));
  inp.addEventListener('paste', e => { e.preventDefault(); add(e.clipboardData.getData('text')); inp.focus(); });

  const domBox = () => h('details.mo', st.domain ? { open: true } : null,
    h('summary', null, 'Cloudflare domain, if you have one'),
    h('input.in.ltr', {
      dir: 'ltr', placeholder: 'cdn.example.com', value: st.domain, spellcheck: 'false', 'aria-label': 'Cloudflare domain',
      oninput: e => st.domain = e.target.value.trim(),
    }),
    h('p.hint', null, st.how === 'pick'
      ? 'Proxied to the exit server: orange cloud, SSL ' + (st.car === 'ws' ? 'Flexible' : 'Full') + '.'
      : 'Proxied to the exit server: orange cloud, SSL Full. The test then also tries Cloudflare routes.'));

  const coverBox = () => h('details.mo', { open: true },
    h('summary', null, 'Cover site / SNI (Vision REALITY)'),
    h('input.in.ltr', {
      dir: 'ltr', placeholder: 'www.microsoft.com', value: st.domain, spellcheck: 'false', 'aria-label': 'Cover site / SNI',
      oninput: e => st.domain = e.target.value.trim(),
    }),
    h('p.hint', null, 'Real TLS 1.3 cover site shown to active probes (default: www.microsoft.com).'));

  function updateSubmitLabel() {
    const lbl = st.how === 'pick' || st.how === 'use' || (st.where === 'here' && st.tok && !st.tok.auto && !st.tok.pairing)
      ? tr('checkPortsAndCreate') : tr('checkPortsAndTest');
    submitBtn.lastChild.textContent = lbl;
  }

  function paintPairBar() {
    const left = h('div.nt2-srv', null,
      h('span.nt2-srv-lbl', null, tr('entryServerLabel')),
      h('div.nt2-srv-box.fixed', null,
        h('span.nt2-dot.entry'),
        h('b.ltr', null, hereName() + (hereCC ? ' · ' + hereCC : '')),
        h('span.nt2-tag', null, tr('thisServer'))));

    const swap = h('div.nt2-swap', { 'aria-hidden': 'true' }, '⇄');

    let rightInner;
    if (st.where === 'both' && vias.length > 0) {
      rightInner = pickOne(
        vias.map(k => [k.host, city(k.host) + ' · ' + k.host + (k.version ? ' · v' + k.version : '')]),
        st.via,
        v => { st.via = v; paintConn(); },
        'Exit server');
    } else if (vias.length === 0) {
      rightInner = h('div.nt2-pair-empty', null,
        h('span.mut', null, tr('noPairedExitShort')),
        btn(tr('pairExitServer'), 'pri btn-sm', () => { d.close(); addServer(); }, 'plus'));
    } else {
      rightInner = h('div.nt2-srv-box.fixed', null, h('span.nt2-dot.exit'), h('span', null, tr('manualTokenMode')));
    }

    const toggleLink = h('button.lk.nt2-toktoggle', { type: 'button', onclick: () => {
      st.where = st.where === 'here' ? (vias.length ? 'both' : 'none') : 'here';
      paintPairBar(); paintTokBox(); paintConn(); updateSubmitLabel();
    } }, st.where === 'here' ? (vias.length ? tr('usePairedServer') : tr('hideManualToken')) : tr('orPasteManualToken'));

    const right = h('div.nt2-srv', null,
      h('div.flr', null, h('span.nt2-srv-lbl', null, tr('exitServerLabel')), toggleLink),
      rightInner);

    pairBar.replaceChildren(left, swap, right);
  }

  function paintTokBox() {
    if (st.where !== 'here') { tokWrap.replaceChildren(); return; }
    const info = h('p.hint');
    const ta = h('textarea.in.ltr', { dir: 'ltr', rows: 3, placeholder: 'rift1:', spellcheck: 'false', 'aria-label': 'Token from the exit server' });
    ta.value = st.token;
    const read = () => {
      st.token = ta.value.trim();
      const t = st.tok = decodeTok(st.token);
      info.classList.toggle('bad', !!st.token && !t);
      info.textContent = !st.token
        ? tr('manualTokenHint')
        : !t ? 'Not a token. Copy the whole line that starts with rift1:'
        : t.pairing ? 'A pairing token: ' + t.peer + ' is paired first, then the tunnel is made on both servers.'
        : 'From ' + t.peer + (t.auto ? ', carriers are tested here' : ', over ' + carLabel(t.carrier)) + (t.reverse ? ', reverse' : ', direct') + (t.ports ? '. Allowed ports: ' + t.ports : '');
      if (t && !t.pairing && !st.ports.length && /^\d+(?:\/(?:udp|tcp|both))?(?:,\d+(?:\/(?:udp|tcp|both))?)*$/i.test(t.ports) && t.ports !== '1') {
        t.ports.split(',').forEach(r => {
          const low = r.trim().toLowerCase(), b = /^(\d+)\/both$/.exec(low);
          (b ? [b[1], b[1] + '/udp'] : [low.replace(/\/tcp$/, '')]).forEach(p => {
            if (!used.has(p) && !st.ports.includes(p)) st.ports.push(p);
          });
        });
        drawPorts(); schedulePortCheck();
      }
      paintConn();
  syncSubmitState(); updateSubmitLabel();
    };
    ta.addEventListener('input', read);
    info.textContent = tr('manualTokenHint');
    tokWrap.replaceChildren(h('div.nt2-tokbox', null, ta, info));
  }

  const gamingBox = h('div');
  function paintGaming() {
    gamingBox.replaceChildren(h('div.set.sm', null,
      h('div', null, h('b', null, tr('gamingModeToggle')), h('p', null, tr('gamingModeDesc'))),
      toggle(tr('gamingModeToggle'), st.gaming, v => { st.gaming = v; })));
  }

  function paintAutoCards(ext, allowRev) {
    const cards = testCards().filter(([k]) => (ext || k !== 'all') && (allowRev || k !== 'reverse'));
    if (!cards.some(([k]) => k === st.preset)) st.preset = 'normal';
    const customHolder = h('div.nt2-custom');
    const paintCustom = () => {
      if (st.preset !== 'custom') { st.customPick = null; customHolder.replaceChildren(); return; }
      st.customPick = testPick({ ext, rev: allowRev, cur: 'custom' });
      const g = st.customPick.querySelector('.tps'); if (g) g.hidden = true;
      const more = st.customPick.querySelector('.cpw');
      if (more) { more.hidden = false; }
      // Trigger list build via click on custom button
      const cbtn = st.customPick.querySelectorAll('.opt');
      if (cbtn.length) cbtn[cbtn.length - 1].click();
      customHolder.replaceChildren(st.customPick);
    };
    const grid = h('div.nt2-cards', { role: 'radiogroup', 'aria-label': tr('testModeLabel') },
      cards.map(([k, title, badge, desc, est]) => {
        const on = st.preset === k;
        return h('button.nt2-card', {
          type: 'button', role: 'radio', 'aria-checked': on, 'aria-pressed': on,
          onclick: () => {
            st.preset = k;
            if (k === 'gaming') { st.gaming = true; paintGaming(); }
            [...grid.children].forEach((el, idx) => {
              const active = cards[idx][0] === k;
              el.setAttribute('aria-checked', active);
              el.setAttribute('aria-pressed', active);
            });
            paintCustom();
            paintSix();
          },
        },
        h('div.nt2-card-hd', null,
          h('b', null, title),
          badge ? h('span.nt2-badge' + (badge === 'Default' ? '.def' : ''), null, badge) : null),
        h('p', null, desc),
        est ? h('span.nt2-est.mono', null, est) : null);
      }));
    paintCustom();
    return h('div.nt2-sec', null, grid, customHolder, st.where === 'both' ? domBox() : null);
  }

  function paintConn() {
    updateSubmitLabel();
    const both = st.where === 'both';
    if (st.where === 'none') {
      connBox.replaceChildren(h('div.nt2-unpaired-note', null,
        ico('server'),
        h('div', null,
          h('b', null, tr('pairFirstTitle')),
          h('p.mut', null, tr('pairFirstDesc'))),
        btn(tr('pairExitServer'), 'pri btn-sm', () => { d.close(); addServer(); }, 'plus')));
      sixBox.replaceChildren();
      return;
    }
    if (!both) {
      const c = !st.tok
        ? h('p.mut.sm13', null, 'Paste a rift1: token above to see how the servers connect.')
        : (st.tok.auto || st.tok.pairing)
          ? paintAutoCards(!!(st.tok.ext || st.tok.pairing), !st.tok.pairing)
          : h('p.mut.sm13', null, (st.tok.reverse ? 'Reverse' : 'Direct') + ', over ' + carLabel(st.tok.carrier) + ', as the token specifies.');
      connBox.replaceChildren(h('div.blk', null, h('span.fl', null, tr('transportTestTitle')), c));
      sixBox.replaceChildren();
      return;
    }

    const k = vias.find(x => x.host === st.via);
    const ext = !old(k);
    const modeTab = (key, title) => h('button.dock-tab' + (st.how === key ? '.on' : ''), {
      type: 'button', 'aria-pressed': st.how === key,
      onclick: () => { if (st.how === key) return; st.how = key; paintConn(); },
    }, title);

    const tabs = h('div.dock-tabs.nt2-tabs', { role: 'group', 'aria-label': 'Mode' },
      st.use.length > 0 ? modeTab('use', tr('testedJustNow')) : null,
      modeTab('test', tr('modeAutoTest')),
      modeTab('pick', tr('modeDirectPick')));

    let body;
    if (st.how === 'use') {
      body = h('div.nt2-use', null, h('b', null, st.use.join(' + ')), h('span.mut', null, 'Uses the carriers tested just now.'));
    } else if (st.how === 'test') {
      body = paintAutoCards(ext, true);
    } else {
      const extraBox = h('div');
      const cp = carrierPick({
        rev: st.rev, car: st.car, here: hereName(), far: city(st.via) || 'exit',
        on: (r, q) => {
          st.rev = r; st.car = q;
          if (GAMING_CARS.has(q) && !st.gaming) { st.gaming = true; paintGaming(); }
          const w = q === 'vision' ? 'cover' : q === 'ipip+gre' ? 'rep' : (!r && CDN.has(q) ? 'cdn' : '');
          if (extraBox.dataset.mode !== w) {
            extraBox.dataset.mode = w;
            extraBox.replaceChildren(...(w === 'cover' ? [coverBox()] : w === 'cdn' ? [domBox()] : w === 'rep' ? [h('p.hint', null, tr('gamingReplicateNote'))] : []));
          }
          paintSix();
        },
      });
      body = h('div.nt2-sec', null, cp, extraBox);
    }

    paintGaming();
    connBox.replaceChildren(
      h('div.nt2-conn-hd', null, h('span.fl', null, tr('transportTestTitle')), tabs),
      body,
      gamingBox,
      sixBox);
    paintSix();
  }

  function paintSix() {
    const via = vias.find(k => k.host === st.via);
    const hasV6 = st.where === 'both' && S.ov.host.ip6 && via && via.res && via.res.ip6;
    const gamingTest = st.how === 'test' && st.preset === 'gaming';
    const ok = hasV6 && !(st.how === 'pick' && V4.has(st.car)) && !gamingTest;
    if (!ok) st.v6 = false;
    if (ok) {
      sixBox.replaceChildren(h('div.set.sm', null,
        h('div', null, h('b', null, 'IPv6 between the servers'), h('p', null, 'Both servers have IPv6. Falls back to IPv4 if needed.')),
        toggle('IPv6 between the servers', st.v6, v => { st.v6 = v; })));
    } else if (hasV6 && gamingTest) {
      sixBox.replaceChildren(h('p.hint', null, tr('gamingIPv4OnlyHint')));
    } else {
      sixBox.replaceChildren();
    }
  }

  async function create() {
    commit();
    if (submitBtn.disabled) return;
    err.textContent = '';
    if (st.where === 'none') {
      err.textContent = tr('pairFirstDesc');
      return;
    }
    if (st.where === 'here' && !st.tok) {
      err.textContent = st.token ? 'That is not a token. It starts with rift1:' : 'Paste a rift1: token first';
      return;
    }
    if (!st.ports.length) {
      inp.focus();
      if (!err.textContent) err.textContent = 'Add at least one port';
      return;
    }
    if (st.name && !/^[A-Za-z0-9_-]{1,32}$/.test(st.name)) {
      err.textContent = 'Name: letters, digits, - and _, up to 32';
      return;
    }

    const both = st.where === 'both';
    const use = both && st.how === 'use';
    const auto = both ? st.how !== 'pick' : !!(st.tok && (st.tok.auto || st.tok.pairing));
    const wd = both && !use && (auto || st.car === 'vision' || (!st.rev && CDN.has(st.car)));
    if (wd && st.domain && !/^[a-z0-9.-]+\.[a-z]{2,}$/i.test(st.domain)) {
      err.textContent = st.car === 'vision' ? 'Cover site must be a domain like www.microsoft.com' : 'Cloudflare domain must look like cdn.example.com';
      return;
    }
    let testPayload = {};
    if (auto && !use) {
      if (st.preset === 'custom') {
        if (!st.customPick) { err.textContent = 'Tick at least one carrier to test'; return; }
        if (st.customPick.wrong()) { err.textContent = st.customPick.wrong(); return; }
        if (both && st.customPick.needsDomain() && !st.domain) {
          err.textContent = 'A Cloudflare test needs your domain.';
          return;
        }
        testPayload = st.customPick.value();
      } else {
        testPayload = { test: st.preset };
      }
    }

    // Synchronous pre-test port availability check before launching any carrier test / remote create
    submitBtn.disabled = true;
    const prevLbl = submitBtn.lastChild.textContent;
    submitBtn.lastChild.textContent = tr('checkingPorts');
    try {
      const ck = await api('ports/check', { method: 'POST', body: { map: st.ports.join(',') } });
      if (!ck.ok) {
        err.textContent = (ck.j && ck.j.error) || 'Could not verify ports';
        return;
      }
      st.checks = (ck.j && ck.j.ports) || [];
      renderPortChecks();
      const busy = st.checks.filter(pc => !pc.free);
      if (busy.length > 0) {
        err.textContent = busy.map(pc => (pc.local > 0 ? `${pc.local}/${pc.proto}` : pc.spec) + ': ' + pc.reason).join(' · ');
        return;
      }
    } catch (e) {
      err.textContent = 'Could not verify ports (no answer from server)';
      return;
    } finally {
      submitBtn.lastChild.textContent = prevLbl;
      syncSubmitState();
    }

    let r;
    try {
      r = await api('new', {
        method: 'POST',
        body: {
          where: st.where,
          token: both ? '' : st.token,
          via: both ? st.via : '',
          map: st.ports.join(','),
          carrier: both ? (auto ? 'auto' : (st.rev ? 'reverse-' : '') + st.car) : '',
          ...testPayload,
          use: use ? st.use : [],
          name: st.name,
          domain: wd ? st.domain : '',
          ipv6: st.v6,
          gaming: st.gaming,
        },
      });
    } catch (e) {
      err.textContent = 'No answer from the server';
      return;
    }
    if (!r.ok) {
      err.textContent = r.j.error || ('Failed (' + r.status + ')');
      return;
    }
    d.close();
    if (r.j.job) { jobStarted(r.j.job); hooks.openJob(r.j.job); }
  }

  const d = dlg('w.nt2-dlg',
    h('div.nt2-head', null,
      h('div', null, h('h2', null, tr('newTunnelBetween')), h('p.mut.sm13', null, tr('newTunnelBetweenSub'))),
      h('button.nt2-close', { type: 'button', 'aria-label': tr('close'), onclick: () => d.close() }, ico('x'))),
    pairBar,
    tokWrap,
    h('div.nt2-ports', null,
      h('div.nt2-ports-main', null,
        h('div.flr', null,
          h('span.fl', null, tr('portsForUsers')),
          seg([['', 'TCP'], ['/udp', 'UDP'], ['/both', 'Both']], '', k => { st.proto = k; inp.focus(); }, 'Protocol of next port')),
        chips,
        h('p.hint', null, '8443:443 opens 8443 here and forwards to 443 on the exit server. Checked live before testing.'),
        pCheckBox),
      h('div.nt2-name-col', null,
        h('label.fl', { for: 'ntName' }, tr('nameOptional'), ' ', small(tr('optionalLabel'))),
        h('input.in.ltr', {
          dir: 'ltr', id: 'ntName', placeholder: 'Chosen for you', spellcheck: 'false', autocomplete: 'off',
          oninput: e => st.name = e.target.value.trim(),
        }))),
    connBox,
    fx(err, btn(tr('cancel'), '', () => d.close()), submitBtn));

  paintPairBar();
  paintTokBox();
  drawPorts();
  paintConn();
  syncSubmitState();
  d.addEventListener('close', () => clearTimeout(checkTimer));
  setTimeout(() => d.open && inp.focus(), 60);
}

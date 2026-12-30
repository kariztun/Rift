// Run by web_test.go, next to a copy of the panel's web files.
import assert from 'node:assert';
const el = () => new Proxy(function () {}, { get: (_, k) => k === Symbol.toPrimitive ? () => '' : k === 'then' ? undefined : el(), set: () => true, apply: () => el() });
Object.assign(globalThis, { IntersectionObserver: class { observe() {} unobserve() {} }, MutationObserver: class { observe() {} }, getComputedStyle: () => ({ getPropertyValue: n => ({ '--card': '#fff', '--fg': '#17171a' })[n] || '' }), document: Object.assign(Object.create(null), { documentElement: {}, addEventListener() {}, querySelector: () => null, querySelectorAll: () => [], createElement: el, createElementNS: el, createTextNode: el, body: el() }), addEventListener() {}, matchMedia: () => ({ matches: true, addEventListener() {} }), localStorage: { getItem: () => null, setItem() {} }, requestAnimationFrame: () => 0 });

/* a server whose clock is 91 minutes ahead of this browser, with one speed test that ends while the page looks away */
const AHEAD = 5460, started = Math.floor(Date.now() / 1000) + AHEAD;
let state = 'running', details = 0;
globalThis.fetch = async path => {
  const j = { id: 'j1', kind: 'speedtest', title: 'Speed test of a', tunnel: 'a', started, state, rc: 0 };
  if (path === 'api/jobs/j1') { details++; Object.assign(j, { log: ['a: 10 MB download ...'].concat(state === 'done' ? ['RESULT=35.68/25.65'] : []) }) }
  return { ok: true, status: 200, headers: new Headers({ Date: new Date(Date.now() + AHEAD * 1000).toUTCString() }), json: async () => path === 'api/jobs' ? { jobs: [j] } : path.startsWith('api/jobs/') ? j : { tunnels: [], kharej: [] } };
};
const { S, pollJobs } = await import('./store.js'), ui = await import('./ui.js');
S.me = {};
await pollJobs();
assert.equal(S.job.j1.state, 'running');

/* it ends, and the next answer the page gets is the list, which already says so */
state = 'done';
S.jobsAt = 0;
await pollJobs();
assert.equal(S.jobs[0].state, 'done');
assert.equal(S.job.j1.state, 'done', 'the open view of a finished job still says running');
const n = details;
S.jobsAt = 0;
await pollJobs();
assert.equal(details, n, 'a finished job is read only once');

/* ages count from the server's clock, not from the browser's */
assert.ok(Math.abs(ui.nowS() - started) < 5, 'server time is off by ' + (ui.nowS() - started) + ' s');
assert.equal(ui.ago(started - 120), '2 min ago');

/* on a computer whose clock is right, an answer that took a minute says nothing about the clock */
ui.syncClock(new Date().toUTCString(), Date.now());
ui.syncClock(new Date().toUTCString(), Date.now() - 60000);
assert.ok(Math.abs(ui.nowS() - Date.now() / 1000) < 2, 'a slow answer moved the clock by ' + (ui.nowS() - Date.now() / 1000) + ' s');

/* a canvas takes "r,g,b", and a colour may be written with three digits: this was the invisible time under the charts */
const { rgb } = await import('./matrix.js');
assert.equal(rgb('var(--fg)'), '23,23,26');
assert.equal(rgb('var(--card)'), '255,255,255');

/* bonding rules: never pair duplicate base carriers on the same side (e.g. udp + udp hop or wss + wss via CDN) */
const { canBond } = await import('./carriers.js');
assert.equal(canBond(['udp', 'udp hop'], true), false);
assert.equal(canBond(['wss', 'wss · chrome+ech · 3 edges'], true), false);
assert.equal(canBond(['ipip', 'gre'], true), true);
assert.equal(canBond(['ipip', 'udp hop'], true), true);
assert.equal(canBond(['vision', 'vision reverse'], true), true);
assert.equal(canBond(['vision', 'vision reverse'], false), false);
assert.equal(canBond(['gre reverse', 'icmp reverse'], true), true);
assert.equal(canBond(['udp', 'gre reverse'], true), false);

/* unified 48-bucket uptime model: never invent green bars before seen, classify brief drops as warn, and cap overlapping spans */
const { uptimeBuckets } = await import('./charts.js');
const TO = 1_800_000_000, FROM = TO - 86400;
const m1 = uptimeBuckets({
  from: FROM,
  seen: TO - 9900, // 2h 45m = 5.5 buckets -> first 42 buckets (0..41) end before seen
  spans: [
    [TO - 9800, TO - 9796], // 4s in bucket 42
    [TO - 9700, TO - 9695], // 5s in bucket 42
    [TO - 6000, TO - 5993], // 7s in bucket 44
  ],
}, 48);
assert.equal(m1.buckets.length, 48);
assert.ok(m1.buckets.slice(0, 42).every(b => b.state === 'nodata'), 'first 42 buckets must be nodata before seen');
assert.equal(m1.buckets[42].state, 'warn', 'brief 9s total drop must be warn, not down');
assert.equal(m1.buckets[42].lost, 9);
assert.equal(m1.buckets[42].spans.length, 2);
assert.equal(m1.buckets[43].state, 'up');
assert.equal(m1.buckets[43].pct, 100);
assert.equal(m1.buckets[44].state, 'warn');
assert.equal(m1.buckets[44].lost, 7);
assert.equal(m1.buckets[47].state, 'up');

const m2 = uptimeBuckets({ from: FROM, seen: FROM, spans: [[FROM + 100, FROM + 450]] }, 48);
assert.equal(m2.buckets[0].state, 'down', '350s outage must be down');
assert.equal(m2.buckets[0].lost, 350);

const m3 = uptimeBuckets({ from: FROM, seen: FROM, ongoing_since: TO - 30, spans: [[TO - 30, TO]] }, 48);
assert.equal(m3.buckets[47].state, 'down', 'ongoing outage must be down');
assert.equal(m3.buckets[47].ongoing, true);

const m4 = uptimeBuckets({ from: FROM, seen: FROM, spans: [[FROM, FROM + 1500], [FROM + 200, FROM + 1800], [FROM + 100, FROM + 2000]] }, 48);
assert.equal(m4.buckets[0].lost, 1800, 'overlapping spans must never exceed bucket span');
assert.equal(m4.buckets[0].pct, 0);

/* human-readable small rate formatting so low upload traffic never rounds to 0.00 MB/s */
assert.equal(ui.rateText(0), '0.00 MB/s');
assert.equal(ui.rateText(4096), '4.0 KB/s');
assert.equal(ui.rateText(51200), '0.05 MB/s');
assert.equal(ui.rateText(15 * 1048576), '15.0 MB/s');
process.exit(0);

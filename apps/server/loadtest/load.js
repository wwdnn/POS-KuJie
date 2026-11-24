// k6 load test untuk T108 (lama vs baru) dan T110 (batas throughput staging).
// Jalankan:
//   BASE_URL=https://kujie.my.id STAFF_USER=loadtest STAFF_PASS=... TABLE_ID=... \
//   PROFILE=ramp k6 run loadtest/load.js
// PROFILE: smoke | step (default, tiap tahap tetap RATE) | ramp (naik sampai MAX_RATE) | soak
// Data uji: order_id berawalan LOADTEST-. Bersihkan dengan loadtest/cleanup.sql.
import http from 'k6/http';
import { check } from 'k6';
import { Trend, Rate } from 'k6/metrics';

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080';
const PROFILE = __ENV.PROFILE || 'step';
const RATE = Number(__ENV.RATE || 20);
const MAX_RATE = Number(__ENV.MAX_RATE || 200);
const TAG = __ENV.TAG || 'run';

const sc = (exec, share) => ({ exec, rate: Math.max(1, Math.round(RATE * share)) });
const mix = { catalog: 0.5, tracking: 0.15, submit: 0.1, pull: 0.25 };

function scenarios() {
  const out = {};
  for (const [name, share] of Object.entries(mix)) {
    const base = sc(name, share);
    let stages;
    if (PROFILE === 'smoke') stages = [{ target: base.rate, duration: '15s' }];
    else if (PROFILE === 'ramp') {
      const top = Math.max(1, Math.round(MAX_RATE * share));
      stages = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map((i) => ({ target: Math.max(1, Math.round((top * i) / 10)), duration: '60s' }));
    } else if (PROFILE === 'soak') stages = [{ target: base.rate, duration: __ENV.SOAK || '10m' }];
    else stages = [{ target: base.rate, duration: __ENV.DURATION || '60s' }];
    out[name] = {
      executor: 'ramping-arrival-rate',
      startRate: 1,
      timeUnit: '1s',
      preAllocatedVUs: 20,
      maxVUs: 400,
      stages: PROFILE === 'smoke' || PROFILE === 'soak' ? [{ target: base.rate, duration: '5s' }, ...stages] : [{ target: base.rate, duration: '5s' }, ...stages],
      exec: name,
      tags: { ep: name },
    };
  }
  return out;
}

const errRate = new Rate('app_errors');
const lat = {
  catalog: new Trend('lat_catalog', true),
  tracking: new Trend('lat_tracking', true),
  submit: new Trend('lat_submit', true),
  pull: new Trend('lat_pull', true),
};

export const options = {
  scenarios: scenarios(),
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    app_errors: [{ threshold: 'rate<0.01', abortOnFail: false }],
    lat_catalog: ['p(95)<500'],
    lat_tracking: ['p(95)<500'],
    lat_submit: ['p(95)<500'],
    lat_pull: ['p(95)<500'],
  },
};

const json = { headers: { 'Content-Type': 'application/json' } };

export function setup() {
  const login = http.post(`${BASE}/api/v1/staff/auth/login`, JSON.stringify({ username: __ENV.STAFF_USER, password: __ENV.STAFF_PASS }), json);
  if (login.status !== 200) throw new Error(`login staf gagal: ${login.status}`);
  const token = login.json('data.token');
  const data = http.get(`${BASE}/api/v1/customer/catalog`).json('data');
  const cat = data.items.filter((i) => i.available);
  if (!cat.length) throw new Error('tidak ada menu tersedia');
  // Pilih menu tanpa grup opsi; kalau tidak ada, pakai opsi wajib pertama tiap grup.
  const plain = cat.find((i) => !i.option_group_ids.length);
  const item = plain || cat[0];
  const options = [];
  let extra = 0;
  for (const gid of item.option_group_ids) {
    const g = data.option_groups.find((x) => (x.group_id || x.id) === gid);
    const need = g && (g.min || 0) > 0 ? g.options.filter((o) => o.active).slice(0, g.min) : [];
    for (const o of need) { options.push(o.option_id || o.id); extra += o.price_rp || 0; }
  }
  return { token, menu: item.menu_id, price: item.price_rp + extra, options, table: __ENV.TABLE_ID };
}

function guestSession(d) {
  const jar = http.cookieJar();
  jar.clear(BASE);
  const r = http.post(`${BASE}/api/v1/customer/sessions`, JSON.stringify({ table_id: d.table }), json);
  if (r.status !== 200 && r.status !== 201) return null;
  return { csrf: r.json('data.csrf_token') };
}

export function catalog() {
  const r = http.get(`${BASE}/api/v1/customer/catalog`, { tags: { ep: 'catalog' } });
  lat.catalog.add(r.timings.duration);
  errRate.add(!check(r, { 'catalog 200': (x) => x.status === 200 }));
}

export function submit(d) {
  const s = guestSession(d);
  if (!s) { errRate.add(true); return; }
  const id = `LOADTEST-${TAG}-${__VU}-${__ITER}-${Date.now()}`;
  const body = JSON.stringify({ order_id: id, service_type: 'dine_in', accepted_total_rp: d.price, items: [{ item_id: `${id}-1`, menu_id: d.menu, quantity: 1, option_ids: d.options }] });
  const r = http.post(`${BASE}/api/v1/customer/orders`, body, { headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': s.csrf, 'Idempotency-Key': id }, tags: { ep: 'submit' } });
  lat.submit.add(r.timings.duration);
  errRate.add(!check(r, { 'submit 2xx': (x) => x.status >= 200 && x.status < 300 }));
  if (r.status >= 200 && r.status < 300) {
    const t = http.get(`${BASE}/api/v1/customer/orders/${id}`, { headers: { 'X-CSRF-Token': s.csrf }, tags: { ep: 'tracking' } });
    lat.tracking.add(t.timings.duration);
    errRate.add(!check(t, { 'tracking 200': (x) => x.status === 200 }));
  }
}

// tracking berdiri sendiri: sesi tamu baru + daftar order sendiri (jalur baca ringan, tanpa tulis).
export function tracking(d) {
  const s = guestSession(d);
  if (!s) { errRate.add(true); return; }
  const r = http.get(`${BASE}/api/v1/customer/orders`, { headers: { 'X-CSRF-Token': s.csrf }, tags: { ep: 'tracking' } });
  lat.tracking.add(r.timings.duration);
  errRate.add(!check(r, { 'tracking list 200': (x) => x.status === 200 }));
}

export function pull(d) {
  const r = http.get(`${BASE}/api/v1/sync/changes?limit=100`, { headers: { Authorization: `Bearer ${d.token}` }, tags: { ep: 'pull' } });
  lat.pull.add(r.timings.duration);
  errRate.add(!check(r, { 'pull 200': (x) => x.status === 200 }));
}

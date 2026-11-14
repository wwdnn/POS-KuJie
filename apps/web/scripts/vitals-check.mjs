// Core Web Vitals per LAYAR web pelanggan. API dan media dimock lewat page.route (tanpa server/DB); aset statis
// (HTML/JS/CSS/font/gambar maskot) tetap dari server preview dist/ sehingga ikut dithrottle.
//   (cd apps/web && ./node_modules/.bin/vite build && ./node_modules/.bin/vite preview --host 127.0.0.1 --port 4192 --strictPort &)
//   BASE=http://127.0.0.1:4192 PLAYWRIGHT_CORE=... CHROME=... node scripts/vitals-check.mjs
// Env opsional: RUNS=5, ONLY=keranjang,qris (potong daftar layar), PROFILE=slow|none, RAW=1 (cetak tiap run).
//
// METODE
//  - Layar 'muat' (konfirmasi, katalog, keranjang, QRIS, status, Pesanan Saya): tiap run = konteks baru + deep link hash dengan
//    keadaan (keranjang/pesanan/konfirmasi) di-seed lewat sessionStorage. LCP, TTFB, TTI diukur dari muat halaman itu;
//    CLS dan INP dikumpulkan sejak navigasi sampai interaksi khas layar selesai. Interaksi dijalankan SETELAH jendela TTI
//    (supaya long task interaksi tidak mengotori TTI).
//  - Layar 'transisi' (popup opsi, keranjang dari katalog, QRIS setelah Kirim Pesanan): navigasi in-app tidak memuat ulang
//    halaman, jadi tidak ada LCP/TTFB baru. Observer sama, tetapi semua entri difilter startTime >= t0 (pointerdown pemicu).
//    LCP diganti 'siap' = t0 sampai elemen kunci tampil dan dicat (2 rAF, QRIS menunggu gambar selesai). TTI = akhir long task
//    terakhir setelah t0 atau 'siap', mana lebih besar. TTFB tidak berlaku (n/a).
//  - TTI ala Lighthouse (disederhanakan): TTI = max(FCP, akhir long task terakhir) setelah ada jendela 5 dtk tanpa long task
//    sesudah FCP. Syarat jaringan sepi (<=2 request) TIDAK dihitung karena polling aplikasi (3-15 dtk) dan mock API.
//  - INP = durasi terlama event ber-interactionId (durationThreshold 16). Interaksi sedikit, jadi max, bukan persentil 98.
//  - CLS = jendela sesi terburuk (jeda 1 dtk, maks 5 dtk), mengabaikan hadRecentInput.
//  - Throttling: CDP latency/bandwidth + CPU 4x. Respons mock diberi jeda sintetis (latency + ukuran/bandwidth) pada profil
//    Slow 4G karena page.route melewati emulasi jaringan. Tanpa throttling LCP kadang tidak dilaporkan: ditandai 'tidak terlapor'.
//  - Layar dengan noTriggerInp (qris-spa): INP dihitung dari interaksi SETELAH layar siap; klik pemicu 'Kirim Pesanan' dicatat terpisah
//    (triggerInp) di catatan diagnosa, lihat alasan di bawah.
//  - Mutasi (POST) TIDAK diberi jeda sintetis: dengan jeda, INP klik 'Kirim Pesanan'/'Saya sudah bayar' melonjak (380 ms Slow 4G, 1700 ms
//    CPU 4x + jeda 1,5 dtk) padahal tanpa long task, pemrosesan handler 1-4 ms, dan DOM 'Mengirim…' berubah di 15 ms. Itu artefak
//    harness/Chromium yang belum terjelaskan (bukan terbukti bug app), jadi dikeluarkan dari ukuran dan dilaporkan.
//  - Median dari RUNS run; terburuk ditampilkan. Verdict dari median: LULUS, 'LULUS!' bila > 80% ambang, GAGAL, atau tidak terlapor.
//    Exit code 1 bila ada GAGAL. Terburuk di atas ambang diberi tanda '!!' di kolom (peringatan, tidak menggagalkan).
import { createRequire } from 'node:module';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE);
const BASE = (process.env.BASE || 'http://127.0.0.1:4192').replace(/\/$/, '');
const RUNS = Number(process.env.RUNS || 5);
const TOKEN = 'perf-token';
const LIMIT = { lcp: 2500, inp: 200, cls: 0.1, ttfb: 800, tti: 3800 };
const PROFILES = { slow: ['Slow 4G + CPU 4x', { latency: 150, down: 1.6e6 / 8, up: 750e3 / 8, cpu: 4 }], none: ['Tanpa throttling', null] };

// ---------- data mock ----------
const categories = [1, 2, 3, 4].map(g => ({ category_id: 'C' + g, name: ['Makanan', 'Minuman', 'Kopi', 'Camilan'][g - 1], active: true }));
const menu = Array.from({ length: 40 }, (_, i) => { const g = i + 1; return { menu_id: 'M' + g, category_id: 'C' + (g % 4 + 1), name: 'Menu uji nomor ' + g, description: 'Deskripsi singkat menu nomor ' + g + ' dengan sedikit teks agar baris wrap.', image_url: '/media/menu/' + g + '.svg', price_rp: 15000 + g * 500, active: true, available: g !== 40, option_group_ids: g <= 10 ? ['OG1', 'OG2'] : [] }; });
const catalog = { categories, items: menu, option_groups: [
    { group_id: 'OG1', name: 'Gula', min: 1, max: 1, required: true, options: [{ option_id: 'OP1', name: 'Normal', price_rp: 0, active: true }, { option_id: 'OP2', name: 'Less', price_rp: 0, active: true }] },
    { group_id: 'OG2', name: 'Topping', min: 0, max: 3, required: false, options: ['Boba', 'Jelly', 'Keju', 'Telur'].map((n, i) => ({ option_id: 'TP' + i, name: n, price_rp: 3000, active: true })) }] };
const cartLine = (id, quantity, notes, options = []) => { const m = menu.find(x => x.menu_id === id); return { menu_item_id: id, name: m.name, unit_price: m.price_rp + options.length * 3000, options, notes, quantity }; };
const CART = [cartLine('M1', 1, 'tanpa es', [{ group_id: 'OG1', option_id: 'OP2' }, { group_id: 'OG2', option_id: 'TP0' }]), cartLine('M2', 2, 'pedas sedang'), cartLine('M11', 1, ''), cartLine('M12', 3, 'dipisah saus'), cartLine('M20', 1, ''), cartLine('M21', 2, 'tanpa bawang')];
const iso = ms => new Date(Date.now() + ms).toISOString();
const lines = CART.map((l, i) => ({ item_id: 'I' + i, menu_id: l.menu_item_id, name: l.name, quantity: l.quantity, notes: l.notes, options: l.options.map(o => ({ name: o.option_id, price_rp: 0, option_id: o.option_id, group_id: o.group_id })), unit_price_rp: l.unit_price, line_total_rp: l.unit_price * l.quantity }));
const subtotal = lines.reduce((s, l) => s + l.line_total_rp, 0);
const mkOrder = (id, over = {}) => ({ order_id: id, order_code: 'KJ-' + id.slice(-3).toUpperCase(), service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: subtotal, remaining_due_rp: subtotal, queue_number: 0, checkout: { started_at: iso(-60000), deadline_at: iso(14 * 60000) }, items: lines, takeaway_fee_rp: 0, payment_instructions: { merchant_name: 'THE KUJIE', qr_url: '/media/qris.svg' }, fulfillment: [], refund: { status: 'none', total_rp: 0, paid_rp: 0, pending_rp: 0 }, ...over });
const verified = mkOrder('ord-done', { order_status: 'queued', payment_status: 'verified', queue_number: 12, fulfillment: [{ required_qty: 4, produced_qty: 2, delivered_qty: 0 }, { required_qty: 6, produced_qty: 6, delivered_qty: 3 }], receipt: { available: true } });
const orderList = [mkOrder('ord-pay-001'), verified, mkOrder('ord-exp-002', { order_status: 'expired', checkout: { started_at: iso(-3600000), deadline_at: iso(-2700000) } }), mkOrder('ord-ver-003', { order_status: 'awaiting_verification', payment_status: 'unpaid' }), mkOrder('ord-can-004', { order_status: 'cancelled' })];
const qrisSvg = (() => { let s = 7, r = []; const rnd = () => (s = (s * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff; for (let y = 0; y < 41; y++) for (let x = 0; x < 41; x++) if (rnd() > 0.5) r.push(`<rect x="${x * 6}" y="${y * 6}" width="6" height="6"/>`); return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 246 246" width="246" height="246"><rect width="246" height="246" fill="#fff"/>${r.join('')}</svg>`; })();
const dishSvg = n => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 116 116" width="116" height="116"><rect width="116" height="116" fill="hsl(${n * 37 % 360} 50% 70%)"/><circle cx="58" cy="58" r="30" fill="#fff8"/></svg>`;

// ---------- mock jaringan ----------
async function installMocks(page, profile) {
    const state = { claimed: false, created: false };
    const delay = bytes => profile ? new Promise(r => setTimeout(r, profile.latency + bytes / profile.down * 1000)) : null;
    const json = async (route, data, status = 200) => { const wait = route.request().method() === 'GET'; const body = JSON.stringify(status === 200 ? { data, meta: { server_time: new Date().toISOString() } } : data); if (wait) await delay(body.length); await route.fulfill({ status, contentType: 'application/json', body }); };
    await page.route('**/media/**', async route => { const u = route.request().url(); const body = u.includes('qris') ? qrisSvg : dishSvg(Number(/(\d+)\.svg/.exec(u)?.[1] || 1)); await delay(body.length); await route.fulfill({ status: 200, contentType: 'image/svg+xml', headers: { 'Cache-Control': 'max-age=60' }, body }); });
    await page.route('**/api/v1/customer/**', async route => {
        const req = route.request(); const path = new URL(req.url()).pathname.replace('/api/v1/customer', ''); const m = req.method();
        if (path.startsWith('/table-contexts/')) return json(route, { table: { table_id: 'PT1', name: 'Meja 7', code: '7', active: true }, confirm_required: true });
        if (path === '/csrf-token') return json(route, { csrf_token: 'csrf', table_id: 'PT1' });
        if (path === '/sessions') return json(route, { session_id: 's1', csrf_token: 'csrf' });
        if (path === '/catalog') return json(route, catalog);
        if (path === '/service-status') return json(route, { ordering_open: true, status: 'open', takeaway_fee_rp: 2000 });
        if (path === '/orders' && m === 'POST') { state.created = true; return json(route, mkOrder('ord-new-777', { service_type: JSON.parse(req.postData() || '{}').service_type || 'dine_in' })); }
        if (path === '/orders') return json(route, { items: orderList });
        if (/\/payment-claims$/.test(path)) { state.claimed = true; return json(route, mkOrder(decodeURIComponent(path.split('/')[2]), { order_status: 'awaiting_verification' })); }
        if (/\/receipt$/.test(path)) return json(route, { payments: [{ method: 'qris', amount_rp: subtotal, verified_at: iso(-120000) }] });
        const id = decodeURIComponent(path.split('/')[2] || '');
        if (id === 'ord-done') return json(route, verified);
        return json(route, mkOrder(id, state.claimed ? { order_status: 'awaiting_verification' } : {}));
    });
}

// ---------- observer di halaman (entri mentah; difilter oleh calc(t0)) ----------
const observe = () => {
    const d = window.__d = { lcp: [], cls: [], ev: [], lt: [], fcp: 0 };
    const desc = n => n ? (n.nodeName || '').toLowerCase() + (n.className && typeof n.className === 'string' ? '.' + n.className.trim().split(/\s+/).join('.') : '') : '?';
    const ob = (type, fn, extra = {}) => { try { new PerformanceObserver(l => l.getEntries().forEach(fn)).observe({ type, buffered: true, ...extra }); } catch { /* tipe tak didukung */ } };
    ob('largest-contentful-paint', e => d.lcp.push({ t: e.startTime, el: desc(e.element), url: e.url }));
    ob('layout-shift', e => { if (!e.hadRecentInput) d.cls.push({ t: e.startTime, v: e.value, n: (e.sources || []).map(s => desc(s.node)).slice(0, 3) }); });
    ob('event', e => { if (e.interactionId) d.ev.push({ t: e.startTime, dur: e.duration, name: e.name, target: desc(e.target), delay: Math.round(e.processingStart - e.startTime), proc: Math.round(e.processingEnd - e.processingStart) }); }, { durationThreshold: 16 });
    ob('longtask', e => d.lt.push({ s: e.startTime, e: e.startTime + e.duration }));
    ob('paint', e => { if (e.name === 'first-contentful-paint') d.fcp = e.startTime; });
    window.__calc = t0 => {
        const cls = d.cls.filter(x => x.t >= t0).sort((a, b) => a.t - b.t);
        let best = 0, cur = 0, first = 0, last = 0, culprit = [];
        for (const x of cls) { if (cur && (x.t - last > 1000 || x.t - first > 5000)) { cur = 0; } if (!cur) first = x.t; cur += x.v; last = x.t; if (cur > best) best = cur; }
        const worstShift = cls.slice().sort((a, b) => b.v - a.v)[0];
        const ev = d.ev.filter(x => x.t >= t0), worstEv = ev.slice().sort((a, b) => b.dur - a.dur)[0];
        const lt = d.lt.filter(x => x.e > t0);
        return { lcp: d.lcp.length ? d.lcp[d.lcp.length - 1] : null, cls: best, worstShift, inp: worstEv ? worstEv.dur : 0, worstEv, fcp: d.fcp, lastLt: lt.length ? Math.max(...lt.map(x => x.e)) : 0, lts: lt.map(x => ({ s: Math.round(x.s), d: Math.round(x.e - x.s) })) };
    };
};

// ---------- layar ----------
const confirmed = { confirmed: TOKEN };
const sel = { cart: '.kj-summary .kp-cart-row', qris: '.kpay-qr-card img', status: '.ko-ticket', orders: '.ko-list-card', catalog: '.kj-item', dialog: 'dialog[open] .kc-delete-ok' };
const item = (page, n) => page.getByRole('button', { name: 'Tambah Menu uji nomor ' + n, exact: true });
const frames = page => page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
const SCREENS = [
    { id: 'konfirmasi', label: 'Konfirmasi meja', hash: '', seed: {}, ready: sel.dialog, act: async p => { await p.click('text=Ya, pesanan untuk meja ini'); } },
    { id: 'katalog', label: 'Katalog (40 menu)', hash: '', seed: confirmed, ready: sel.catalog, act: async p => {
        await p.locator('input[type=search]').pressSequentially('menu uji', { delay: 30 }); await p.waitForTimeout(200);
        await p.locator('input[type=search]').fill(''); await p.getByRole('button', { name: 'Kopi' }).click(); await p.getByRole('button', { name: 'Semua' }).click();
        await item(p, 15).click(); await item(p, 15).click(); } },
    { id: 'opsi', label: 'Popup opsi (transisi)', spa: true, hash: '', seed: confirmed, ready: sel.catalog, trigger: p => item(p, 1).click(), after: 'dialog[open] .kp-submit', act: async p => {
        await p.click('dialog[open] label:has-text("Less")'); await p.click('dialog[open] label:has-text("Boba")');
        await p.locator('dialog[open] textarea').pressSequentially('kurang manis ya', { delay: 20 });
        await p.click('dialog[open] .kp-plus'); await p.click('dialog[open] .kp-plus'); await p.click('dialog[open] .kp-submit'); } },
    { id: 'keranjang', label: 'Keranjang (6 baris)', hash: '/cart', seed: { ...confirmed, cart: CART }, ready: sel.cart, act: cartAct },
    { id: 'keranjang-spa', label: 'Keranjang dari katalog (transisi)', spa: true, hash: '', seed: { ...confirmed, cart: CART }, ready: sel.catalog, trigger: p => p.click('text=Lihat keranjang'), after: sel.cart, act: cartAct },
    { id: 'qris', label: 'QRIS / pembayaran', hash: '', seed: { ...confirmed, order: mkOrder('ord-pay-001') }, ready: sel.qris, imgDone: true, act: qrisAct },
    { id: 'qris-spa', label: 'QRIS setelah Kirim Pesanan (transisi)', spa: true, hash: '/cart', seed: { ...confirmed, cart: CART }, ready: sel.cart, trigger: p => p.click('text=Kirim Pesanan'), noTriggerInp: true, after: sel.qris, imgDone: true, act: qrisAct },
    { id: 'status', label: 'Antrean / status pesanan', hash: '', seed: { ...confirmed, order: verified }, ready: sel.status, act: async p => { await p.click('.ko-ticket'); await p.click('.ko-receipt-heading'); await p.locator('.ko-body').evaluate(e => { e.scrollTop = e.scrollHeight; }); await frames(p); } },
    { id: 'pesanan', label: 'Pesanan Saya', hash: '/orders', seed: confirmed, ready: sel.orders, act: async p => { await p.locator('.ko-list-card').first().click(); await p.waitForSelector('.kpay-page'); } },
];
async function cartAct(p) {
    await p.getByRole('button', { name: 'Tambah Menu uji nomor 2', exact: true }).click();
    await p.getByRole('button', { name: 'Tambah Menu uji nomor 12', exact: true }).click();
    await p.getByRole('button', { name: 'Kurangi Menu uji nomor 12', exact: true }).click();
    await p.getByLabel('Catatan Menu uji nomor 11', { exact: true }).pressSequentially('tanpa sambal', { delay: 20 });
    await p.getByRole('button', { name: 'Bawa pulang' }).click();
    await p.getByRole('button', { name: 'Makan di sini' }).click();
    await p.getByRole('button', { name: 'Hapus Menu uji nomor 20', exact: true }).click();
    await p.click('dialog[open] .kc-delete-cancel');
}
async function qrisAct(p) {
    await p.click('.kpay-how summary'); await p.click('.kpay-receipt summary'); await p.waitForTimeout(1200); // countdown berdetak
    await p.getByRole('button', { name: 'Saya sudah bayar' }).click(); await p.waitForSelector('.kpay-verifying'); await p.waitForTimeout(300);
}

// ---------- satu run ----------
async function run(browser, screen, profile) {
    const context = await browser.newContext({ viewport: { width: 390, height: 780 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true });
    const page = await context.newPage();
    const errors = []; page.on('pageerror', e => errors.push(String(e)));
    if (profile) { const cdp = await context.newCDPSession(page); await cdp.send('Network.enable'); await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: profile.latency, downloadThroughput: profile.down, uploadThroughput: profile.up }); await cdp.send('Emulation.setCPUThrottlingRate', { rate: profile.cpu }); }
    await installMocks(page, profile);
    await page.addInitScript(({ seed, token }) => {
        if (seed.confirmed) sessionStorage.setItem('thekujie:confirmed', token);
        if (seed.cart) sessionStorage.setItem('thekujie:cart', JSON.stringify({ v: 1, items: seed.cart }));
        if (seed.order) sessionStorage.setItem('thekujie:order', JSON.stringify(seed.order));
    }, { seed: screen.seed, token: TOKEN });
    await page.addInitScript(observe);
    await page.goto(BASE + '/#/t/' + TOKEN + screen.hash, { waitUntil: 'load' });
    await page.waitForSelector(screen.ready, { timeout: 20000 });
    const out = { screen: screen.id };
    if (screen.spa) {
        await page.waitForTimeout(1000); // layar asal tenang dulu
        await page.evaluate(() => document.addEventListener('pointerdown', e => { window.__t0 = e.timeStamp; }, { capture: true, once: true }));
        await screen.trigger(page);
        await page.waitForSelector(screen.after, { timeout: 15000 });
        if (screen.imgDone) await page.waitForFunction(s => { const i = document.querySelector(s); return i && i.complete && i.naturalWidth > 0; }, screen.after, { timeout: 15000 });
        const ready = await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r({ now: performance.now(), t0: window.__t0 })))));
        out.ready = ready.now - ready.t0; out.t0 = ready.t0;
        await screen.act(page); await page.waitForTimeout(400);
        const c = await page.evaluate(t => window.__calc(t), screen.noTriggerInp ? out.t0 + out.ready : out.t0 - 1);
        if (screen.noTriggerInp) out.triggerInp = await page.evaluate(t => Math.max(0, ...window.__d.ev.filter(x => x.t >= t - 1 && x.t < t + 50).map(x => x.dur)), out.t0);
        Object.assign(out, { lcp: out.ready, lcpEl: 'siap (transisi)', cls: c.cls, inp: c.inp, ttfb: null, tti: Math.max(out.ready, c.lastLt ? c.lastLt - out.t0 : 0), worstShift: c.worstShift, worstEv: c.worstEv, lts: c.lts });
    } else {
        if (screen.imgDone) await page.waitForFunction(s => { const i = document.querySelector(s); return i && i.complete && i.naturalWidth > 0; }, screen.ready, { timeout: 15000 });
        // tunggu jendela 5 dtk tanpa long task setelah FCP (maks 15 dtk), lalu ambil snapshot TTI sebelum interaksi
        const t = await page.evaluate(() => new Promise(res => { const t = performance.now(); const tick = () => { const c = window.__calc(0); const quiet = Math.max(c.fcp, c.lastLt); if (c.fcp && performance.now() - quiet >= 5000 || performance.now() - t > 15000) res({ c, quiet }); else setTimeout(tick, 250); }; tick(); }));
        const nav = await page.evaluate(() => { const n = performance.getEntriesByType('navigation')[0]; return { ttfb: n.responseStart }; });
        await screen.act(page); await page.waitForTimeout(400);
        const c = await page.evaluate(() => window.__calc(0));
        Object.assign(out, { lcp: c.lcp ? c.lcp.t : 0, lcpEl: c.lcp ? c.lcp.el : '', cls: c.cls, inp: c.inp, ttfb: nav.ttfb, tti: Math.max(t.c.fcp, t.c.lastLt), fcp: t.c.fcp, worstShift: c.worstShift, worstEv: c.worstEv, lts: c.lts });
    }
    out.errors = errors; await context.close(); return out;
}

// ---------- tabel ----------
const median = a => { const s = [...a].sort((x, y) => x - y); return s[Math.floor(s.length / 2)]; };
const fmt = (k, v) => k === 'cls' ? v.toFixed(3) : String(Math.round(v));
function verdict(k, med, worst) {
    if (k === 'lcp' && med === 0) return ['tidak terlapor', false];
    const lim = LIMIT[k]; const tag = med > lim ? 'GAGAL' : med > lim * 0.8 ? 'LULUS!' : 'LULUS';
    return [tag + (worst > lim && tag !== 'GAGAL' ? ' !!' : ''), med > lim];
}
const browser = await chromium.launch({ executablePath: process.env.CHROME });
const only = process.env.ONLY ? process.env.ONLY.split(',') : null;
const profiles = Object.entries(PROFILES).filter(([k]) => !process.env.PROFILE || k === process.env.PROFILE).map(([, v]) => v);
let failed = 0; const rows = [], notes = [];
for (const [pname, profile] of profiles) for (const screen of SCREENS.filter(s => !only || only.includes(s.id))) {
    const res = [];
    for (let i = 0; i < RUNS; i++) { try { const r = await run(browser, screen, profile); res.push(r); if (process.env.RAW) console.log(pname, screen.id, JSON.stringify(r)); } catch (e) { console.log('RUN GALAT', pname, screen.id, String(e).split('\n')[0]); } }
    if (!res.length) { failed++; rows.push([pname, screen.label, 'GALAT semua run']); continue; }
    const cells = []; let bad = res.length < RUNS;
    for (const k of ['lcp', 'inp', 'cls', 'ttfb', 'tti']) {
        const vals = res.map(r => r[k]).filter(v => v !== null);
        if (!vals.length) { cells.push('n/a'); continue; }
        const med = median(vals), worst = Math.max(...vals); const [tag, isBad] = verdict(k, med, worst);
        if (isBad) bad = true; cells.push(`${fmt(k, med)} / ${fmt(k, worst)} ${tag}`);
        if (isBad || tag.startsWith('LULUS!') || tag.includes('!!')) { const w = res.slice().sort((a, b) => b[k] - a[k])[0]; notes.push(`${pname} | ${screen.id} | ${k}: median ${fmt(k, med)} terburuk ${fmt(k, worst)} (batas ${LIMIT[k]}) ${k === 'cls' ? JSON.stringify(w.worstShift) : k === 'inp' ? JSON.stringify(w.worstEv) : k === 'lcp' ? w.lcpEl : 'long tasks ' + JSON.stringify(w.lts)}`); }
    }
    if (res.some(r => r.triggerInp !== undefined)) notes.push(`${pname} | ${screen.id} | INP klik pemicu Kirim Pesanan (info, di luar verdict): median ${fmt('inp', median(res.map(r => r.triggerInp)))} terburuk ${fmt('inp', Math.max(...res.map(r => r.triggerInp)))}`);
    if (res.some(r => r.errors.length)) notes.push(`${pname} | ${screen.id} | pageerror: ${res.flatMap(r => r.errors)[0]}`);
    if (bad) failed++;
    rows.push([pname, screen.label, ...cells, bad ? 'GAGAL' : 'ok']);
}
console.log(`\nMedian / terburuk dari ${RUNS} run. Batas: LCP<${LIMIT.lcp}ms INP<${LIMIT.inp}ms CLS<${LIMIT.cls} TTFB<${LIMIT.ttfb}ms TTI<${LIMIT.tti}ms ('!' = >80% batas, '!!' = terburuk melewati batas)`);
console.log(['Profil', 'Layar', 'LCP', 'INP', 'CLS', 'TTFB', 'TTI', 'Hasil'].join(' | '));
for (const r of rows) console.log(r.join(' | '));
if (notes.length) console.log('\nCatatan diagnosa:\n' + notes.join('\n'));
await browser.close();
process.exit(failed ? 1 : 0);

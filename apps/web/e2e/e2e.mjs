// E2E web+server tanpa HP. Dijalankan oleh run.sh (server 18086, DB thekujie_test, web 15186).
// Skenario: dine-in, takeaway, reserve (konfirmasi dapur lewat aksi staf), ketersediaan menu, 30 pesanan paralel,
// restart server + ACK hilang idempoten, backup-restore (opsional), tutup sesi.
// Exit 1 bila ada cek gagal. Layar tidak disimpan di repo; screenshot kegagalan ke $OUT.
import { createRequire } from 'node:module';
import { randomUUID } from 'node:crypto';
import { spawn, execFileSync } from 'node:child_process';
import { writeFileSync } from 'node:fs';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE);
const API = process.env.API, WEB = process.env.WEB, OUT = process.env.OUT || '.';
const sleep = ms => new Promise(r => setTimeout(r, ms));
let failed = 0;
const check = (name, ok, extra = '') => { if (!ok) failed++; console.log(ok ? 'PASS' : 'FAIL', name, extra); };

// ---- klien staf
const j = async (method, path, { token, body, headers } = {}) => {
    const r = await fetch(API + '/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', ...(token && { Authorization: 'Bearer ' + token }), ...headers }, body: body && JSON.stringify(body) });
    return { status: r.status, headers: r.headers, ...(await r.json().catch(() => ({}))) };
};
const login = async u => (await j('POST', '/staff/auth/login', { body: { username: u, password: 'secret' } })).data.token;
const admin = await login('admin'), cashier = await login('cashier');
const act = (token, type, payload) => j('POST', '/staff/actions', { token, body: { action_id: randomUUID(), type, payload, occurred_at: new Date().toISOString() } });
const order = async code => (await j('GET', '/staff/orders/' + code, { token: cashier })).data;
const verify = (o, ref) => j('POST', `/staff/orders/${o.order_id}/verify-qris`, { token: cashier, body: { provider_reference: ref, receiving_account_key: 'qris', amount_rp: o.total_due_rp } });
const catalog = async () => (await j('GET', '/customer/catalog')).data.items;

// ---- seed lewat aksi staf (pola qaSeed di httpapi/handlers_qa_test.go)
for (const [type, payload] of [
    ['table.upsert', { table_id: 'T1', name: 'Meja 1', code: 'TOKEN1', active: true }],
    ['catalog.upsert_category', { category_id: 'C1', name: 'Kopi', active: true, version: 0 }],
    ['catalog.upsert_work_group', { group_id: 'WG1', name: 'Bar', active: true, version: 0 }],
    ['catalog.upsert_menu', { menu_id: 'M1', category_id: 'C1', work_group_id: 'WG1', name: 'Es Kopi Susu', price_rp: 22000, active: true, available: true, version: 0 }],
    ['catalog.upsert_menu', { menu_id: 'M2', category_id: 'C1', work_group_id: 'WG1', name: 'Roti Bakar', price_rp: 18000, active: true, available: true, version: 0 }],
    ['session.open', { session_id: 'e2e', cash_account_id: 'drawer', physical_amount_rp: 100000 }],
]) { const r = await act(admin, type, payload); if (r.status !== 200) { console.log('seed gagal', type, r.status, JSON.stringify(r)); process.exit(2); } }

const browser = await chromium.launch({ executablePath: process.env.CHROME });
const newPage = async () => (await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true })).newPage();
const text = async p => (await p.textContent('body')).replace(/\s+/g, ' ');
const add = (p, name) => p.getByRole('button', { name: new RegExp('Tambah ' + name) }).click();
const codeOf = async p => (await text(p)).match(/P-\d+/)?.[0];
const scenario = async (name, fn) => {
    const page = await newPage();
    try { await fn(page); } catch (e) { failed++; console.log('FAIL', name, 'galat:', String(e).split('\n')[0]); await page.screenshot({ path: `${OUT}/fail-${name}.png` }).catch(() => {}); }
    await page.context().close();
};
const toCart = async p => { await p.click('text=Lihat keranjang'); await p.waitForSelector('text=Kirim Pesanan'); };
const payAndVerify = async (p, code, label) => {
    const o = await order(code);
    await p.getByRole('button', { name: 'Saya sudah bayar' }).click();
    await p.waitForFunction(() => !document.body.textContent.includes('Saya sudah bayar') || /Menunggu verifikasi/.test(document.body.textContent), null, { timeout: 10000 });
    const v = await verify(await order(code), 'E2E-' + code);
    check(label + ' verifikasi kasir', v.status === 200, 'status ' + v.status);
    await p.waitForFunction(() => /Pembayaran lunas/.test(document.body.textContent), null, { timeout: 20000 });
    const after = await order(code);
    check(label + ' lunas + nomor antrean', after.payment_status === 'verified' && after.queue_number != null && after.total_due_rp === o.total_due_rp, `${after.order_status}/${after.payment_status} q=${after.queue_number} total=${after.total_due_rp}`);
    return after;
};

// 1. dine-in
await scenario('dinein', async p => {
    await p.goto(WEB + '/#/t/TOKEN1');
    await p.click('text=Ya, pesanan untuk meja ini'); await p.waitForSelector('.kj-item');
    await add(p, 'Es Kopi Susu'); await add(p, 'Roti Bakar'); await toCart(p);
    await p.click('text=Kirim Pesanan');
    await p.getByRole('button', { name: 'Saya sudah bayar' }).waitFor({ timeout: 10000 });
    const code = await codeOf(p), o = await order(code);
    check('dinein total server = 40000 (tanpa biaya bawa pulang)', o.total_due_rp === 40000 && o.service_type === 'dine_in', `total=${o.total_due_rp} ${o.service_type} table=${o.table_id}`);
    await payAndVerify(p, code, 'dinein');
});

// 2. takeaway (+ biaya bawa pulang dari server, bukan klien)
await scenario('takeaway', async p => {
    await p.goto(WEB + '/#/t/TOKEN1');
    await p.click('text=Ya, pesanan untuk meja ini').catch(() => {}); await p.waitForSelector('.kj-item');
    await add(p, 'Roti Bakar'); await toCart(p);
    await p.click('text=Bawa pulang');
    await p.click('text=Kirim Pesanan');
    await p.getByRole('button', { name: 'Saya sudah bayar' }).waitFor({ timeout: 10000 });
    const code = await codeOf(p), o = await order(code);
    check('takeaway biaya + total', o.service_type === 'takeaway' && o.takeaway_fee_rp > 0 && o.total_due_rp === 18000 + o.takeaway_fee_rp, `fee=${o.takeaway_fee_rp} total=${o.total_due_rp}`);
    await payAndVerify(p, code, 'takeaway');
});

// 3. reserve: konfirmasi dapur lewat staf, satu baris tidak tersedia (pola handlers_reserve_test.go)
await scenario('reserve', async p => {
    await p.goto(WEB + '/#/reserve');
    await p.click('text=Ya, pesanan untuk meja ini').catch(() => {}); await p.waitForSelector('.kj-item');
    await add(p, 'Es Kopi Susu'); await add(p, 'Roti Bakar'); await toCart(p);
    await p.getByRole('button', { name: /Kirim|Pesan/ }).last().click();
    await p.waitForFunction(() => /P-\d+/.test(document.body.textContent), null, { timeout: 10000 });
    const code = await codeOf(p); let o = await order(code);
    check('reserve menunggu dapur, tanpa meja', o.order_status === 'awaiting_kitchen' && !o.table_id, `${o.order_status} table=${o.table_id}`);
    check('reserve belum ada tombol bayar', !(await text(p)).includes('Saya sudah bayar'));
    const roti = o.items.find(i => i.name === 'Roti Bakar');
    const c = await act(cashier, 'reserve.confirm', { order_id: o.order_id, expected_version: o.version, unavailable_item_ids: [roti.item_id] });
    check('reserve.confirm 200', c.status === 200, 'status ' + c.status);
    const stale = await act(cashier, 'reserve.confirm', { order_id: o.order_id, expected_version: o.version });
    check('reserve.confirm ulang ditolak 409', stale.status === 409, 'status ' + stale.status);
    await p.getByRole('button', { name: 'Saya sudah bayar' }).waitFor({ timeout: 20000 });
    o = await order(code);
    check('reserve total tanpa baris dibuang', o.total_due_rp === 22000 && o.removed_items?.length === 1, `total=${o.total_due_rp} removed=${o.removed_items?.length}`);
    await p.getByRole('button', { name: 'Saya sudah bayar' }).click();
    await sleep(1000);
    check('reserve verifikasi kasir', (await verify(await order(code), 'E2E-' + code)).status === 200);
    await p.waitForFunction(() => /Pembayaran lunas|Menunggu dilepas/.test(document.body.textContent), null, { timeout: 20000 });
    o = await order(code);
    check('reserve lunas menunggu rilis (tanpa nomor)', o.order_status === 'reserve_paid', o.order_status);
});

// 4. ketersediaan menu: katalog web berubah tanpa reload, kirim ditolak, pulih
await scenario('menu', async p => {
    await p.goto(WEB + '/#/t/TOKEN1');
    await p.click('text=Ya, pesanan untuk meja ini').catch(() => {}); await p.waitForSelector('.kj-item');
    const roti = (await catalog()).find(i => i.menu_id === 'M2');
    const t0 = Date.now();
    const r = await act(cashier, 'menu.set_availability', { menu_id: 'M2', available: false, expected_version: roti.version });
    check('menu.set_availability habis 200', r.status === 200, 'status ' + r.status);
    const card = p.locator('.kj-item', { has: p.getByRole('heading', { name: 'Roti Bakar' }) });
    await p.waitForFunction(() => [...document.querySelectorAll('.kj-item')].some(e => /Roti Bakar/.test(e.textContent) && /Habis/.test(e.textContent)), null, { timeout: 30000 }).then(
        () => check('web tampil Habis tanpa reload', true, `${Date.now() - t0} ms`), () => check('web tampil Habis tanpa reload', false, '>30 dtk'));
    check('tombol tambah hilang', await p.getByRole('button', { name: /Tambah Roti Bakar/ }).count() === 0);
    // pesan langsung lewat API juga ditolak
    const s = await j('POST', '/customer/sessions', { body: { table_id: 'T1' } });
    const oid = randomUUID();
    const o = await j('POST', '/customer/orders', { headers: { Cookie: s.headers.get('set-cookie').split(';')[0], 'X-CSRF-Token': s.data.csrf_token, 'Idempotency-Key': oid },
        body: { order_id: oid, service_type: 'dine_in', accepted_total_rp: 18000, items: [{ item_id: 'x1', menu_id: 'M2', quantity: 1 }] } });
    check('pesan menu habis ditolak server', o.status === 404 || o.status === 409 || o.status === 400, 'status ' + o.status);
    const back = (await catalog()).find(i => i.menu_id === 'M2');
    check('pulihkan tersedia', (await act(cashier, 'menu.set_availability', { menu_id: 'M2', available: true, expected_version: back.version })).status === 200);
});

// 5. 30 pesanan paralel (15 dine-in, 15 takeaway), tiap tamu sesi sendiri; semua diklaim lalu diverifikasi.
{
    const t0 = Date.now();
    const run = async i => {
        const s = await j('POST', '/customer/sessions', { body: { table_id: 'T1' } });
        const h = { Cookie: s.headers.get('set-cookie').split(';')[0], 'X-CSRF-Token': s.data.csrf_token };
        const oid = randomUUID(), take = i % 2 === 1;
        const o = await j('POST', '/customer/orders', { headers: { ...h, 'Idempotency-Key': oid },
            body: { order_id: oid, service_type: take ? 'takeaway' : 'dine_in', accepted_total_rp: 18000 + (take ? 2000 : 0), items: [{ item_id: 'p' + i, menu_id: 'M2', quantity: 1 }] } });
        if (o.status !== 200 && o.status !== 201) return { i, status: o.status, detail: o.detail };
        const dup = await j('POST', '/customer/orders', { headers: { ...h, 'Idempotency-Key': oid }, body: { order_id: oid, service_type: take ? 'takeaway' : 'dine_in', accepted_total_rp: 18000 + (take ? 2000 : 0), items: [{ item_id: 'p' + i, menu_id: 'M2', quantity: 1 }] } });
        const cl = await j('POST', `/customer/orders/${oid}/payment-claims`, { headers: h });
        return { i, status: o.status, code: o.data.order_code, dupCode: dup.data?.order_code, claim: cl.status };
    };
    const res = await Promise.all(Array.from({ length: 30 }, (_, i) => run(i)));
    const ok = res.filter(r => r.code);
    check('30 paralel: semua dibuat', ok.length === 30, `${ok.length}/30 ${JSON.stringify(res.filter(r => !r.code).slice(0, 3))}`);
    check('30 paralel: kode unik', new Set(ok.map(r => r.code)).size === ok.length);
    check('30 paralel: retry idempoten (kode sama)', ok.every(r => r.dupCode === r.code));
    check('30 paralel: klaim 200', ok.every(r => r.claim === 200), JSON.stringify([...new Set(ok.map(r => r.claim))]));
    const q = (await j('GET', '/staff/orders?status=awaiting_verification', { token: cashier })).data.items;
    const mine = new Set(ok.map(r => r.code));
    check('30 paralel: semua tampil di antrean verifikasi', q.filter(o => mine.has(o.order_code)).length === ok.length, `${q.filter(o => mine.has(o.order_code)).length}/30 dalam ${Date.now() - t0} ms`);
    const vs = await Promise.all(ok.map(async r => verify(await order(r.code), 'PAR-' + r.code)));
    check('30 paralel: verifikasi 200 semua', vs.every(v => v.status === 200), JSON.stringify([...new Set(vs.map(v => v.status))]));
    const queues = await Promise.all(ok.map(async r => (await order(r.code)).queue_number));
    check('30 paralel: nomor antrean unik tanpa lubang ganda', queues.every(n => n != null) && new Set(queues).size === 30, `${new Set(queues).size} unik`);
}

// 7. restart server di tengah sesi: pesanan tetap, kirim ulang idempoten, ACK aksi staf yang hilang dikirim ulang tanpa efek ganda.
{
    const s = await j('POST', '/customer/sessions', { body: { table_id: 'T1' } });
    const h = { Cookie: s.headers.get('set-cookie').split(';')[0], 'X-CSRF-Token': s.data.csrf_token };
    const oid = randomUUID(), body = { order_id: oid, service_type: 'dine_in', accepted_total_rp: 22000, items: [{ item_id: 'r1', menu_id: 'M1', quantity: 1 }] };
    const before = await j('POST', '/customer/orders', { headers: { ...h, 'Idempotency-Key': oid }, body });
    // ACK hilang: aksi staf yang sama (action_id sama) dikirim dua kali.
    const m1 = (await catalog()).find(i => i.menu_id === 'M1');
    const aid = randomUUID(), payload = { menu_id: 'M1', available: false, expected_version: m1.version };
    const send = () => j('POST', '/staff/actions', { token: cashier, body: { action_id: aid, type: 'menu.set_availability', payload, occurred_at: new Date().toISOString() } });
    const a1 = await send(), a2 = await send();
    const m1b = (await catalog()).find(i => i.menu_id === 'M1');
    check('ACK hilang: kirim ulang action_id sama sukses', a1.status === 200 && a2.status === 200, `${a1.status}/${a2.status}`);
    check('ACK hilang: efek sekali (versi naik 1, bukan 2)', m1b.version === m1.version + 1 && m1b.available === false, `v${m1.version}->v${m1b.version}`);
    const back = await act(cashier, 'menu.set_availability', { menu_id: 'M1', available: true, expected_version: m1b.version });
    check('ACK hilang: pulihkan tersedia', back.status === 200);
    // restart server uji (SERVER_PID dari run.sh), tunggu sehat.
    const t0 = Date.now();
    process.kill(Number(process.env.SERVER_PID), 'SIGTERM');
    await sleep(1500);
    const child = spawn(process.env.SERVER_BIN, [], { detached: true, stdio: 'ignore', env: process.env }); child.unref();
    writeFileSync(`${OUT}/server.pid`, String(child.pid));
    let up = false;
    for (let i = 0; i < 60 && !up; i++) { up = await fetch(API + '/healthz').then(r => r.ok, () => false); if (!up) await sleep(500); }
    check('restart: server naik lagi', up, `${Date.now() - t0} ms`);
    const login2 = await j('POST', '/staff/auth/login', { body: { username: 'cashier', password: 'secret' } });
    const tok2 = login2.data?.token;
    check('restart: login staf baru 200', login2.status === 200, 'status ' + login2.status);
    const old = await j('GET', '/staff/orders/' + before.data.order_code, { token: cashier });
    check('restart: token staf lama masih berlaku (sesi di DB)', old.status === 200, 'status ' + old.status);
    const after = await j('GET', '/staff/orders/' + before.data.order_code, { token: tok2 });
    check('restart: pesanan tetap, total sama', after.status === 200 && after.data?.total_due_rp === 22000, `status ${after.status} total=${after.data?.total_due_rp}`);
    const dup = await j('POST', '/customer/orders', { headers: { ...h, 'Idempotency-Key': oid }, body });
    check('restart: kirim ulang pesanan idempoten (kode sama)', dup.data?.order_code === before.data.order_code, `${before.data.order_code} vs ${dup.data?.order_code} status ${dup.status}`);
    const cl = await j('POST', `/customer/orders/${oid}/payment-claims`, { headers: h });
    const vr = await verify(await order(before.data.order_code), 'RST-' + before.data.order_code);
    check('restart: klaim + verifikasi setelah restart 200', cl.status === 200 && vr.status === 200, `${cl.status}/${vr.status}`);
    const list = (await j('GET', '/staff/transactions?limit=100&q=' + before.data.order_code, { token: tok2 })).data?.items ?? [];
    check('restart: tidak ada pesanan ganda', list.filter(o => o.order_code === before.data.order_code).length === 1);
    const a3 = await send();
    check('restart: ACK lama dikirim ulang setelah restart tetap tanpa efek ganda', a3.status === 200 && (await catalog()).find(i => i.menu_id === 'M1').available === true, 'status ' + a3.status);
}

// 8. backup lalu restore ke DB kosong lain (hanya bila run.sh diberi RESTORE_DATABASE_URL), bandingkan hitungan/uang.
if (process.env.OPS_BIN && process.env.RESTORE_DATABASE_URL) {
    const ops = (cmd, ...args) => execFileSync(process.env.OPS_BIN, [cmd, ...args], { env: process.env, encoding: 'utf8' });
    const env = { ...process.env, PGBIN: process.env.PGBIN || '/Library/PostgreSQL/16/bin' };
    process.env.PGBIN = env.PGBIN;
    try {
        const b = JSON.parse(ops('backup'));
        const file = `${process.env.BACKUP_DIR}/${b.manifest.file}`;
        ops('verify', file);
        const rs = JSON.parse(ops('restore', file));
        let rc = 0, out = '';
        try { out = ops('reconcile'); } catch (e) { rc = e.status; out = String(e.stdout); }
        const rep = JSON.parse(out || '{}');
        check('restore: reconcile tanpa selisih', rc === 0 && rep.differences == null, `exit ${rc} diff=${JSON.stringify(rep.differences)}`);
        check('restore: sync epoch baru', !!rs.new_sync_epoch);
        const c = rep.source?.counts ?? {};
        check('restore: hitungan order/payment sama', rep.source?.counts?.orders === rep.restored?.counts?.orders && c.orders > 0, `orders ${c.orders} payments ${c.payments}`);
        check('restore: uang sama', rep.source?.payments_rp === rep.restored?.payments_rp && rep.source?.ledger_in_rp === rep.restored?.ledger_in_rp, `payments_rp ${rep.source?.payments_rp}`);
    } catch (e) { check('restore: backup/verify/restore', false, String(e.message).split('\n')[0]); }
}

// 6. tutup sesi: stop pesanan -> web menolak -> hitung kas -> tutup
await scenario('tutup', async p => {
    await p.goto(WEB + '/#/t/TOKEN1');
    await p.click('text=Ya, pesanan untuk meja ini').catch(() => {}); await p.waitForSelector('.kj-item');
    await add(p, 'Roti Bakar'); await toCart(p);
    let ses = (await j('GET', '/staff/operational-sessions/current', { token: cashier })).data;
    const st = await act(cashier, 'session.stop_orders', { session_id: ses.session_id, expected_version: ses.version });
    check('stop_orders 200', st.status === 200, 'status ' + st.status);
    await p.click('text=Kirim Pesanan'); await sleep(1500);
    const t = await text(p);
    check('kirim setelah stop ditolak (tidak ada nomor pesanan baru)', !/Saya sudah bayar/.test(t));
    const status = (await j('GET', '/customer/service-status')).data;
    check('service-status tidak menerima pesanan', JSON.stringify(status).includes('false') || /stop|tutup|closed/i.test(JSON.stringify(status)), JSON.stringify(status));
    const cnt = await j('POST', '/staff/cash-counts', { token: cashier, body: { account_id: 'drawer', physical_amount_rp: 100000, difference_reason: 'e2e' } });
    const cur = (await j('GET', '/staff/operational-sessions/current', { token: cashier })).data;
    const closeBody = extra => ({ token: cashier, body: { final_count_id: cnt.data?.count_id, declared_paper_entries_complete: true, ...extra } });
    const url = `/staff/operational-sessions/${cur.session_id}/close`;
    // Reserve lunas yang belum diambil menahan penutupan: harus 409 dengan daftar, bukan sukses palsu.
    const blocked = await j('POST', url, closeBody());
    const untaken = blocked.data?.untaken_reserves ?? [];
    check('tutup ditahan reserve belum diambil (409 + daftar)', blocked.status === 409 && untaken.length === 1, `status ${blocked.status} reserve=${untaken.length}`);
    const cl = await j('POST', url, closeBody({ reserve_decisions: untaken.map(r => ({ order_id: r.order_id, reason: 'e2e tidak diambil' })) }));
    check('tutup dengan keputusan reserve 200', cl.status === 200, `status ${cl.status} ${JSON.stringify(cl).slice(0, 200)}`);
    const again = await j('POST', url, closeBody());
    check('tutup ulang tidak 5xx dan tidak sukses ganda', again.status >= 400 && again.status < 500, 'status ' + again.status);
    const svc = (await j('GET', '/customer/service-status')).data;
    check('setelah tutup web tidak menerima pesanan', svc.ordering_open === false, JSON.stringify(svc));
});

await browser.close();
console.log(failed ? `GAGAL: ${failed} cek` : 'SEMUA LULUS');
process.exit(failed ? 1 : 0);

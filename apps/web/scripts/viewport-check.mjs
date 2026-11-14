// Matriks layar pelanggan x lebar 320/360/390/412 dengan data ekstrem (nama 70 huruf tanpa spasi, harga Rp9.999.999, qty 99, catatan 200 huruf).
// Per layar x lebar diukur lewat DOM: overflow horizontal dokumen, elemen keluar viewport, teks terpotong, target sentuh < 44px, outline fokus.
// Jalankan (build + preview dulu, port bebas):
//   ./node_modules/.bin/vite build && ./node_modules/.bin/vite preview --host 127.0.0.1 --port 4191 --strictPort &
//   PLAYWRIGHT_CORE=<path playwright-core> CHROME=<path chromium> URL_BASE=http://127.0.0.1:4191 node scripts/viewport-check.mjs [filter-nama-layar]
// Exit code 1 bila ada yang gagal. VERBOSE=1 mencetak detail temuan untuk layar yang lulus juga.
import { createRequire } from 'node:module';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE);
const base = (process.env.URL_BASE || 'http://127.0.0.1:4173').replace(/\/$/, '');
const WIDTHS = [320, 360, 390, 412];
const only = process.argv[2];

// ---- Data ekstrem ----
const U70 = 'M'.repeat(70);
const LONG = 'Es Kopi Susu Gula Aren Oat Dingin Spesial Edisi Terbatas Ukuran Besar Dengan Tambahan Banyak Sekali';
const NOTE = 'Tolong jangan terlalu manis dan es sedikit saja, '.repeat(5).slice(0, 200);
const NOTE_U = 'x'.repeat(100);
const TABLE = 'Meja VIP Teras Belakang Lantai Dua Dekat Jendela Besar';
const MERCHANT = 'KAFE-THE-KUJIE-CABANG-UTAMA-PT-MAJU-JAYA-SEJAHTERA-ABADI-SELAMANYA';
const CODE = 'P-99999'; // format server: P-%05d (order.go NextOrderCode), nowrap disengaja
const BIG = 9999999;
const opt = (id, name, price_rp = 0) => ({ option_id: id, name, price_rp, active: true });
const catalog = {
    categories: [{ category_id: 'c1', name: 'Kopi', active: true }, { category_id: 'c2', name: 'Kategori ' + 'Panjang'.repeat(6), active: true }, { category_id: 'c3', name: U70, active: true }],
    items: [
        { menu_id: 'u70', category_id: 'c1', name: U70, description: '', image_url: '', price_rp: BIG, active: true, available: true, option_group_ids: [] },
        { menu_id: 'long', category_id: 'c1', name: LONG, description: 'Deskripsi panjang ' + 'sekali '.repeat(25) + U70, image_url: '', price_rp: BIG, active: true, available: true, option_group_ids: ['g1', 'g2'] },
        { menu_id: 'optu', category_id: 'c1', name: 'Teh', description: '', image_url: '', price_rp: 12000, active: true, available: true, option_group_ids: ['g1'] },
        { menu_id: 'sold', category_id: 'c2', name: U70 + ' habis', description: '', image_url: '', price_rp: BIG, active: true, available: false, option_group_ids: [] },
        { menu_id: 'ok', category_id: 'c2', name: 'Roti', description: 'Hangat', image_url: '', price_rp: 15000, active: true, available: true, option_group_ids: [] },
    ],
    option_groups: [
        { group_id: 'g1', name: 'Pilihan ' + U70, min: 1, max: 1, required: true, options: [opt('o1', U70, BIG), opt('o2', 'Opsi dengan nama yang panjang sekali supaya membungkus ke baris berikutnya', 2500), opt('o3', 'Biasa')] },
        { group_id: 'g2', name: 'Tambahan', min: 0, max: 3, required: false, options: [opt('o4', 'Extra shot'), opt('o5', U70.toLowerCase(), 3000)] },
    ],
};
const line = (id, name, qty, price, notes = '', options = [], n = 1) => ({ item_id: 'i' + n, menu_id: id, name, quantity: qty, notes, options: options.map(([group_id, option_id, name]) => ({ group_id, option_id, name, price_rp: 0 })), unit_price_rp: price, line_total_rp: price * qty });
const lines = [line('u70', U70, 99, BIG, NOTE, [], 1), line('long', LONG, 3, BIG, NOTE_U, [['g1', 'o1', U70], ['g2', 'o5', U70.toLowerCase()]], 2)];
const total = lines.reduce((s, l) => s + l.line_total_rp, 0);
const mkOrder = (o = {}) => ({
    order_id: 'ord-1', order_code: CODE, service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: total + 2000, remaining_due_rp: total + 2000, queue_number: null,
    checkout: { started_at: new Date(Date.now() - 60000).toISOString(), deadline_at: new Date(Date.now() + 14 * 60000).toISOString() }, items: lines, takeaway_fee_rp: 2000,
    payment_instructions: { merchant_name: MERCHANT, qr_url: '/qr-test.svg' }, fulfillment: [], ...o,
});
const cartLine = (id, name, quantity, unit_price, notes, options = []) => ({ menu_item_id: id, name, quantity, unit_price, notes, options: options.map(([group_id, option_id]) => ({ group_id, option_id })) });
const cart = [cartLine('u70', U70, 99, BIG, NOTE), cartLine('long', LONG, 3, BIG + 3000, NOTE_U, [['g1', 'o1'], ['g2', 'o5']]), cartLine('sold', U70 + ' habis', 1, BIG, ''), cartLine('ok', 'Roti', 1, 15000, '')];
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="240" height="240"><rect width="240" height="240" fill="#222"/></svg>';

// ---- Skenario: hash, storage sesi, order untuk API, langkah lanjutan ----
const confirmed = { 'thekujie:confirmed': 'demo' };
const cartOf = items => JSON.stringify({ v: 1, items });
const withOrder = (o, extra = {}) => ({ hash: '#/t/demo', session: { ...confirmed, 'thekujie:order': JSON.stringify(o) }, orders: [o], wait: '.kpay-page, .ko-view', ...extra });
const scenarios = {
    'konfirmasi-meja': { hash: '#/t/demo', wait: '#tc-title', orders: [mkOrder()] },
    'katalog': { hash: '#/t/demo', session: confirmed, wait: '.kj-item' },
    'katalog-tutup': { hash: '#/t/demo', session: confirmed, wait: '.kj-item', closed: true },
    'popup-opsi': { hash: '#/t/demo', session: confirmed, wait: '.kj-item', step: async p => { await p.click('[aria-label="Tambah ' + LONG + '"]'); await p.waitForSelector('#kp-title'); await p.fill('#kp-notes', NOTE); await p.click('.kp-plus'); } },
    'keranjang-makan-di-sini': { hash: '#/t/demo/cart', session: { ...confirmed, 'thekujie:cart': cartOf(cart) }, wait: '.kc-page' },
    'keranjang-bawa-pulang': { hash: '#/t/demo/cart', session: { ...confirmed, 'thekujie:cart': cartOf(cart.slice(0, 2)) }, wait: '.kc-page', step: async p => { await p.click('.kc-service button:nth-child(2)'); } },
    'keranjang-hapus-dialog': { hash: '#/t/demo/cart', session: { ...confirmed, 'thekujie:cart': cartOf(cart) }, wait: '.kc-page', step: async p => { await p.click('.kc-remove'); await p.waitForSelector('#kc-delete-title'); } },
    'keranjang-kosong': { hash: '#/t/demo/cart', session: confirmed, wait: '.kc-page' },
    'keranjang-tutup': { hash: '#/t/demo/cart', session: { ...confirmed, 'thekujie:cart': cartOf(cart) }, wait: '.kc-page', closed: true },
    'keranjang-reserve': { hash: '#/reserve/cart', session: { 'thekujie:cart': cartOf(cart.slice(0, 2)) }, wait: '.kc-page' },
    'qris-bayar': withOrder(mkOrder()),
    'qris-bayar-bawa-pulang': withOrder(mkOrder({ service_type: 'takeaway' })),
    'qris-sebagian': withOrder(mkOrder({ payment_status: 'partial', remaining_due_rp: BIG })),
    'qris-not_found': withOrder(mkOrder({ order_status: 'awaiting_verification', payment_status: 'not_found' })),
    'qris-tanpa-instruksi': withOrder(mkOrder({ payment_instructions: null })),
    'verifikasi': withOrder(mkOrder({ order_status: 'awaiting_verification', payment_status: 'unpaid' })),
    'verifikasi-late_arrival': withOrder(mkOrder({ order_status: 'awaiting_verification', payment_status: 'late_arrival' })),
    'menunggu-dapur': withOrder(mkOrder({ service_type: 'reserve', order_status: 'awaiting_kitchen' })),
    'kedaluwarsa': withOrder(mkOrder({ order_status: 'expired' })),
    'kedaluwarsa-dialog-terlambat': withOrder(mkOrder({ order_status: 'expired' }), { step: async p => { await p.click('.kpay-late-help'); await p.waitForSelector('#kpay-late-title'); } }),
    'dibatalkan': withOrder(mkOrder({ order_status: 'cancelled', cancel_reason: 'Alasan ' + U70 + ' dan penjelasan panjang dari kasir yang membungkus.' })),
    'antrean-lunas': withOrder(mkOrder({ order_status: 'queued', payment_status: 'verified', queue_number: 9999, receipt: { available: true }, refund: { status: 'pending', total_rp: BIG, paid_rp: BIG, pending_rp: BIG }, fulfillment: [{ required_qty: 99, produced_qty: 50, delivered_qty: 10 }] })),
    'pesanan-saya': { hash: '#/t/demo/orders', session: confirmed, wait: '.ko-list-card', orders: [mkOrder(), mkOrder({ order_id: 'o2', order_status: 'expired' }), mkOrder({ order_id: 'o3', order_status: 'awaiting_verification', payment_status: 'not_found' }), mkOrder({ order_id: 'o4', order_status: 'queued', payment_status: 'verified', queue_number: 9999 }), mkOrder({ order_id: 'o5', order_status: 'awaiting_verification', payment_status: 'late_arrival' })] },
};

// ---- Pengukuran di halaman ----
const measure = () => {
    const vw = window.innerWidth, out = { overflow: document.documentElement.scrollWidth - vw, offscreen: [], clipped: [], small: [] };
    const desc = el => el.tagName.toLowerCase() + (el.className && typeof el.className === 'string' ? '.' + el.className.trim().split(/\s+/)[0] : '') + '"' + (el.textContent || el.getAttribute('aria-label') || '').trim().slice(0, 18) + '"';
    const shown = el => { const s = getComputedStyle(el); const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none'; };
    const all = [...document.body.querySelectorAll('*')].filter(shown);
    const clips = el => getComputedStyle(el).overflowX !== 'visible';
    // Scroller horizontal yang disengaja (daftar putih). overflow-y:auto memaksa overflow-x:auto, jadi computed style saja tidak bisa membedakan.
    const scroller = el => el.matches('.kj-cats');
    for (const el of all) {
        const r = el.getBoundingClientRect();
        let left = r.left, right = r.right, inScroller = false;
        for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) if (clips(a)) { if (scroller(a)) inScroller = true; const ar = a.getBoundingClientRect(); left = Math.max(left, ar.left); right = Math.min(right, ar.right); }
        // Elemen di dalam scroller horizontal yang disengaja tidak dihitung; elemen yang dipotong ancestor tak terlihat (right<=left) dihitung lewat pemeriksaan teks terpotong.
        if (!inScroller && (right > vw + 0.5 || left < -0.5)) out.offscreen.push(desc(el) + ' ' + Math.round(r.left) + '..' + Math.round(r.right));
        const s = getComputedStyle(el);
        if (clips(el) && !scroller(el) && s.textOverflow !== 'ellipsis' && !['IMG', 'INPUT', 'TEXTAREA', 'DIALOG', 'SELECT'].includes(el.tagName)) {
            // Teks (bukan gambar dekoratif) yang melewati kotak elemen pemotong; teks di dalam scroller horizontal dikecualikan.
            const er = el.getBoundingClientRect(), walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
            for (let n; (n = walker.nextNode());) {
                if (!n.textContent.trim() || n.parentElement.closest('svg')) continue;
                let skip = false;
                for (let a = n.parentElement; a && a !== el; a = a.parentElement) if (scroller(a) || getComputedStyle(a).display === 'none') skip = true;
                if (skip) continue;
                const rg = document.createRange(); rg.selectNodeContents(n);
                const tr = rg.getBoundingClientRect();
                if (tr.width > 0 && (tr.right > er.right + 1 || tr.left < er.left - 1)) { out.clipped.push('"' + n.textContent.trim().slice(0, 14) + '" ' + desc(n.parentElement).split('"')[0] + ' dalam ' + desc(el).split('"')[0] + ' ' + Math.round(tr.right) + '>' + Math.round(er.right)); break; }
            }
        }
    }
    for (const el of all) {
        if (!el.matches('button, a[href], input:not([type=hidden]), textarea, select, summary')) continue;
        const t = el.matches('input[type=radio], input[type=checkbox]') ? el.closest('label') || el : el;
        const r = t.getBoundingClientRect();
        if (t.tagName === 'A' && getComputedStyle(t).display === 'inline') continue; // tautan dalam teks dikecualikan (WCAG 2.5.8)
        if (r.height < 43.5 || (t.tagName !== 'A' && r.width < 43.5)) out.small.push(desc(t) + ' ' + Math.round(r.width) + 'x' + Math.round(r.height));
    }
    return out;
};
const focusProbe = async page => {
    const bad = [];
    await page.evaluate(() => { document.activeElement?.blur?.(); window.scrollTo(0, 0); });
    for (let i = 0; i < 40; i++) {
        await page.keyboard.press('Tab');
        const r = await page.evaluate(() => { const el = document.activeElement; if (!el || el === document.body) return null; const s = getComputedStyle(el); return { id: el.tagName.toLowerCase() + '.' + (el.className || '').toString().split(' ')[0] + ' "' + (el.getAttribute('aria-label') || el.textContent || '').trim().slice(0, 16) + '"', vis: el.matches(':focus-visible'), ok: (s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) > 0) || s.boxShadow !== 'none' }; });
        if (!r) break;
        if (!r.vis || !r.ok) bad.push(r.id);
    }
    return bad;
};

const browser = await chromium.launch({ executablePath: process.env.CHROME });
const rows = [];
let failed = 0;
for (const [name, sc] of Object.entries(scenarios)) {
    if (only && !name.includes(only)) continue;
    const cells = [];
    for (const width of WIDTHS) {
        const ctx = await browser.newContext({ viewport: { width, height: 740 }, reducedMotion: 'reduce' });
        const page = await ctx.newPage();
        const errors = [];
        page.on('pageerror', e => errors.push(String(e).slice(0, 80)));
        await page.addInitScript(([s]) => { for (const [k, v] of Object.entries(s || {})) sessionStorage.setItem(k, v); }, [sc.session || {}]);
        await page.route(base + '/qr-test.svg', r => r.fulfill({ contentType: 'image/svg+xml', body: SVG }));
        await page.route('**/api/v1/customer/**', route => {
            const path = new URL(route.request().url()).pathname.replace('/api/v1/customer', '');
            const orders = sc.orders || [];
            const data = path === '/catalog' ? catalog
                : path.startsWith('/table-contexts') ? { table: { table_id: 'T1', name: TABLE, code: 'demo', active: true }, confirm_required: true }
                : path === '/service-status' ? { ordering_open: !sc.closed, status: sc.closed ? 'closed' : 'active_accepting', takeaway_fee_rp: 2000 }
                : path === '/orders' ? { items: orders }
                : /^\/orders\/[^/]+\/receipt$/.test(path) ? { payments: [{ method: 'qris', amount_rp: BIG, verified_at: new Date().toISOString() }] }
                : path.startsWith('/orders/') ? orders.find(o => path.includes(o.order_id)) || orders[0]
                : {};
            route.fulfill({ contentType: 'application/json', body: JSON.stringify({ data }) });
        });
        let res;
        try {
            await page.goto(base + '/' + sc.hash);
            await page.waitForSelector(sc.wait, { timeout: 8000 });
            if (sc.step) await sc.step(page);
            await page.waitForTimeout(400);
            const m = await page.evaluate(measure);
            const focus = await focusProbe(page);
            const probs = [];
            if (m.overflow > 0) probs.push('overflow+' + m.overflow);
            if (m.offscreen.length) probs.push('offscreen:' + m.offscreen.slice(0, 4).join('; '));
            if (m.clipped.length) probs.push('terpotong:' + m.clipped.slice(0, 4).join('; '));
            if (m.small.length) probs.push('<44px:' + [...new Set(m.small)].slice(0, 5).join('; '));
            if (focus.length) probs.push('fokus:' + [...new Set(focus)].slice(0, 4).join('; '));
            if (errors.length) probs.push('jserror:' + errors[0]);
            res = { ok: probs.length === 0, why: probs.join(' | ') };
        } catch (e) { res = { ok: false, why: 'tak tercapai: ' + String(e.message).split('\n')[0] }; }
        if (!res.ok) failed++;
        cells.push(res.ok ? 'ok' : 'GAGAL');
        if (!res.ok || process.env.VERBOSE) console.log('  [' + name + ' @' + width + '] ' + res.why);
        await ctx.close();
    }
    rows.push([name, ...cells]);
}
await browser.close();
const pad = (s, n) => String(s).padEnd(n);
console.log('\n' + pad('layar', 32) + WIDTHS.map(w => pad(w, 7)).join(''));
for (const r of rows) console.log(pad(r[0], 32) + r.slice(1).map(c => pad(c, 7)).join(''));
console.log(failed ? '\n' + failed + ' sel gagal' : '\nsemua lulus');
process.exit(failed ? 1 : 0);

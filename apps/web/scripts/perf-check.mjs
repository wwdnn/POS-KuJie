// QA web nyata: server asli + Chromium dengan throttling. Mengukur LCP, CLS, INP, lalu alur pesan sampai bayar,
// offline saat kirim, dan keyboard. Data: scripts/perf-seed.sql. Jalankan seperti viewport-check.mjs.
// Server dan DB: tes server menghapus data, jalankan psql -f scripts/perf-seed.sql sebelum ini.
//   URL=http://localhost:4173/#/t/perf-token PLAYWRIGHT_CORE=... CHROME=... node scripts/perf-check.mjs
import { createRequire } from 'node:module';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE);
const url = process.env.URL || 'http://localhost:4173/#/t/perf-token';
const browser = await chromium.launch({ executablePath: process.env.CHROME });
// M1 punya grup opsi (dialog). Nama persis supaya tidak ikut M10 dst.
const card = page => page.locator('.kj-item', { has: page.getByRole('heading', { name: 'Menu uji nomor 1', exact: true }) });
const BUDGET = { lcp: 2500, cls: 0.1, inp: 200 };
const profiles = { 'Slow 4G + CPU 4x': { latency: 150, down: 1.6e6 / 8, up: 750e3 / 8, cpu: 4 }, 'Tanpa throttling': null };
let failed = 0;
const observe = () => {
    window.__m = { lcp: 0, cls: 0, inp: 0 };
    new PerformanceObserver(l => { for (const e of l.getEntries()) window.__m.lcp = e.startTime; }).observe({ type: 'largest-contentful-paint', buffered: true });
    new PerformanceObserver(l => { for (const e of l.getEntries()) if (!e.hadRecentInput) window.__m.cls += e.value; }).observe({ type: 'layout-shift', buffered: true });
    new PerformanceObserver(l => { for (const e of l.getEntries()) if (e.interactionId) window.__m.inp = Math.max(window.__m.inp, e.duration); }).observe({ type: 'event', durationThreshold: 16, buffered: true });
};
const RUNS = 5;
for (const [name, profile] of Object.entries(profiles)) for (let run = 1; run <= RUNS; run++) {
    const context = await browser.newContext({ viewport: { width: 390, height: 780 }, deviceScaleFactor: 3, hasTouch: true, isMobile: true });
    const page = await context.newPage();
    const cdp = await context.newCDPSession(page);
    if (profile) {
        await cdp.send('Network.enable');
        await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: profile.latency, downloadThroughput: profile.down, uploadThroughput: profile.up });
        await cdp.send('Emulation.setCPUThrottlingRate', { rate: profile.cpu });
    }
    await page.addInitScript(observe);
    await page.goto(url);
    await page.click('text=Ya, pesanan untuk meja ini');
    await page.waitForSelector('.kj-item');
    await page.waitForTimeout(500);
    // alur interaksi: filter, buka opsi, tambah, keranjang
    await page.locator('input[type=search]').pressSequentially('nomor 1', { delay: 30 });
    await page.waitForTimeout(300);
    await card(page).getByRole('button', { name: 'Tambah Menu uji nomor 1' }).click();
    await page.waitForSelector('dialog[open]');
    await page.waitForTimeout(300);
    const m = await page.evaluate(() => window.__m);
    const ok = m.lcp <= BUDGET.lcp && m.cls <= BUDGET.cls && m.inp <= BUDGET.inp;
    if (!ok) failed++;
    console.log(name, 'run', run, ok ? 'ok' : 'GAGAL', JSON.stringify({ lcp: Math.round(m.lcp), cls: +m.cls.toFixed(4), inp: Math.round(m.inp) }), 'batas', JSON.stringify(BUDGET));
    await context.close();
}
// alur lengkap + offline + keyboard
const context = await browser.newContext({ viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true });
const page = await context.newPage();
const logs = [];
// 401 (belum ada sesi) dan putus jaringan disengaja oleh alur ini; sisanya galat sungguhan.
page.on('console', m => { if (m.type() === 'error' && !/401|ERR_INTERNET_DISCONNECTED/.test(m.text())) logs.push(m.text()); });
page.on('pageerror', e => logs.push(String(e)));
await page.goto(url);
await page.waitForSelector('text=Ya, pesanan untuk meja ini');
await page.keyboard.press('Tab');
const focusVisible = await page.evaluate(() => document.activeElement?.tagName);
await page.click('text=Ya, pesanan untuk meja ini');
await page.waitForSelector('.kj-item');
const photoFallback = await page.evaluate(() => document.querySelectorAll('.menu-image').length > 0);
await card(page).getByRole('button', { name: 'Tambah Menu uji nomor 1' }).click();
await page.waitForSelector('dialog[open]');
await page.keyboard.press('Escape');
const closedByEscape = await page.evaluate(() => !document.querySelector('dialog[open]'));
const results = { focusVisible, photoFallback, closedByEscape };
await card(page).getByRole('button', { name: 'Tambah Menu uji nomor 1' }).click();
await page.waitForSelector('dialog[open]');
await page.click('dialog[open] input[type=radio] >> nth=0');
await page.click('dialog[open] button:has-text("Tambah ke keranjang")');
await page.click('text=Lihat keranjang');
await page.waitForSelector('text=Kirim Pesanan');
// offline saat kirim: pesan harus bilang belum pasti dan keranjang tetap
await context.setOffline(true);
await page.click('text=Kirim Pesanan');
await page.waitForSelector('text=Coba kirim lagi');
results.offlineKeepsCart = await page.evaluate(() => document.body.textContent.includes('Hasil kirim belum pasti'));
await context.setOffline(false);
await page.click('text=Coba kirim lagi');
await page.getByRole('button', { name: 'Saya sudah bayar' }).waitFor({ timeout: 10000 });
results.payPage = await page.evaluate(() => ({ amount: !!document.querySelector('.kpay-amount'), timer: !!document.querySelector('[role=timer]'), qrisNote: document.body.textContent.includes('QRIS belum tersedia') }));
await page.reload();
await page.getByRole('button', { name: 'Saya sudah bayar' }).waitFor({ timeout: 10000 }).catch(() => { results.reloadLost = true; });
await page.goto(url.replace(/#.*/, '#/t/perf-token/orders'));
await page.waitForSelector('.ko-list-order');
results.ordersText = (await page.textContent('.ko-list-order')).replace(/\s+/g, ' ').slice(0, 160);
results.consoleErrors = logs;
console.log(JSON.stringify(results, null, 1));
if (results.consoleErrors.length || !results.closedByEscape || results.reloadLost || results.focusVisible === 'BODY') failed++;
await browser.close();
process.exit(failed ? 1 : 0);

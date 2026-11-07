// Matriks viewport 320/360/390/412: tanpa overflow horizontal, target sentuh >= 44px, fokus terlihat.
// Jalankan: pnpm build && pnpm preview --port 4173 &, lalu
//   PLAYWRIGHT_CORE=<path playwright-core> CHROME=<path chrome> node scripts/viewport-check.mjs
import { createRequire } from 'node:module';
const { chromium } = createRequire(import.meta.url)(process.env.PLAYWRIGHT_CORE);
const url = process.env.URL || 'http://localhost:4173/#/t/demo';
const browser = await chromium.launch({ executablePath: process.env.CHROME });
let failed = 0;
for (const width of [320, 360, 390, 412]) {
    const page = await browser.newPage({ viewport: { width, height: 740 } });
    await page.route('**/api/v1/customer/**', route => {
        const path = new URL(route.request().url()).pathname;
        const data = path.endsWith('/catalog') ? { categories: [{ category_id: 'c', name: 'Kopi', active: true }], items: [{ menu_id: 'm', category_id: 'c', name: 'Latte Susu Oat Dingin Panjang Sekali Namanya', price_rp: 25000, active: true, available: true, option_group_ids: [] }, { menu_id: 'n', category_id: 'c', name: 'Teh', price_rp: 12000, active: true, available: false, option_group_ids: [] }], option_groups: [] }
            : path.includes('table-contexts') ? { table: { table_id: 'T1', name: 'Meja 1', code: 'demo', active: true }, confirm_required: true }
            : path.endsWith('/service-status') ? { ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 } : {};
        route.fulfill({ contentType: 'application/json', body: JSON.stringify({ data }) });
    });
    await page.goto(url);
    await page.waitForSelector('text=Ya, pesanan untuk meja ini');
    await page.click('text=Ya, pesanan untuk meja ini');
    await page.waitForSelector('.menu-card');
    const result = await page.evaluate(() => {
        const small = [...document.querySelectorAll('button, a[href], input')].filter(el => { const r = el.getBoundingClientRect(); return r.width > 0 && (r.height < 43.5 || (el.tagName !== 'A' && r.width < 43.5)); }).map(el => el.textContent.trim().slice(0, 20) + ' ' + Math.round(el.getBoundingClientRect().width) + 'x' + Math.round(el.getBoundingClientRect().height));
        return { overflow: document.documentElement.scrollWidth - window.innerWidth, small };
    });
    await page.keyboard.press('Tab');
    const outline = await page.evaluate(() => getComputedStyle(document.activeElement).outlineStyle);
    const ok = result.overflow <= 0 && result.small.length === 0 && outline !== 'none';
    if (!ok) failed++;
    console.log(width, ok ? 'ok' : 'GAGAL', JSON.stringify({ ...result, outline }));
    await page.close();
}
await browser.close();
process.exit(failed ? 1 : 0);

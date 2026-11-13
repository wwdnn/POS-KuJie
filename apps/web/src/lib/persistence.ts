import { MAX_NOTES, MAX_QUANTITY, type Cart } from '@/lib/cart';
// Penyimpanan sesi tab: hanya pesanan aktif. Storage rusak atau diblokir tidak boleh menjatuhkan halaman.
const ORDER = 'thekujie:order';
export function loadJSON<T>(key: string = ORDER): T | null {
    try { return JSON.parse(sessionStorage.getItem(key) || 'null') as T | null; } catch { return null; }
}
export function saveOrder(order: unknown | null): void {
    try { if (order) sessionStorage.setItem(ORDER, JSON.stringify(order)); else sessionStorage.removeItem(ORDER); } catch { /* storage penuh atau diblokir */ }
}
export function loadConfirmed(token: string): boolean {
    try { return sessionStorage.getItem('thekujie:confirmed') === token; } catch { return false; }
}
export function saveConfirmed(token: string): void {
    try { sessionStorage.setItem('thekujie:confirmed', token); } catch { /* sama */ }
}

// Draf keranjang: envelope berversi. Versi lain atau bentuk rusak dibuang, bukan ditebak.
const CART = 'thekujie:cart';
export const CART_VERSION = 1;
export type CartLoad = { cart: Cart; discarded: boolean };
function validLine(x: unknown): x is Cart[number] {
    const r = x as Record<string, unknown>;
    return typeof r === 'object' && r !== null && typeof r.menu_item_id === 'string' && typeof r.name === 'string'
        && Number.isInteger(r.unit_price) && Number.isInteger(r.quantity) && (r.quantity as number) >= 1 && (r.quantity as number) <= MAX_QUANTITY
        && typeof r.notes === 'string' && r.notes.length <= MAX_NOTES
        && Array.isArray(r.options) && r.options.every(o => typeof o?.group_id === 'string' && typeof o?.option_id === 'string');
}
export function loadCart(): CartLoad {
    let raw: string | null = null;
    try { raw = sessionStorage.getItem(CART); } catch { return { cart: [], discarded: false }; }
    if (raw === null) return { cart: [], discarded: false };
    try {
        const env = JSON.parse(raw) as { v?: number; items?: unknown[] };
        if (env.v === CART_VERSION && Array.isArray(env.items) && env.items.every(validLine)) return { cart: env.items as Cart, discarded: false };
    } catch { /* jatuh ke discard */ }
    saveCart([]);
    return { cart: [], discarded: true };
}
export function saveCart(cart: Cart): void {
    try { if (cart.length) sessionStorage.setItem(CART, JSON.stringify({ v: CART_VERSION, items: cart })); else sessionStorage.removeItem(CART); } catch { /* sama */ }
}

// Pesanan yang sedang dikirim: ID tetap dipakai ulang setelah reload sampai server memastikan hasilnya.
const PENDING = 'thekujie:pending-order';
export function loadPending<T>(): T | null { return loadJSON<T>(PENDING); }
export function savePending(order: unknown | null): void {
    try { if (order) sessionStorage.setItem(PENDING, JSON.stringify(order)); else sessionStorage.removeItem(PENDING); } catch { /* sama */ }
}

// Reserve: dapur boleh membuang baris yang tidak tersedia. Server tidak mengembalikan baris itu ke pelanggan,
// jadi isi pesanan saat masih awaiting_kitchen diingat di tab ini dan dibandingkan setelah dikonfirmasi.
const KITCHEN = 'thekujie:kitchen-snapshot';
type Lines = NonNullable<import('./api').Order['items']>;
export function rememberKitchen(order: { order_id: string; order_status: string; items?: Lines }): void {
    if (order.order_status !== 'awaiting_kitchen') return;
    try {
        const all = JSON.parse(sessionStorage.getItem(KITCHEN) || '{}') as Record<string, Lines>;
        all[order.order_id] = order.items ?? [];
        sessionStorage.setItem(KITCHEN, JSON.stringify(all));
    } catch { /* sama */ }
}
export function removedFor(order: { order_id: string; service_type: string; order_status: string; items?: Lines }): Lines {
    if (order.service_type !== 'reserve' || order.order_status === 'awaiting_kitchen') return [];
    try {
        const before = (JSON.parse(sessionStorage.getItem(KITCHEN) || '{}') as Record<string, Lines>)[order.order_id] ?? [];
        const kept = new Set((order.items ?? []).map(line => line.item_id));
        return before.filter(line => !kept.has(line.item_id));
    } catch { return []; }
}

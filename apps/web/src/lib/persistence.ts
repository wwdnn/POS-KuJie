import { MAX_NOTES, MAX_QUANTITY, type Cart } from '@/lib/cart';
// Penyimpanan sesi tab: hanya pesanan aktif dan token meja. Storage rusak atau diblokir tidak boleh menjatuhkan halaman.
const ORDER = 'thekujie:order';
const TABLE = 'thekujie:table-token';
export function loadJSON<T>(key: string = ORDER): T | null {
    try { return JSON.parse(sessionStorage.getItem(key) || 'null') as T | null; } catch { return null; }
}
export function saveOrder(order: unknown | null): void {
    try { if (order) sessionStorage.setItem(ORDER, JSON.stringify(order)); else sessionStorage.removeItem(ORDER); } catch { /* storage penuh atau diblokir */ }
}
export function saveTableToken(token: string): void {
    try { sessionStorage.setItem(TABLE, token); } catch { /* sama */ }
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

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

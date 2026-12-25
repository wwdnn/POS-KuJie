export type Route = { token?: string; cart: boolean; orders?: boolean; reserve?: boolean; error?: string };
export const RESERVE_TOKEN = 'reserve';
export function parseRoute(hash: string): Route {
    const reserve = /^#\/reserve(\/cart|\/orders)?$/.exec(hash);
    if (reserve) return { token: RESERVE_TOKEN, cart: reserve[1] === '/cart', reserve: true, ...(reserve[1] === '/orders' ? { orders: true } : {}) };
    const match = /^#\/t\/([^/]+)(\/cart|\/orders)?$/.exec(hash);
    if (!match) return { cart: false, error: 'Kode QR meja tidak ditemukan. Silakan hubungi staf.' };
    try {
        const token = decodeURIComponent(match[1]);
        if (!token.trim()) throw new Error();
        return { token, cart: match[2] === '/cart', ...(match[2] === '/orders' ? { orders: true } : {}) };
    } catch {
        return { cart: false, error: 'Kode QR meja tidak valid. Silakan hubungi staf.' };
    }
}
export const menuHref = (token: string, reserve = false) => reserve ? '#/reserve' : '#/t/' + encodeURIComponent(token);

/** Back in-app: ganti entri riwayat (bukan tambah) supaya tombol back browser tidak berputar. */
export const replaceHash = (hash: string) => { window.location.replace(hash); };
export const BACK_EVENT = 'kujie:back';
/** Layar pesanan dipilih lewat state, hash tetap #/orders: back ke hash yang sama tidak memicu hashchange, jadi kabari MenuPage lewat event. */
export const goBack = (e: Event) => { e.preventDefault(); window.dispatchEvent(new Event(BACK_EVENT)); replaceHash((e.currentTarget as HTMLAnchorElement).getAttribute('href') ?? '#/'); };

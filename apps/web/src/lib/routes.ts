export type Route = { token?: string; cart: boolean; orders?: boolean; error?: string };
export function parseRoute(hash: string): Route {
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
export const menuHref = (token: string) => '#/t/' + encodeURIComponent(token);

import { useEffect, useState } from 'preact/hooks';
import { MenuPage } from '@/pages/MenuPage';
import { type Cart } from '@/lib/cart';

export function parseRoute(hash: string): { token?: string; cart: boolean; orders?: boolean; error?: string } {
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
export function App() {
    const [hash, setHash] = useState(window.location.hash);
    const [cart, setCart] = useState<Cart>([]);
    useEffect(() => {
        const update = () => setHash(window.location.hash);
        window.addEventListener('hashchange', update);
        return () => window.removeEventListener('hashchange', update);
    }, []);
    const route = parseRoute(hash);
    return route.error ? <div class="error-page"><h1>Meja tidak ditemukan</h1><p>{route.error}</p></div> : <MenuPage token={route.token!} showCart={route.cart} showOrders={route.orders} cart={cart} setCart={setCart} />;
}

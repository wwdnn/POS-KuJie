import { useEffect, useState } from 'preact/hooks';
import { MenuPage } from '@/pages/MenuPage';
import { type Cart } from '@/lib/cart';
import { loadCart, saveCart } from '@/lib/persistence';
import { parseRoute } from '@/lib/routes';

export { parseRoute };
export function App() {
    const [hash, setHash] = useState(window.location.hash);
    const [loaded] = useState(loadCart);
    const [cart, setCart] = useState<Cart>(loaded.cart);
    useEffect(() => { saveCart(cart); }, [cart]);
    useEffect(() => {
        const update = () => setHash(window.location.hash);
        window.addEventListener('hashchange', update);
        return () => window.removeEventListener('hashchange', update);
    }, []);
    const route = parseRoute(hash);
    return route.error ? <div class="error-page"><h1>Meja tidak ditemukan</h1><p>{route.error}</p></div> : <MenuPage token={route.token!} reserve={route.reserve} showCart={route.cart} showOrders={route.orders} cart={cart} setCart={setCart} cartDiscarded={loaded.discarded} />;
}

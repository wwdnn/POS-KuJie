import { act, cleanup, render, screen } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, type MenuItem } from '@/lib/api';
import type { Cart } from '@/lib/cart';
import { MenuPage } from './MenuPage';

const item = (status: MenuItem['status']): MenuItem => ({ id: 'm1', category_id: 'c', name: 'Latte', description: 'Enak', image_url: '', price: 20000, status, option_groups: [] });
const line = { menu_item_id: 'm1', name: 'Latte', unit_price: 20000, options: [], notes: '', quantity: 1 };
function Page({ cartView }: { cartView: boolean }) {
    const [cart, setCart] = useState<Cart>([line]);
    return <MenuPage token="abc" showCart={cartView} cart={cart} setCart={setCart} />;
}
function prepare() {
    vi.spyOn(api, 'tableContext').mockResolvedValue({ table: { table_id: 't', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true });
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 0 });
    vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
    sessionStorage.setItem('thekujie:confirmed', 'abc');
    return vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item('available')] });
}
const tick = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); sessionStorage.clear(); Object.defineProperty(document, 'hidden', { configurable: true, value: false }); });

describe('poll katalog', () => {
    it('menu jadi Habis muncul dalam 15 dtk tanpa muat ulang, dan tidak jalan saat tab tersembunyi', async () => {
        vi.useFakeTimers();
        const catalog = prepare();
        render(<Page cartView={false} />);
        await tick(100);
        expect(screen.queryByLabelText('Latte, habis')).toBeNull();
        catalog.mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item('sold_out')] });
        Object.defineProperty(document, 'hidden', { configurable: true, value: true });
        document.dispatchEvent(new Event('visibilitychange'));
        await tick(60000);
        expect(screen.queryByLabelText('Latte, habis')).toBeNull();
        Object.defineProperty(document, 'hidden', { configurable: true, value: false });
        document.dispatchEvent(new Event('visibilitychange'));
        await tick(50);
        expect(screen.getByLabelText('Latte, habis')).toBeTruthy();
    });
    it('poll berkala 15 dtk saat terlihat', async () => {
        vi.useFakeTimers();
        const catalog = prepare();
        render(<Page cartView={false} />);
        await tick(100);
        catalog.mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item('sold_out')] });
        await tick(14000);
        expect(screen.queryByLabelText('Latte, habis')).toBeNull();
        await tick(1500);
        expect(screen.getByLabelText('Latte, habis')).toBeTruthy();
    });
    it('item keranjang yang habis ditandai dan tombol kirim terkunci dengan alasan', async () => {
        vi.useFakeTimers();
        const catalog = prepare();
        render(<Page cartView />);
        await tick(100);
        const send = screen.getByRole('button', { name: /Kirim Pesanan/ }) as HTMLButtonElement;
        expect(send.disabled).toBe(false);
        expect(screen.queryByText('Menu ini habis')).toBeNull();
        catalog.mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item('sold_out')] });
        await tick(15500);
        expect(screen.getByText('Menu ini habis')).toBeTruthy();
        expect(send.disabled).toBe(true);
        expect(screen.getByText(/Ada menu yang habis/)).toBeTruthy();
        expect(screen.getByText('Latte')).toBeTruthy(); // keranjang tidak dikosongkan
    });
});

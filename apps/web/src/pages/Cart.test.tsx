import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type MenuItem } from '@/lib/api';
import { addItem, changeQuantity, MAX_NOTES, MAX_QUANTITY, type Cart } from '@/lib/cart';
import { loadCart, saveCart } from '@/lib/persistence';
import { MenuPage } from './MenuPage';

const opt = (id: string, price = 0) => ({ id, name: id, description: '', image_url: '', price });
const toppings = { id: 'top', name: 'Topping', min: 0, max: 2, required: false, options: [opt('a', 1000), opt('b', 2000), opt('c', 3000)] };
const latte: MenuItem = { id: 'm1', category_id: 'c', name: 'Latte', description: '', image_url: '', price: 20000, status: 'available', option_groups: [toppings] };
const line = { menu_item_id: 'm1', name: 'Latte', unit_price: 20000, options: [], notes: '', quantity: 1 };

function Page({ initial = [] as Cart, cartView = false }) {
    const [cart, setCart] = useState<Cart>(initial);
    return <div><MenuPage token="abc" showCart={cartView} cart={cart} setCart={setCart} /><output data-testid="cart">{JSON.stringify(cart)}</output></div>;
}
function prepare(fee = 3500) {
    vi.spyOn(api, 'tableContext').mockResolvedValue({ table: { table_id: 't', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true });
    vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [latte] });
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: fee });
    vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
    sessionStorage.setItem('thekujie:confirmed', 'abc');
}
const cartNow = () => JSON.parse(screen.getByTestId('cart').textContent!) as Cart;
beforeEach(() => sessionStorage.clear());
afterEach(() => { cleanup(); vi.restoreAllMocks(); sessionStorage.clear(); });

describe('cart lib', () => {
    it('jumlah dan catatan dibatasi', () => {
        let cart = addItem([], { ...line, quantity: 500, notes: 'x'.repeat(MAX_NOTES + 5) });
        expect(cart[0].quantity).toBe(MAX_QUANTITY);
        expect(cart[0].notes).toHaveLength(MAX_NOTES);
        cart = changeQuantity(cart, 0, 1);
        expect(cart[0].quantity).toBe(MAX_QUANTITY);
    });
    it('draf berversi: versi lain dan bentuk rusak dibuang dengan penanda', () => {
        saveCart([line]);
        expect(loadCart()).toEqual({ cart: [line], discarded: false });
        sessionStorage.setItem('thekujie:cart', JSON.stringify({ v: 99, items: [line] }));
        expect(loadCart()).toEqual({ cart: [], discarded: true });
        sessionStorage.setItem('thekujie:cart', JSON.stringify({ v: 1, items: [{ ...line, quantity: 0 }] }));
        expect(loadCart().discarded).toBe(true);
        sessionStorage.setItem('thekujie:cart', '{rusak');
        expect(loadCart().discarded).toBe(true);
        expect(loadCart()).toEqual({ cart: [], discarded: false });
    });
});

describe('option sheet dan keranjang', () => {
    it('multi opsi dibatasi max, harga, catatan, dan jumlah masuk keranjang', async () => {
        prepare();
        render(<Page />);
        fireEvent.click(await screen.findByLabelText('Tambah Latte'));
        const a = await screen.findByLabelText(/^a/), b = screen.getByLabelText(/^b/), c = screen.getByLabelText(/^c/);
        fireEvent.click(a); fireEvent.click(b); fireEvent.click(c);
        expect((c as HTMLInputElement).checked).toBe(false);
        fireEvent.input(screen.getByLabelText(/Catatan untuk dapur/), { target: { value: 'tanpa es' } });
        fireEvent.click(screen.getByLabelText('Tambah jumlah'));
        fireEvent.click(screen.getByText('Tambah ke keranjang'));
        await waitFor(() => expect(cartNow()).toHaveLength(1));
        expect(cartNow()[0]).toMatchObject({ unit_price: 23000, quantity: 2, notes: 'tanpa es', options: [{ group_id: 'top', option_id: 'a' }, { group_id: 'top', option_id: 'b' }] });
    });
    it('biaya bawa pulang dari server, bukan konstanta', async () => {
        prepare(3500);
        render(<Page initial={[line]} cartView />);
        fireEvent.click(await screen.findByRole('button', { name: /Bawa pulang/ }));
        expect(await screen.findByText('Rp3.500')).toBeTruthy();
        expect(screen.getByText('Rp23.500')).toBeTruthy();
    });
    it('hapus meminta konfirmasi, kurangi di jumlah 1 juga', async () => {
        prepare();
        render(<Page initial={[line]} cartView />);
        fireEvent.click(await screen.findByLabelText('Hapus Latte'));
        fireEvent.click(await screen.findByText('Tetap simpan'));
        expect(cartNow()).toHaveLength(1);
        fireEvent.click(screen.getByLabelText('Kurangi Latte'));
        fireEvent.click(await screen.findByText('Ya, hapus'));
        await waitFor(() => expect(cartNow()).toHaveLength(0));
    });
});

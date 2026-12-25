import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useEffect, useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ConnectionError, type Order } from '@/lib/api';
import { type Cart } from '@/lib/cart';
import { MenuPage } from './MenuPage';

const catalog = { categories: [], items: [{ id: 'latte', category_id: 'coffee', name: 'Latte', description: '', image_url: '', price: 25000, status: 'available' as const, option_groups: [] }] };
const base: Order = { order_id: 'old-id', order_code: 'P-00001', service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: 25000, remaining_due_rp: 25000, queue_number: null, takeaway_fee_rp: 0, payment_instructions: null, checkout: { started_at: new Date().toISOString(), deadline_at: new Date(Date.now() + 900000).toISOString() }, items: [{ item_id: 'old-line', menu_id: 'latte', name: 'Latte', quantity: 1, notes: '', options: [], unit_price_rp: 25000, line_total_rp: 25000 }] };
function Page({ orders = false, cart = [] as Cart }: { orders?: boolean; cart?: Cart }) {
    const [items, setItems] = useState(cart);
    const [path, setPath] = useState(orders ? 'orders' : 'cart');
    useEffect(() => { const update = () => setPath(window.location.hash.endsWith('/cart') ? 'cart' : 'orders'); window.addEventListener('hashchange', update); return () => window.removeEventListener('hashchange', update); }, []);
    return <MenuPage token="abc" showOrders={path === 'orders'} showCart={path === 'cart'} cart={items} setCart={setItems} />;
}
function prepare(items: Order[]) {
    vi.spyOn(api, 'tableContext').mockResolvedValue({ table: { table_id: 'T1', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true });
    vi.spyOn(api, 'catalog').mockResolvedValue(catalog);
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 });
    vi.spyOn(api, 'orders').mockResolvedValue({ items });
    vi.spyOn(api, 'ensureSession').mockResolvedValue(undefined);
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); sessionStorage.clear(); });
describe('pesanan pelanggan', () => {
    it('menampilkan aksi dari status server', async () => {
        prepare([{ ...base }, { ...base, order_id: 'claimed', order_code: 'P-00002', order_status: 'awaiting_verification' }, { ...base, order_id: 'expired', order_code: 'P-00003', order_status: 'expired' }, { ...base, order_id: 'paid', order_code: 'P-00004', order_status: 'queued', payment_status: 'verified', queue_number: 7 }]);
        render(<Page orders />);
        expect(await screen.findByText('Bayar sekarang')).toBeTruthy();
        expect(screen.getByText('Menunggu verifikasi kasir')).toBeTruthy();
        expect(screen.getByText('Pesan ulang')).toBeTruthy();
        expect(screen.queryByText('Lihat nomor antrean')).toBeNull();
    });
    it('back dari detail pesanan kembali ke daftar walau hash sama', async () => {
        prepare([{ ...base }]);
        render(<Page orders />);
        fireEvent.click(await screen.findByText('Bayar sekarang'));
        fireEvent.click(await screen.findByLabelText('Lihat pesanan saya'));
        expect(await screen.findByText('Bayar sekarang')).toBeTruthy();
    });
    it('pesan ulang membuat ID pesanan baru', async () => {
        prepare([{ ...base, order_status: 'expired' }]);
        const create = vi.spyOn(api, 'createOrder').mockResolvedValue({ ...base, order_id: 'new-id' });
        render(<Page orders />);
        fireEvent.click(await screen.findByText('Pesan ulang'));
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await waitFor(() => expect(create).toHaveBeenCalled());
        expect(create.mock.calls[0][0].order_id).not.toBe('old-id');
    });
    it('koneksi gagal mempertahankan keranjang dan ID percobaan', async () => {
        prepare([]);
        const create = vi.spyOn(api, 'createOrder').mockRejectedValue(new ConnectionError('offline'));
        vi.spyOn(api, 'submission').mockResolvedValue({ state: 'not_found' });
        render(<Page cart={[{ menu_item_id: 'latte', name: 'Latte', unit_price: 25000, options: [], notes: '', quantity: 1 }]} />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(screen.getByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByText('Coba kirim lagi'));
        await waitFor(() => expect(create).toHaveBeenCalledTimes(2));
        expect(create.mock.calls[0][0].order_id).toBe(create.mock.calls[1][0].order_id);
        expect(screen.getByText('Latte')).toBeTruthy();
    });
});

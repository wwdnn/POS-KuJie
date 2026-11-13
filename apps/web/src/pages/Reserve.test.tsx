import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, ConnectionError, type MenuItem, type Order } from '@/lib/api';
import { type Cart } from '@/lib/cart';
import { parseRoute } from '@/lib/routes';
import { MenuPage } from './MenuPage';

const item: MenuItem = { id: 'm1', category_id: 'c', name: 'Latte', description: '', image_url: '', price: 20000, status: 'available', option_groups: [] };
const line = { menu_item_id: 'm1', name: 'Latte', unit_price: 20000, options: [], notes: '', quantity: 1 };
const row = (id: string, name: string, total = 20000) => ({ item_id: id, name, quantity: 1, notes: '', options: [], unit_price_rp: total, line_total_rp: total });
const order = (extra: Partial<Order> = {}): Order => ({ order_id: 'r1', order_code: 'P-0009', service_type: 'reserve', order_status: 'awaiting_kitchen', payment_status: 'unpaid', total_due_rp: 40000, remaining_due_rp: 40000, queue_number: null, takeaway_fee_rp: 0,
    payment_instructions: null, checkout: { started_at: '0001-01-01T00:00:00Z', deadline_at: '0001-01-01T00:00:00Z' }, items: [row('a', 'Latte'), row('b', 'Teh')], ...extra });
function Page() {
    const [cart, setCart] = useState<Cart>([line]);
    return <MenuPage token="reserve" reserve cart={cart} setCart={setCart} showCart />;
}
function prepare() {
    const table = vi.spyOn(api, 'tableContext');
    vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item] });
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 });
    vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
    const session = vi.spyOn(api, 'ensureSession').mockResolvedValue(undefined);
    return { table, session };
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); sessionStorage.clear(); });

describe('rute reserve', () => {
    it('tautan umum tanpa meja', () => {
        expect(parseRoute('#/reserve')).toEqual({ token: 'reserve', cart: false, reserve: true });
        expect(parseRoute('#/reserve/cart').cart).toBe(true);
        expect(parseRoute('#/reserve/orders').orders).toBe(true);
    });
});
describe('jalur reserve pelanggan', () => {
    it('sesi reserve tanpa table-context, tanpa pilihan dine_in/takeaway, kirim service_type=reserve', async () => {
        const { table, session } = prepare();
        const create = vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        render(<Page />);
        await screen.findByText('Kirim Pesanan');
        expect(table).not.toHaveBeenCalled();
        expect(screen.queryByText('Makan di sini')).toBeNull();
        expect(screen.queryByText('Bawa pulang')).toBeNull();
        expect(screen.queryByText(/Pesanan untuk Reserve/)).toBeNull(); // tanpa dialog konfirmasi meja
        expect(screen.getByText(/Pesanan reserve/)).toBeTruthy();
        fireEvent.click(screen.getByText('Kirim Pesanan'));
        await screen.findByText('Dapur sedang memeriksa menu');
        expect(session).toHaveBeenCalledWith('');
        expect(create.mock.calls[0][0].service_type).toBe('reserve');
        expect(create.mock.calls[0][0].accepted_total_rp).toBe(20000); // tanpa biaya bawa pulang
    });
    it('awaiting_kitchen: tanpa QRIS, tanpa tombol bayar, tanpa hitung mundur', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await screen.findByText('Menunggu konfirmasi dapur');
        expect(screen.queryByRole('button', { name: /Saya sudah bayar/ })).toBeNull();
        expect(screen.queryByRole('timer')).toBeNull();
        expect(screen.queryByAltText(/QRIS/)).toBeNull();
    });
    it('dapur konfirmasi sebagian: tampil QRIS, item dibuang, total baru', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        const confirmed = order({ order_status: 'awaiting_payment', total_due_rp: 20000, items: [row('a', 'Latte')], payment_instructions: { merchant_name: 'The Kujie', qr_url: '/api/v1/customer/qris-image' }, checkout: { started_at: new Date().toISOString(), deadline_at: new Date(Date.now() + 900000).toISOString() } });
        vi.spyOn(api, 'getOrder').mockResolvedValue(confirmed);
        vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval'] });
        render(<Page />);
        await act(async () => { await vi.advanceTimersByTimeAsync(10); });
        fireEvent.click(screen.getByText('Kirim Pesanan'));
        await act(async () => { await vi.advanceTimersByTimeAsync(10); });
        expect(screen.getByText('Menunggu konfirmasi dapur')).toBeTruthy();
        await act(async () => { await vi.advanceTimersByTimeAsync(3100); });
        expect(screen.getByRole('button', { name: /Saya sudah bayar/ })).toBeTruthy();
        expect(screen.getByAltText('QRIS The Kujie')).toBeTruthy();
        expect(screen.getByText(/tidak tersedia dan dikeluarkan/)).toBeTruthy();
        expect(screen.getAllByText('1 × Teh').length).toBeGreaterThan(0);
        expect(screen.getAllByText('Rp20.000').length).toBeGreaterThan(0);
    });
    it('semua tidak tersedia: pesanan dibatalkan, daftar item dibuang, tanpa tagihan', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        vi.spyOn(api, 'getOrder').mockResolvedValue(order({ order_status: 'cancelled', total_due_rp: 0, items: [], cancel_reason: 'Item reserve tidak tersedia' }));
        vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval'] });
        render(<Page />);
        await act(async () => { await vi.advanceTimersByTimeAsync(10); });
        fireEvent.click(screen.getByText('Kirim Pesanan'));
        await act(async () => { await vi.advanceTimersByTimeAsync(10); });
        await act(async () => { await vi.advanceTimersByTimeAsync(3100); });
        expect(screen.getByText('Menu tidak tersedia')).toBeTruthy();
        expect(screen.getByText(/Tidak ada pembayaran yang perlu dilakukan/)).toBeTruthy();
        expect(screen.getByText('1 × Latte')).toBeTruthy();
        expect(screen.queryByRole('button', { name: /Saya sudah bayar/ })).toBeNull();
    });
    it('respons hilang: coba lagi memakai submission lebih dulu', async () => {
        prepare();
        const create = vi.spyOn(api, 'createOrder').mockRejectedValueOnce(new ConnectionError('putus'));
        const lookup = vi.spyOn(api, 'submission').mockResolvedValue({ state: 'created', order: order() });
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByText('Coba kirim lagi'));
        await screen.findByText('Menunggu konfirmasi dapur');
        expect(lookup).toHaveBeenCalledOnce();
        expect(create).toHaveBeenCalledOnce();
    });
    it('server menolak (400): pesan server tampil, keranjang tetap', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockRejectedValue(new ApiError('Catatan maksimal 200 karakter.', 400, 'INVALID_INPUT'));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect(await screen.findByText('Catatan maksimal 200 karakter.')).toBeTruthy();
        await waitFor(() => expect((screen.getByText('Kirim Pesanan') as HTMLButtonElement).closest('button')!.disabled).toBe(false));
        expect(screen.getByText('Latte')).toBeTruthy();
    });
});

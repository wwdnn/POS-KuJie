import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, ConnectionError, type MenuItem, type Order } from '@/lib/api';
import { syncClock, now } from '@/lib/clock';
import { type Cart } from '@/lib/cart';
import { MenuPage } from './MenuPage';

const item: MenuItem = { id: 'm1', category_id: 'c', name: 'Latte', description: '', image_url: '', price: 20000, status: 'available', option_groups: [] };
const line = { menu_item_id: 'm1', name: 'Latte', unit_price: 20000, options: [], notes: '', quantity: 1 };
const order = (extra: Partial<Order> = {}): Order => ({ order_id: 'o1', order_code: 'P-0001', service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: 20000, remaining_due_rp: 20000, queue_number: null, takeaway_fee_rp: 0,
    payment_instructions: { merchant_name: 'The Kujie', qr_url: '/api/v1/customer/qris-image' }, checkout: { started_at: new Date().toISOString(), deadline_at: new Date(Date.now() + 600000).toISOString() }, items: [{ item_id: 'i', name: 'Latte', quantity: 1, notes: '', options: [], unit_price_rp: 20000, line_total_rp: 20000 }], ...extra });
function Page() {
    const [cart, setCart] = useState<Cart>([line]);
    return <MenuPage token="abc" cart={cart} setCart={setCart} showCart />;
}
function prepare() {
    sessionStorage.setItem('thekujie:confirmed', 'abc');
    vi.spyOn(api, 'tableContext').mockResolvedValue({ table: { table_id: 't', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true });
    vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [item] });
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 0 });
    vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
    vi.spyOn(api, 'ensureSession').mockResolvedValue(undefined);
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); sessionStorage.clear(); });

describe('checkout dan QRIS', () => {
    it('klik ganda cepat hanya mengirim satu pesanan', async () => {
        prepare();
        let resolve!: (o: Order) => void;
        const create = vi.spyOn(api, 'createOrder').mockReturnValue(new Promise(r => { resolve = r; }));
        render(<Page />);
        const send = await screen.findByText('Kirim Pesanan');
        fireEvent.click(send); fireEvent.click(send); fireEvent.click(send);
        await act(async () => { resolve(order()); });
        expect(create).toHaveBeenCalledTimes(1);
    });
    it('respons hilang: coba lagi mengecek submission lebih dulu, ditemukan = tanpa kirim ulang', async () => {
        prepare();
        const create = vi.spyOn(api, 'createOrder').mockRejectedValueOnce(new ConnectionError('putus'));
        const lookup = vi.spyOn(api, 'submission').mockResolvedValue({ state: 'created', order: order() });
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByText('Coba kirim lagi'));
        expect(await screen.findByRole('button', { name: /Saya sudah bayar/ })).toBeTruthy();
        expect(lookup).toHaveBeenCalledWith(create.mock.calls[0][0].order_id);
        expect(create).toHaveBeenCalledTimes(1);
    });
    it('respons hilang: submission not_found mengirim ulang dengan ID yang sama', async () => {
        prepare();
        const create = vi.spyOn(api, 'createOrder').mockRejectedValueOnce(new ConnectionError('putus')).mockResolvedValueOnce(order());
        vi.spyOn(api, 'submission').mockResolvedValue({ state: 'not_found' });
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByText('Coba kirim lagi'));
        await screen.findByRole('button', { name: /Saya sudah bayar/ });
        expect(create).toHaveBeenCalledTimes(2);
        expect(create.mock.calls[1][0].order_id).toBe(create.mock.calls[0][0].order_id);
    });
    it('reload melanjutkan ID pending yang sama', async () => {
        prepare();
        sessionStorage.setItem('thekujie:pending-order', JSON.stringify({ order_id: 'pend-1', service_type: 'dine_in', accepted_total_rp: 20000, items: [{ item_id: 'x', menu_id: 'm1', quantity: 1, notes: '', option_ids: [] }] }));
        const create = vi.spyOn(api, 'createOrder').mockResolvedValue(order({ order_id: 'pend-1' }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await screen.findByRole('button', { name: /Saya sudah bayar/ });
        expect(create.mock.calls[0][0].order_id).toBe('pend-1');
        expect(sessionStorage.getItem('thekujie:pending-order')).toBeNull();
    });
    it('tab kedua (pesanan belum lunas sudah ada) melanjutkan pesanan itu, bukan membuat baru', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockRejectedValue(new ApiError('x', 409, 'ACTIVE_UNPAID_ORDER'));
        vi.spyOn(api, 'orders').mockResolvedValue({ items: [order({ order_id: 'other-tab' })] });
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect(await screen.findByRole('button', { name: /Saya sudah bayar/ })).toBeTruthy();
        expect(screen.getByText(/masih punya pesanan yang belum dibayar/)).toBeTruthy();
    });
    it('halaman bayar: nominal, QR dari server, penerima, simpan QR, cara bayar, rincian', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect((await screen.findByAltText('QRIS The Kujie')).getAttribute('src')).toBe('/api/v1/customer/qris-image');
        expect(screen.getByLabelText(/Total pembayaran Rp/)).toBeTruthy();
        expect(screen.getByText('Simpan QRIS').getAttribute('download')).toContain('P-0001');
        expect(screen.getByText('Cara bayar dari HP ini')).toBeTruthy();
        expect(screen.getByText('1 item')).toBeTruthy();
        expect(screen.getByRole('timer').textContent).toMatch(/\d+:\d\d/);
    });
    it('QRIS belum dikonfigurasi: arahkan ke kasir dengan kode, tanpa gambar rusak', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order({ payment_instructions: null }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect((await screen.findByRole('alert')).textContent).toContain('P-0001');
        expect(screen.queryByAltText(/^QRIS/)).toBeNull();
    });
    it('kedaluwarsa: tanpa QR dan tombol bayar, ada arahan sudah terlanjur bayar dengan kode', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order({ order_status: 'expired' }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await screen.findByText('Waktu pembayaran habis');
        expect(screen.queryByRole('button', { name: /Saya sudah bayar/ })).toBeNull();
        expect(screen.queryByAltText(/^QRIS/)).toBeNull();
        expect(screen.getByText('Sudah terlanjur bayar?')).toBeTruthy();
        expect(screen.getByText('P-0001')).toBeTruthy();
    });
    it('klaim terputus: tidak disebut gagal atau sukses, status resmi dicek', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        vi.spyOn(api, 'claimPayment').mockRejectedValue(new ConnectionError('putus'));
        const get = vi.spyOn(api, 'getOrder').mockResolvedValue(order({ order_status: 'awaiting_verification' }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByRole('button', { name: /Saya sudah bayar/ }));
        await waitFor(() => expect(get).toHaveBeenCalled());
        expect(await screen.findByText('Pembayaranmu sedang diperiksa')).toBeTruthy();
        expect(screen.queryByText('Pembayaran berhasil')).toBeNull();
    });
    it('menunggu verifikasi tidak memberi antrean atau label lunas', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order({ order_status: 'awaiting_verification' }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await screen.findByText('Pembayaranmu sedang diperiksa');
        expect(screen.queryByText('Nomor antreanmu')).toBeNull();
        expect(screen.queryByText('Pembayaran berhasil')).toBeNull();
    });
    it('menu habis saat kirim (404): barisnya dibuang dan pelanggan diminta meninjau ulang (FR72)', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockRejectedValue(new ApiError('habis', 404, 'MENU_ITEM_NOT_FOUND'));
        vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items: [{ ...item, status: 'sold_out' }] });
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect(await screen.findByText(/Latte sudah habis dan dikeluarkan/)).toBeTruthy();
    });
    it('klaim setelah batas (PAYMENT_WINDOW_EXPIRED) menampilkan kedaluwarsa', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order());
        vi.spyOn(api, 'claimPayment').mockRejectedValue(new ApiError('lewat', 409, 'PAYMENT_WINDOW_EXPIRED'));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        fireEvent.click(await screen.findByRole('button', { name: /Saya sudah bayar/ }));
        expect(await screen.findByText('Waktu pembayaran habis')).toBeTruthy();
    });
    it('pembayaran sebagian menampilkan sisa pembayaran', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order({ payment_status: 'partial', remaining_due_rp: 5000 }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect(await screen.findByText(/Sisa pembayaran/)).toBeTruthy();
    });
    it('alasan pembatalan tampil di layar pesanan batal', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order({ order_status: 'cancelled', cancel_reason: 'Menu habis' }));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        expect(await screen.findByText('Alasan: Menu habis')).toBeTruthy();
        expect(screen.getByText('Pesanan dibatalkan kasir')).toBeTruthy();
    });
    it('pemberitahuan bisa ditutup', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockRejectedValue(new ApiError('Gagal sementara', 500, 'X'));
        render(<Page />);
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await screen.findByText('Gagal sementara');
        fireEvent.click(screen.getByRole('button', { name: 'Tutup pemberitahuan' }));
        expect(screen.queryByText('Gagal sementara')).toBeNull();
    });
});
describe('jam server', () => {
    it('countdown mengikuti jam server walau jam perangkat meleset', () => {
        const device = Date.now();
        syncClock(new Date(device + 60_000).toISOString(), device);
        expect(Math.abs(now() - (Date.now() + 60_000))).toBeLessThan(50);
        syncClock('rusak');
        expect(Math.abs(now() - (Date.now() + 60_000))).toBeLessThan(50);
        syncClock(new Date(device).toISOString(), device);
    });
});

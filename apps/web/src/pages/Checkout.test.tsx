import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, type Order } from '@/lib/api';
import { type Cart } from '@/lib/cart';
import { MenuPage } from './MenuPage';

const catalog = { categories: [{ id: 'coffee', name: 'Kopi' }], items: [{ id: 'latte', category_id: 'coffee', name: 'Latte', description: '', image_url: '', price: 25000, status: 'available' as const, option_groups: [] }] };
const table = { table: { table_id: 'T1', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true };
const order: Order = { order_id: 'order-1', order_code: 'P-00001', service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: 25000, remaining_due_rp: 25000, queue_number: 0, takeaway_fee_rp: 0, payment_instructions: null, checkout: { started_at: new Date().toISOString(), deadline_at: new Date(Date.now() + 900000).toISOString() } };
function Checkout() {
    const [cart, setCart] = useState<Cart>([{ menu_item_id: 'latte', name: 'Latte', unit_price: 25000, options: [], notes: '', quantity: 1 }]);
    return <MenuPage token="abc" showCart cart={cart} setCart={setCart} />;
}
function prepare() {
    vi.spyOn(api, 'tableContext').mockResolvedValue(table);
    vi.spyOn(api, 'catalog').mockResolvedValue(catalog);
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 });
    vi.spyOn(api, 'createSession').mockResolvedValue({ session_id: 'session-1' });
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); sessionStorage.clear(); });
describe('checkout', () => {
    it('memperbarui total setelah reprice', async () => {
        prepare();
        const create = vi.spyOn(api, 'createOrder').mockRejectedValueOnce(new ApiError('Harga berubah', 409, 'REPRICE_REQUIRED'));
        vi.spyOn(api, 'catalog').mockResolvedValueOnce(catalog).mockResolvedValueOnce({ ...catalog, items: [{ ...catalog.items[0], price: 27000 }] });
        render(<Checkout />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        await waitFor(() => expect(create).toHaveBeenCalled());
        expect(await screen.findByText('Harga berubah, tinjau ulang pesanan.')).toBeTruthy();
        expect((await screen.findAllByText(/Rp\s?27\.000/)).length).toBeGreaterThan(0);
    });
    it('menampilkan biaya takeaway dalam total', async () => {
        prepare();
        render(<Checkout />);
        fireEvent.click(await screen.findByRole('button', { name: /Bawa pulang/ }));
        expect(screen.getByText(/Biaya bawa pulang/)).toBeTruthy();
        expect(screen.getByText(/Rp\s?27\.000/)).toBeTruthy();
    });
    it('mengirim klaim lalu membaca nomor antrean setelah verifikasi', async () => {
        prepare();
        vi.spyOn(api, 'createOrder').mockResolvedValue(order);
        vi.spyOn(api, 'claimPayment').mockResolvedValue({ ...order, order_status: 'awaiting_verification' });
        const getOrder = vi.spyOn(api, 'getOrder').mockResolvedValue({ ...order, order_status: 'queued', payment_status: 'verified', queue_number: 7, remaining_due_rp: 0 });
        render(<Checkout />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(await screen.findByText('Kirim Pesanan'));
        const claim = await screen.findByRole('button', { name: /Saya sudah bayar/ });
        vi.useFakeTimers();
        fireEvent.click(claim);
        await act(async () => { await Promise.resolve(); });
        await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
        expect(getOrder).toHaveBeenCalled();
        expect(screen.getByText('Nomor antreanmu')).toBeTruthy();
        expect(screen.getByText('7')).toBeTruthy();
    });
});

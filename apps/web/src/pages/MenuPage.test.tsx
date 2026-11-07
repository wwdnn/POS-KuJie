import { cleanup, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MenuPage } from './MenuPage';
import { api, ApiError } from '@/lib/api';
import { fireEvent } from '@testing-library/preact';

const groups = [{ id: 'sugar', name: 'Gula', min: 1, max: 1, required: true, options: [{ id: 'less', name: 'Sedikit', description: '', image_url: '', price: 0 }, { id: 'normal', name: 'Normal', description: '', image_url: '', price: 500 }] }];

describe('MenuPage', () => {
    afterEach(() => { cleanup(); vi.restoreAllMocks(); sessionStorage.clear(); });
    beforeEach(() => {
        vi.spyOn(api, 'tableContext').mockResolvedValue({ table: { table_id: 't1', name: 'Meja 1', code: 'T1', active: true }, confirm_required: true });
        vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c1', name: 'Minuman' }], items: [
            { id: 'm1', category_id: 'c1', name: 'Es Teh', description: '', image_url: '', price: 10000, status: 'available', option_groups: groups },
            { id: 'm2', category_id: 'c1', name: 'Kopi', description: '', image_url: '', price: 22000, status: 'available', option_groups: [] },
        ] });
        vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 });
        vi.spyOn(api, 'orders').mockRejectedValue(new ApiError('Sesi pelanggan tidak tersedia.', 401, 'UNAUTHORIZED'));
    });

    it('menampilkan loading sebelum data tiba', () => {
        render(<MenuPage token="valid" cart={[]} setCart={() => {}} />);
        expect(screen.getByLabelText('Memuat menu')).toBeTruthy();
    });

    it('401 tanpa sesi pelanggan tidak menampilkan banner koneksi', async () => {
        render(<MenuPage token="t1" cart={[]} setCart={() => {}} />);
        await waitFor(() => screen.getAllByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(screen.getAllByText('Ya, pesanan untuk meja ini')[0]);
        await waitFor(() => screen.getByText('Pilih yang kamu suka.'));
        expect(screen.queryAllByText(/Koneksi terganggu/)).toHaveLength(0);
    });

    it('item ber-opsi membuka pemilih opsi lalu masuk keranjang dengan harga opsi', async () => {
        const cart: any[] = [];
        render(<MenuPage token="t1" cart={cart} setCart={fn => { cart.splice(0, cart.length, ...fn(cart)); }} />);
        await waitFor(() => screen.getAllByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(screen.getAllByText('Ya, pesanan untuk meja ini')[0]);
        await waitFor(() => screen.getAllByText('Es Teh'));
        fireEvent.click(screen.getAllByRole('button', { name: 'Tambah Es Teh' })[0]);
        await waitFor(() => screen.getByText('Gula (wajib)'));
        fireEvent.click(screen.getAllByLabelText(/Normal/)[0]);
        fireEvent.click(screen.getByText('Tambah ke keranjang'));
        await waitFor(() => expect(cart).toHaveLength(1));
        expect(cart[0].unit_price).toBe(10500);
        expect(cart[0].options).toEqual([{ group_id: 'sugar', option_id: 'normal' }]);
    });
});

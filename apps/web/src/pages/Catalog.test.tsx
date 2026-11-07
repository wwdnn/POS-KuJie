import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { useState } from 'preact/hooks';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, type MenuItem } from '@/lib/api';
import { type Cart } from '@/lib/cart';
import { MenuPage } from './MenuPage';

const item = (id: string, name: string, extra: Partial<MenuItem> = {}): MenuItem => ({ id, category_id: 'c', name, description: 'Enak', image_url: '', price: 10000, status: 'available', option_groups: [], ...extra });
const table = { table: { table_id: 'T1', name: 'Meja 1', code: 'abc', active: true }, confirm_required: true };
function Page({ token = 'abc' }: { token?: string }) {
    const [cart, setCart] = useState<Cart>([]);
    return <MenuPage token={token} showCart={false} cart={cart} setCart={setCart} />;
}
function prepare(items: MenuItem[]) {
    vi.spyOn(api, 'tableContext').mockResolvedValue(table);
    vi.spyOn(api, 'catalog').mockResolvedValue({ categories: [{ id: 'c', name: 'Kopi' }], items });
    vi.spyOn(api, 'serviceStatus').mockResolvedValue({ ordering_open: true, status: 'active_accepting', takeaway_fee_rp: 2000 });
    vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
}
afterEach(() => { cleanup(); vi.restoreAllMocks(); sessionStorage.clear(); });
describe('home, meja, katalog', () => {
    it('QR tidak valid menampilkan error tanpa menu atau meja contoh', async () => {
        vi.spyOn(api, 'tableContext').mockRejectedValue(new ApiError('x', 404, 'TABLE_NOT_FOUND'));
        vi.spyOn(api, 'orders').mockResolvedValue({ items: [] });
        render(<Page />);
        expect((await screen.findByRole('alert')).textContent).toContain('Kode QR tidak valid');
        expect(screen.queryByText(/Meja 1/)).toBeNull();
        expect(screen.queryByText('Ya, pesanan untuk meja ini')).toBeNull();
    });
    it('konfirmasi meja sekali, tidak diulang setelah remount', async () => {
        prepare([item('a', 'Latte')]);
        render(<Page />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        await screen.findByText('Latte');
        cleanup();
        render(<Page />);
        await screen.findByText('Latte');
        expect(screen.queryByText('Ya, pesanan untuk meja ini')).toBeNull();
    });
    it('filter tanpa hasil dibedakan dari katalog kosong, reset mengembalikan menu', async () => {
        prepare([item('a', 'Latte')]);
        render(<Page />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        fireEvent.input(await screen.findByLabelText('Cari menu'), { target: { value: 'zzz' } });
        expect(await screen.findByText('Menu tidak ditemukan')).toBeTruthy();
        fireEvent.click(screen.getByText('Reset filter'));
        expect(await screen.findByText('Latte')).toBeTruthy();
    });
    it('katalog kosong menampilkan arahan staf, bukan reset', async () => {
        prepare([]);
        render(<Page />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        expect(await screen.findByText('Menu belum tersedia')).toBeTruthy();
        expect(screen.queryByText('Reset filter')).toBeNull();
    });
    it('item habis dikenali dan tidak bisa ditambah, foto rusak jatuh ke fallback', async () => {
        prepare([item('a', 'Latte', { image_url: '/media/x/card.jpg' }), item('b', 'Teh', { status: 'sold_out' })]);
        render(<Page />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        const sold = await screen.findByLabelText('Tambah Teh');
        expect((sold as HTMLButtonElement).disabled).toBe(true);
        expect(screen.getAllByText('Habis').length).toBeGreaterThan(0);
        const img = screen.getByAltText('Latte');
        fireEvent.error(img);
        await waitFor(() => expect(screen.queryByAltText('Latte')).toBeNull());
    });
    it('pencarian dan kategori tidak menghapus keranjang', async () => {
        prepare([item('a', 'Latte')]);
        render(<Page />);
        fireEvent.click(await screen.findByText('Ya, pesanan untuk meja ini'));
        fireEvent.click(await screen.findByLabelText('Tambah Latte'));
        fireEvent.input(screen.getByLabelText('Cari menu'), { target: { value: 'zzz' } });
        fireEvent.click(screen.getByText('Reset filter'));
        expect((await screen.findByText(/Lihat keranjang \(1\)/))).toBeTruthy();
    });
});

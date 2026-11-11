import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, type Order } from '@/lib/api';
import { delivered, summarize } from '@/lib/orderView';
import { OrdersList } from '@/components/customer/OrdersList';
import { OrderStatus } from '@/components/customer/OrderStatus';

const base: Order = { order_id: 'o', order_code: 'P-1', service_type: 'dine_in', order_status: 'awaiting_payment', payment_status: 'unpaid', total_due_rp: 20000, remaining_due_rp: 20000, queue_number: null, takeaway_fee_rp: 0, payment_instructions: null,
    checkout: { started_at: '2026-01-01T00:00:00Z', deadline_at: '2999-01-01T00:00:00Z' }, items: [{ item_id: 'i', name: 'Latte', quantity: 1, notes: '', options: [], unit_price_rp: 20000, line_total_rp: 20000 }], fulfillment: [], refund: { status: 'none', total_rp: 0, paid_rp: 0, pending_rp: 0 }, receipt_available: false };
const o = (x: Partial<Order>): Order => ({ ...base, ...x });
const paid = (x: Partial<Order> = {}) => o({ order_status: 'queued', payment_status: 'verified', queue_number: 5, remaining_due_rp: 0, ...x });
afterEach(cleanup);
vi.stubGlobal('sessionStorage', sessionStorage);

describe('ringkasan status', () => {
    const cases: [string, Order, string, string][] = [
        ['belum bayar', base, 'Belum dibayar', 'Belum diproses'],
        ['kurang', o({ payment_status: 'partial' }), 'Pembayaran kurang', 'Belum diproses'],
        ['tidak ditemukan', o({ payment_status: 'not_found' }), 'Pembayaran belum ditemukan', 'Belum diproses'],
        ['verifikasi', o({ order_status: 'awaiting_verification' }), 'Menunggu verifikasi kasir', 'Belum diproses'],
        ['tidak ditemukan (server tetap awaiting_verification)', o({ order_status: 'awaiting_verification', payment_status: 'not_found' }), 'Pembayaran belum ditemukan', 'Belum diproses'],
        ['kedaluwarsa', o({ order_status: 'expired' }), 'Waktu bayar habis', 'Tidak diproses'],
        ['terlambat', o({ payment_status: 'late_arrival' }), 'Pembayaran terlambat, kasir akan memeriksa', 'Menunggu kasir'],
        ['antre', paid(), 'Lunas', 'Dalam antrean'],
        ['dikerjakan', paid({ fulfillment: [{ required_qty: 2, produced_qty: 1, delivered_qty: 0 }] }), 'Lunas', 'Sedang disiapkan'],
        ['batal', o({ order_status: 'cancelled' }), 'Tidak dibayar', 'Dibatalkan'],
        ['enum asing', o({ order_status: 'unknown', payment_status: 'unknown' }), 'Status belum dikenali', 'Belum diproses'],
    ];
    it.each(cases)('%s', (_n, order, pay, progress) => { const s = summarize(order); expect(s.payment).toBe(pay); expect(s.progress).toBe(progress); });
    it('selesai hanya bila seluruh grup diserahkan', () => {
        const half = paid({ fulfillment: [{ required_qty: 1, produced_qty: 1, delivered_qty: 1 }, { required_qty: 1, produced_qty: 1, delivered_qty: 0 }] });
        expect(delivered(half)).toBe(false);
        expect(summarize(half).progress).not.toBe('Selesai');
        const all = paid({ fulfillment: [{ required_qty: 1, produced_qty: 1, delivered_qty: 1 }, { required_qty: 2, produced_qty: 2, delivered_qty: 2 }] });
        expect(summarize(all).progress).toBe('Selesai');
    });
});
describe('daftar dan detail', () => {
    const list = (orders: Order[]) => render(<OrdersList orders={orders} open now={Date.now()} onSelect={() => undefined} onRepeat={() => undefined} menuHref="#/t/x" />);
    it('tanpa enum mentah dan tanpa panel dapur/bar', () => {
        list([base, o({ order_status: 'unknown', payment_status: 'late_arrival' }), paid()]);
        const text = document.body.textContent ?? '';
        for (const raw of ['awaiting_payment', 'awaiting_verification', 'late_arrival', 'not_found', 'unknown', 'queued', 'fulfillment', 'kitchen', 'bar']) expect(text).not.toContain(raw);
    });
    it('aksi mengikuti status: bayar, antrean, pesan ulang', () => {
        list([base, paid(), o({ order_id: 'e', order_status: 'expired' })]);
        expect(screen.getByText('Bayar sekarang')).toBeTruthy();
        expect(screen.queryByText('Lihat nomor antrean')).toBeNull();
        expect(screen.getByText('Pesan ulang')).toBeTruthy();
    });
    it('klaim tidak ditemukan (FR70/FR114): daftar tawarkan Coba bayar lagi, bukan menunggu', () => {
        list([o({ order_status: 'awaiting_verification', payment_status: 'not_found' })]);
        expect(screen.getByText('Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.')).toBeTruthy();
        expect(screen.getByText('Coba bayar lagi')).toBeTruthy();
    });
    it('klaim tidak ditemukan (FR70): layar bayar tampil lagi dengan Saya sudah bayar, tanpa hitung mundur', () => {
        render(<OrderStatus order={o({ order_status: 'awaiting_verification', payment_status: 'not_found' })} seconds={0} busy={false} open notices={[]} ordersHref="#" onClaim={() => undefined} onRepeat={() => undefined} loadReceipt={(id) => api.receipt(id)} />);
        expect(screen.getByText('Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.')).toBeTruthy();
        expect(screen.getByRole('button', { name: /Saya sudah bayar/ })).toBeTruthy();
        expect(screen.queryByRole('timer')).toBeNull();
    });
    const detail = (order: Order) => render(<OrderStatus order={order} seconds={0} busy={false} open notices={[]} ordersHref="#" onClaim={() => undefined} onRepeat={() => undefined} loadReceipt={(id) => api.receipt(id)} />);
    it('detail selesai: antrean, status, struk dari server, tanpa tombol bayar', async () => {
        vi.spyOn(api, 'receipt').mockResolvedValue([{ method: 'qris', amount_rp: 20000, verified_at: '2026-01-01T03:00:00Z' }]);
        detail(paid({ receipt_available: true, fulfillment: [{ required_qty: 1, produced_qty: 1, delivered_qty: 1 }] }));
        expect(screen.getByText('Pesanan selesai')).toBeTruthy();
        expect(screen.getByText('Nomor antreanmu')).toBeTruthy();
        expect(await screen.findByText('QRIS')).toBeTruthy();
        expect(screen.queryByRole('button', { name: /Saya sudah bayar/ })).toBeNull();
    });
    it('struk tidak diminta sebelum pembayaran sah', () => {
        const receipt = vi.spyOn(api, 'receipt');
        detail(o({ order_status: 'awaiting_verification' }));
        expect(receipt).not.toHaveBeenCalled();
        expect(screen.queryByText('Struk')).toBeNull();
    });
    it('refund tampil sebagai kalimat, bukan angka mentah status', () => {
        detail(paid({ refund: { status: 'pending', total_rp: 5000, paid_rp: 0, pending_rp: 5000 } }));
        expect(screen.getByText('Pengembalian dana sedang diproses')).toBeTruthy();
        cleanup();
        detail(paid({ refund: { status: 'done', total_rp: 5000, paid_rp: 5000, pending_rp: 0 } }));
        expect(screen.getByText(/Dana sudah dikembalikan/)).toBeTruthy();
    });
    it('struk gagal dimuat memberi pesan, bukan layar kosong', async () => {
        vi.spyOn(api, 'receipt').mockRejectedValue(new Error('x'));
        detail(paid({ receipt_available: true }));
        expect(await screen.findByRole('alert')).toBeTruthy();
    });
});

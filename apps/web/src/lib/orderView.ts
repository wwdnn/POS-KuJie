import type { Order } from './api';

// Satu-satunya tempat enum server diubah menjadi kata pelanggan. Panel dapur/bar sengaja tidak ada.
export type Tone = 'ok' | 'wait' | 'bad';
export type Summary = { payment: string; progress: string; tone: Tone };

// Selesai hanya bila SEMUA grup sudah diserahkan menurut server.
export function delivered(order: Order): boolean {
    const groups = order.fulfillment ?? [];
    return groups.length > 0 && groups.every(g => g.delivered_qty >= g.required_qty);
}
// FR70/FR114: klaim 'tidak ditemukan' menjaga order_status=awaiting_verification di server, tapi pelanggan harus bisa coba bayar lagi.
export const isVerifying = (order: Order) => order.order_status === 'awaiting_verification' && order.payment_status !== 'not_found';
export function summarize(order: Order): Summary {
    const wait = (payment: string, progress = 'Belum diproses'): Summary => ({ payment, progress, tone: 'wait' });
    if (order.order_status === 'awaiting_kitchen') return wait('Menunggu konfirmasi dapur', 'Dapur memeriksa menu');
    if (order.order_status === 'cancelled') return { payment: order.payment_status === 'verified' ? 'Pembayaran diterima' : 'Tidak dibayar', progress: 'Dibatalkan', tone: 'bad' };
    if (order.order_status === 'expired') return { payment: 'Waktu bayar habis', progress: 'Tidak diproses', tone: 'bad' };
    if (isVerifying(order)) return wait('Menunggu verifikasi kasir');
    if (order.payment_status === 'late_arrival') return wait('Pembayaran terlambat, kasir akan memeriksa', 'Menunggu kasir');
    if (order.payment_status === 'not_found') return wait('Pembayaran belum ditemukan');
    if (order.payment_status === 'partial') return wait('Pembayaran kurang', 'Belum diproses');
    if (order.payment_status !== 'verified') return wait(order.order_status === 'awaiting_payment' ? 'Belum dibayar' : 'Status belum dikenali');
    const groups = order.fulfillment ?? [];
    const started = groups.some(g => g.produced_qty > 0 || g.delivered_qty > 0);
    if (delivered(order) || order.order_status === 'completed') return { payment: 'Lunas', progress: 'Selesai', tone: 'ok' };
    if (order.order_status === 'reserve_paid') return { payment: 'Lunas', progress: 'Menunggu dilepas ke antrean', tone: 'ok' };
    return { payment: 'Lunas', progress: started ? 'Sedang disiapkan' : 'Dalam antrean', tone: 'ok' };
}
export function refundLine(order: Order): string | null {
    const r = order.refund;
    if (!r || r.status === 'none') return null;
    return r.status === 'pending' ? 'Pengembalian dana sedang diproses' : 'Dana sudah dikembalikan';
}
export const methodLabel = (method: string): string => method === 'qris' ? 'QRIS' : method === 'cash' ? 'Tunai' : 'Pembayaran';

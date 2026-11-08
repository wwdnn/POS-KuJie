import { type Order } from '@/lib/api';
import { summarize } from '@/lib/orderView';

type Props = { orders: Order[]; open: boolean; now: number; onSelect: (order: Order) => void; onRepeat: (order: Order) => void; menuHref: string; offline?: boolean };
export function OrdersList({ orders, open, now, onSelect, onRepeat, menuHref }: Props) {
    return <section class="checkout-sheet" aria-label="Pesanan Saya"><a href={menuHref}>← Kembali ke menu</a><h1>Pesanan Saya</h1>
        {orders.length === 0 && <p>Belum ada pesanan.</p>}
        {orders.map(entry => {
            const s = summarize(entry);
            const live = Date.parse(entry.checkout.deadline_at) > now;
            return <article class="cart-row order-card" key={entry.order_id}><div>
                <h2>{entry.order_code}</h2>
                {entry.queue_number ? <p>Nomor antrean: <strong>{entry.queue_number}</strong></p> : null}
                <p>Pembayaran: {s.payment}</p><p>Pesanan: {s.progress}</p>
                <button onClick={() => onSelect(entry)}>Lihat rincian</button>
                {entry.payment_status === 'verified' && entry.queue_number ? <button onClick={() => onSelect(entry)}>Lihat nomor antrean</button>
                    : entry.order_status === 'expired' || entry.order_status === 'cancelled' ? <button disabled={!open} onClick={() => onRepeat(entry)}>Pesan ulang</button>
                    : entry.order_status === 'awaiting_verification' ? <p>Menunggu verifikasi kasir</p>
                    : entry.payment_status === 'not_found' ? <><p>Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p><button onClick={() => onSelect(entry)}>Coba bayar lagi</button></>
                    : entry.order_status === 'awaiting_payment' && live ? <button onClick={() => onSelect(entry)}>Bayar sekarang</button>
                    : entry.order_status === 'awaiting_payment' ? <button disabled={!open} onClick={() => onRepeat(entry)}>Pesan ulang</button> : null}
            </div></article>;
        })}</section>;
}

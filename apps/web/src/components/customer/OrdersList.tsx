import { type Order } from '@/lib/api';
import { summarize } from '@/lib/orderView';
import { Icon } from '@/components/Icon';

type Props = { orders: Order[]; open: boolean; now: number; onSelect: (order: Order) => void; onRepeat: (order: Order) => void; menuHref: string };
const queueLabel = (order: Order) => order.queue_number ? String(order.queue_number) : '—';
const tone = (order: Order) => order.payment_status === 'verified' ? 'success' : order.order_status === 'expired' || order.order_status === 'cancelled' || order.payment_status === 'not_found' ? 'error' : 'waiting';
export function OrdersList({ orders, open, now, onSelect, onRepeat, menuHref }: Props) {
    return <div id="ko-stage"><main id="ko-app" aria-label="Pesanan Saya"><div class="ko-view">
        <header class="ko-header"><a class="ko-back" href={menuHref} aria-label="Kembali ke menu"><Icon name="arrow-left" /></a><div><small>Tersimpan di browser ini</small><h1>Pesanan saya</h1></div><img src="/img/mascot-wave.webp" alt="Maskot Ku Jie" /></header>
        <div class="ko-body" tabIndex={0}><p class="ko-list-intro">Setiap pembelian punya pesanan dan nomor antrean sendiri.</p>
            {orders.length === 0 && <p class="ko-list-note">Belum ada pesanan.</p>}
            {orders.map(entry => {
                const s = summarize(entry);
                const live = Date.parse(entry.checkout.deadline_at) > now;
                const repeat = (entry.order_status === 'expired' || entry.order_status === 'cancelled' || (entry.order_status === 'awaiting_payment' && !live)) && entry.payment_status !== 'verified';
                return <div key={entry.order_id}>
                    <button type="button" class="ko-list-card" aria-label={'Buka rincian pesanan ' + entry.order_code} onClick={() => onSelect(entry)}><div class="ko-list-order"><small>No. order</small><strong class="ko-order-code">{entry.order_code}</strong></div><div class="ko-list-queue-box"><small>No. antrean</small><strong>{queueLabel(entry)}</strong></div><div class="ko-list-status"><small>Status</small><span class="ko-list-state" data-tone={tone(entry)}>{entry.payment_status === 'verified' ? s.progress : s.payment}</span></div></button>
                    {entry.payment_status === 'verified' && entry.queue_number ? <button type="button" class="ko-list-action" onClick={() => onSelect(entry)}>Lihat nomor antrean</button>
                        : repeat ? <button type="button" class="ko-list-action" disabled={!open} onClick={() => onRepeat(entry)}>Pesan ulang</button>
                        : entry.order_status === 'awaiting_verification' ? null
                        : entry.payment_status === 'not_found' ? <><p class="ko-list-note">Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p><button type="button" class="ko-list-action" onClick={() => onSelect(entry)}>Coba bayar lagi</button></>
                        : entry.order_status === 'awaiting_payment' ? <button type="button" class="ko-list-action" onClick={() => onSelect(entry)}>Bayar sekarang</button> : null}
                </div>;
            })}
        </div></div></main></div>;
}

import { type Table } from '@/lib/api';

type Props = { table: Table; open: boolean; ordersHref: string; hasOrders: boolean; onConfirm: () => void; onTakeaway: () => void };
export function TableConfirm({ table, open, ordersHref, hasOrders, onConfirm, onTakeaway }: Props) {
    return <section class="checkout-sheet" aria-label="Konfirmasi meja">
        <p class="eyebrow">The Kujie</p>
        <h1>Pesanan untuk {table.name}?</h1>
        <p class="intro" role="status">{open ? 'Pemesanan sedang dibuka.' : 'Pemesanan sedang tutup. Menu tetap dapat dilihat.'}</p>
        <button onClick={onConfirm}>Ya, pesanan untuk meja ini</button>
        <button class="btn-quiet" onClick={onTakeaway}>Bawa pulang</button>
        {hasOrders && <p><a href={ordersHref}>Pesanan Saya</a></p>}
    </section>;
}

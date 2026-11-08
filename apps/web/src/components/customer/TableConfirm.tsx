import { type Table } from '@/lib/api';
import { Dialog } from '@/components/Dialog';

type Props = { table: Table; open: boolean; ordersHref: string; hasOrders: boolean; onConfirm: () => void; onTakeaway: () => void };
// Pelanggan wajib memilih; Escape dan klik latar tidak menutup.
export function TableConfirm({ table, open, ordersHref, hasOrders, onConfirm, onTakeaway }: Props) {
    return <Dialog class="kc-delete-dialog" labelledBy="tc-title" describedBy="tc-status" onClose={() => {}}>
        <img class="kc-delete-mascot" src="/img/mascot-seated.webp" alt="" />
        <h3 id="tc-title">Pesanan untuk {table.name}?</h3>
        <p id="tc-status" role="status">{open ? 'Pemesanan sedang dibuka.' : 'Pemesanan sedang tutup. Menu tetap dapat dilihat.'}</p>
        <div><button type="button" class="kc-delete-cancel" onClick={onTakeaway}>Bawa pulang</button><button type="button" class="kc-delete-ok tc-primary" onClick={onConfirm}>Ya, pesanan untuk meja ini</button></div>
        {hasOrders && <a class="tf-orders" href={ordersHref}>Pesanan Saya</a>}
    </Dialog>;
}

import { type Table } from '@/lib/api';

type Props = { table: Table; onConfirm: () => void; onTakeaway: () => void };
export function TableConfirm({ table, onConfirm, onTakeaway }: Props) {
    return <section class="checkout-sheet"><h1>Pesanan untuk {table.name}?</h1><button onClick={onConfirm}>Ya, pesanan untuk meja ini</button><button onClick={onTakeaway}>Bawa pulang</button></section>;
}

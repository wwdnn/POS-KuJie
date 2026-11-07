import { useState } from 'preact/hooks';
import { formatRupiah, type ServiceType } from '@/lib/api';
import { changeQuantity, MAX_NOTES, MAX_QUANTITY, removeItem, setNotes, type Cart } from '@/lib/cart';
import { Modal } from '@/components/Modal';

type Props = { cart: Cart; total: number; takeawayFee: number; open: boolean; busy: boolean; uncertain: boolean; serviceType: ServiceType; cartHref: string; setCart: (update: (current: Cart) => Cart) => void; onServiceType: (type: ServiceType) => void; onSubmit: () => void };
export function CartView({ cart, total, takeawayFee, open, busy, uncertain, serviceType, cartHref, setCart, onServiceType, onSubmit }: Props) {
    const [removing, setRemoving] = useState<number | null>(null);
    return <section class="checkout-sheet"><a href={cartHref} class="back-link">← Kembali ke menu</a><h1>Keranjang</h1>
        {cart.length === 0 ? <p>Keranjangmu masih kosong.</p> : <div class="cart-list">{cart.map((item, index) => <article class="cart-row" key={index}>
            <div><strong>{item.name}</strong><p>{formatRupiah(item.unit_price)}</p>
                <label class="search-label">Catatan<input type="text" maxLength={MAX_NOTES} value={item.notes} onInput={event => setCart(current => setNotes(current, index, event.currentTarget.value))} /></label></div>
            <div class="quantity"><button aria-label={'Kurangi ' + item.name} onClick={() => item.quantity === 1 ? setRemoving(index) : setCart(current => changeQuantity(current, index, -1))}>−</button><span>{item.quantity}</span><button aria-label={'Tambah ' + item.name} disabled={!open || item.quantity >= MAX_QUANTITY} onClick={() => setCart(current => changeQuantity(current, index, 1))}>+</button></div>
            <button class="btn-quiet" aria-label={'Hapus ' + item.name} onClick={() => setRemoving(index)}>Hapus</button></article>)}</div>}
        <div class="service-choice"><label><input type="radio" name="service" checked={serviceType === 'dine_in'} onChange={() => onServiceType('dine_in')} /> Makan di tempat</label><label><input type="radio" name="service" checked={serviceType === 'takeaway'} onChange={() => onServiceType('takeaway')} /> Bawa pulang</label></div>
        {serviceType === 'takeaway' && <p>Biaya bawa pulang {formatRupiah(takeawayFee)}</p>}
        <h2>Total {formatRupiah(total)}</h2>
        <button disabled={!open || !cart.length || busy} onClick={onSubmit}>{uncertain ? 'Coba kirim lagi' : 'Kirim Pesanan'}</button>
        {removing !== null && cart[removing] && <Modal label="Hapus item" onClose={() => setRemoving(null)}><section class="checkout-sheet"><h1>Hapus {cart[removing].name}?</h1><button onClick={() => { setCart(current => removeItem(current, removing)); setRemoving(null); }}>Ya, hapus</button><button class="btn-quiet" onClick={() => setRemoving(null)}>Batal</button></section></Modal>}
    </section>;
}

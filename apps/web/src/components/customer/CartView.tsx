import { replaceHash } from '@/lib/routes';
import { useState } from 'preact/hooks';
import { formatRupiah, type Catalog, type ServiceType } from '@/lib/api';
import { changeQuantity, MAX_NOTES, MAX_QUANTITY, removeItem, setNotes, setQuantity, type Cart } from '@/lib/cart';
import { Dialog } from '@/components/Dialog';
import { Icon } from '@/components/Icon';
import { Notices, type Notice } from '@/components/State';

type Props = { cart: Cart; catalog: Catalog; total: number; subtotal: number; takeawayFee: number; open: boolean; busy: boolean; uncertain: boolean; serviceType: ServiceType; menuHref: string; notices: Notice[]; setCart: (update: (current: Cart) => Cart) => void; onServiceType: (type: ServiceType) => void; onSubmit: () => void };
export function CartView({ cart, catalog, total, subtotal, takeawayFee, open, busy, uncertain, serviceType, menuHref, notices, setCart, onServiceType, onSubmit }: Props) {
    const [removing, setRemoving] = useState<number | null>(null);
    const soldOut = (item: Cart[number]) => catalog.items.find(entry => entry.id === item.menu_item_id)?.status !== 'available';
    const blocked = cart.some(soldOut);
    const count = cart.reduce((sum, item) => sum + item.quantity, 0);
    const fee = serviceType === 'takeaway' && cart.length > 0;
    const back = () => replaceHash(menuHref);
    const choices = (item: Cart[number]) => item.options.map(option => catalog.items.find(menu => menu.id === item.menu_item_id)?.option_groups.find(group => group.id === option.group_id)?.options.find(entry => entry.id === option.option_id)?.name).filter(Boolean);
    return <section class="kc-page" aria-label="Halaman keranjang">
        <header class="kc-header"><button type="button" class="kc-back" aria-label="Kembali ke menu" onClick={back}><Icon name="arrow-left" /></button><div><small>Sebelum mulai menikmati</small><h1>Keranjangmu</h1></div><img class="kc-header-mascot" src="/img/mascot-cart.webp" alt="Maskot Ku Jie membawa keranjang" /></header>
        <div class="kc-content"><Notices items={notices} />
            {serviceType === 'reserve' ? <p class="kc-reserve-note" role="note"><Icon name="calendar-clock" /><span>Pesanan reserve. Dapur memeriksa ketersediaan menu dulu. Kamu baru diminta membayar setelah dapur mengonfirmasi.</span></p> : <div class="kc-section"><h3 aria-level={2}>Mau dinikmati di mana?</h3><div class="kc-service"><button type="button" aria-pressed={serviceType === 'dine_in'} onClick={() => onServiceType('dine_in')}><Icon name="utensils" /><strong>Makan di sini</strong><small>Dine in</small></button><button type="button" aria-pressed={serviceType === 'takeaway'} onClick={() => onServiceType('takeaway')}><Icon name="shopping-bag" /><strong>Bawa pulang</strong><small>Takeaway</small></button></div><p class="kc-service-note">Satu pesanan untuk satu jenis layanan.</p></div>}
            <div class="kc-order-heading"><h3 aria-level={2}>Pilihanmu</h3><button class="kc-add-menu" type="button" onClick={back}>+ Tambah menu</button></div>
            <div class="kj-summary"><div>{cart.map((item, index) => {
                const menu = catalog.items.find(entry => entry.id === item.menu_item_id);
                const extra = choices(item);
                return <div class={'kp-cart-row' + (soldOut(item) ? ' kc-row-soldout' : '')} key={index}>
                    <div class="kc-line-title"><div class="kc-item-photo" role="img" aria-label={'Foto ' + item.name}>{menu?.image_url ? <img src={menu.image_url} alt="" loading="lazy" width="56" height="56" /> : <Icon name="soup" />}</div><div class="kc-line-name"><strong>{item.name}</strong>{soldOut(item) && <span class="kc-soldout" role="status">Menu ini habis</span>}{extra.length > 0 && <p class="kc-options">{extra.map(name => <span key={name}>{name}</span>)}</p>}</div><button type="button" class="kc-remove" aria-label={'Hapus ' + item.name} onClick={() => setRemoving(index)}>Hapus</button></div>
                    <input class="kc-note-input" type="text" maxLength={MAX_NOTES} value={item.notes} placeholder="Catatan untuk dapur" aria-label={'Catatan ' + item.name} onInput={event => setCart(current => setNotes(current, index, event.currentTarget.value))} />
                    <div class="kp-line-bottom"><strong>{formatRupiah(item.unit_price * item.quantity)}</strong><div class="kp-line-actions">
                        <button type="button" aria-label={'Kurangi ' + item.name} onClick={() => item.quantity === 1 ? setRemoving(index) : setCart(current => changeQuantity(current, index, -1))}>−</button>
                        <input class="kc-qty-input" type="number" inputMode="numeric" min="1" max={MAX_QUANTITY} step="1" value={item.quantity} aria-label={'Jumlah ' + item.name} onChange={event => { const value = Number(event.currentTarget.value); if (!event.currentTarget.value.trim() || !Number.isSafeInteger(value) || value < 1) { event.currentTarget.value = String(item.quantity); return; } setCart(current => setQuantity(current, index, value)); }} />
                        <button type="button" aria-label={'Tambah ' + item.name} disabled={!open || soldOut(item) || item.quantity >= MAX_QUANTITY} onClick={() => setCart(current => changeQuantity(current, index, 1))}>+</button></div></div></div>;
            })}</div></div>
            {cart.length === 0 && <div class="kc-empty" role="status"><img class="kj-empty-mascot" src="/img/mascot-empty.webp" alt="Maskot Ku Jie membawa keranjang kosong" /><h3 aria-level={2}>Belum ada menu di keranjang</h3><p>Pilih makanan atau minuman favoritmu dulu, yuk.</p><button type="button" class="kc-empty-menu" onClick={back}>Lihat menu</button></div>}
        </div>
        <footer class="kc-footer"><div class={'kc-recap' + (fee ? ' kc-recap-full' : '')}>{fee && <div><span>Subtotal <small>({count} item)</small></span><strong>{formatRupiah(subtotal)}</strong></div>}{fee && <div><span>Biaya bawa pulang <small>1× per pesanan</small></span><strong>{formatRupiah(takeawayFee)}</strong></div>}<div class="kc-total-row"><span>Total <small>({count} item)</small></span><strong>{formatRupiah(total)}</strong></div></div>
            <button type="button" class="kc-checkout" disabled={!open || !cart.length || busy || blocked} aria-describedby={blocked ? 'kc-checkout-hint' : undefined} onClick={onSubmit}>{uncertain ? 'Coba kirim lagi' : 'Kirim Pesanan'} <span aria-hidden="true">→</span></button>
            {(!open || !cart.length || blocked) && <p id="kc-checkout-hint">{!open ? 'Pemesanan sedang tutup.' : !cart.length ? 'Pilih menu terlebih dahulu.' : 'Ada menu yang habis. Hapus dari keranjang untuk melanjutkan.'}</p>}</footer>
        {removing !== null && cart[removing] && <Dialog class="kc-delete-dialog" labelledBy="kc-delete-title" describedBy="kc-delete-description kc-delete-name" onClose={() => setRemoving(null)}><img class="kc-delete-mascot" src="/img/mascot-delete.webp" alt="" /><h3 aria-level={2} id="kc-delete-title">Yakin mau hapus menu ini?</h3><p id="kc-delete-description">Menu beserta pilihan dan catatannya akan dikeluarkan dari keranjang. Total pesananmu ikut diperbarui.</p><p id="kc-delete-name">{cart[removing].name}</p><p class="kc-delete-reassure">Kalau berubah pikiran, kamu bisa memilihnya lagi dari menu.</p><div><button type="button" class="kc-delete-cancel" onClick={() => setRemoving(null)}>Tetap simpan</button><button type="button" class="kc-delete-ok" onClick={() => { setCart(current => removeItem(current, removing)); setRemoving(null); }}>Ya, hapus</button></div></Dialog>}
    </section>;
}

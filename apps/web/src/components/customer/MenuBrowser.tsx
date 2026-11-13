import { useEffect, useState } from 'preact/hooks';

// Render awal dibatasi; sisanya lewat tombol. DOM tetap kecil untuk katalog besar (2.000 menu = 34 ribu node, INP 960 ms).
const PAGE = 40;
import { formatRupiah, type Catalog, type MenuItem, type Order, type Table } from '@/lib/api';
import { summarize } from '@/lib/orderView';
import { Icon, type IconName } from '@/components/Icon';
import { Notices, type Notice } from '@/components/State';

type Props = { table: Table; takeaway: boolean; reserve?: boolean; open: boolean; hasOrders: boolean; latest?: Order | undefined; ordersHref: string; cartHref: string; catalog: Catalog; category: string; query: string; items: MenuItem[]; counts: Record<string, number>; total: number; quantity: number; notices: Notice[]; onCategory: (id: string) => void; onQuery: (value: string) => void; onAdd: (item: MenuItem) => void; onRemove: (item: MenuItem) => void };

const DRINK = /minum|kopi|teh|coffee|drink|jus|juice/i;
export const categoryIcon = (name: string): IconName => DRINK.test(name) ? 'coffee' : 'soup';
const tableNumber = (name: string) => name.replace(/^meja\s*/i, '');

function Picture({ item }: { item: MenuItem }) {
    const [broken, setBroken] = useState(false);
    const fallback: IconName = item.status === 'sold_out' ? 'cooking-pot' : DRINK.test(item.name) ? 'cup-soda' : 'soup';
    return <div class="kj-picture">{item.image_url && !broken ? <img src={item.image_url} alt={item.name} loading="lazy" width="116" height="116" onError={() => setBroken(true)} /> : <Icon name={fallback} />}</div>;
}
export function MenuBrowser({ table, takeaway, reserve = false, open, hasOrders, latest, ordersHref, cartHref, catalog, category, query, items, counts, total, quantity, notices, onCategory, onQuery, onAdd, onRemove }: Props) {
    const filtered = query !== '' || category !== 'all';
    const [shown, setShown] = useState(PAGE);
    useEffect(() => setShown(PAGE), [query, category]);
    const reset = () => { onQuery(''); onCategory('all'); };
    return <div class="kc-home"><div class="kj-home-scroll">
        <div class="kj-canopy"><div class="kj-nature" aria-hidden="true" />
            <header class="kj-top"><div class="kj-logo"><img src="/img/logo.webp" alt="Logo Ku Jie" /></div><div><div class="kj-brand">The Kujie<span class="kj-brand-leaf"><Icon name="leaf" /></span></div><div class="kj-tagline">Singgah, santai, nikmati.</div></div><img class="kj-mascot" src="/img/mascot-wave.webp" alt="Maskot Ku Jie melambaikan tangan" /></header>
            <div class="kj-place"><div class="kj-table-copy"><span>Pesanan untuk</span><strong>{reserve ? 'Reserve' : takeaway ? 'Bawa pulang' : 'Meja Kamu'}</strong><small>{reserve ? 'Dapur memastikan menu tersedia, baru kamu membayar.' : takeaway ? 'Satu pesanan untuk satu jenis layanan.' : 'Pastikan sesuai nomor di mejamu.'}</small></div><div class="kj-table-scene"><img class="kj-seated-mascot" src="/img/mascot-seated.webp" alt="Maskot Ku Jie bersandar di samping nomor meja" /><div class="kj-table-number" aria-label={reserve ? 'Reserve' : takeaway ? 'Bawa pulang' : 'Nomor meja ' + table.name}>{reserve ? <Icon name="calendar-clock" /> : takeaway ? <Icon name="shopping-bag" /> : tableNumber(table.name)}</div></div></div>
            {hasOrders && <a class="tf-orders" href={ordersHref}><span class="tf-orders-ico"><Icon name="file-text" /></span><span class="tf-orders-txt"><strong>Lihat pesanan saya</strong>{latest && <small><i class={'tf-dot ' + summarize(latest).tone} />{latest.order_code} · {summarize(latest).payment === 'Lunas' ? summarize(latest).progress : summarize(latest).payment}</small>}</span><span class="tf-orders-go"><Icon name="arrow-right" /></span></a>}
            <Notices items={notices} extra="tf-home-notice" />
            <div class="kj-welcome"><h1>Duduk santai.<br />Pilih yang kamu suka.</h1><p>Temani waktu di alam dengan sesuatu yang enak.</p><Icon name="sprout" class="kj-sprout" /></div>
            <label class="kj-search"><Icon name="search" /><input aria-label="Cari menu" placeholder="Lagi ingin makan atau minum apa?" type="search" value={query} onInput={event => onQuery(event.currentTarget.value)} /></label></div>
        <nav class="kj-cats" aria-label="Kategori menu"><button type="button" class="kj-cat" aria-pressed={category === 'all'} onClick={() => onCategory('all')}><Icon name="utensils" />Semua</button>{catalog.categories.map(entry => <button type="button" class="kj-cat" key={entry.id} aria-pressed={category === entry.id} onClick={() => onCategory(entry.id)}><Icon name={categoryIcon(entry.name)} />{entry.name}</button>)}</nav>
        <div class="kj-list"><div class="kj-heading">Teman santaimu <span>{items.length} menu</span></div>
            {items.slice(0, shown).map(item => {
                const count = counts[item.id] ?? 0;
                return item.status === 'sold_out'
                    ? <article class="kj-item kj-unavailable" key={item.id} aria-label={item.name + ', habis'}><Picture item={item} /><div class="kj-info"><h3 aria-level={2}>{item.name}</h3><p>{item.description || 'Lagi habis. Coba pilihan lainnya, yuk.'}</p><div class="kj-price">{formatRupiah(item.price)}<span class="kj-sold"><Icon name="circle-minus" />Habis</span></div></div></article>
                    : <article class="kj-item" key={item.id}><Picture item={item} /><div class="kj-info"><h3 aria-level={2}>{item.name}</h3>{item.description && <p>{item.description}</p>}<div class="kj-price">{formatRupiah(item.price)}<div class="kj-quantity"><button type="button" class="kj-minus" aria-label={'Kurangi ' + item.name} disabled={!open || count === 0} onClick={() => onRemove(item)}>−</button><output aria-label={'Jumlah ' + item.name} aria-live="polite">{count}</output><button type="button" class="kj-plus" aria-label={'Tambah ' + item.name} disabled={!open} onClick={() => onAdd(item)}>+</button></div></div></div></article>;
            })}
            {items.length > shown && <button type="button" class="kj-more" onClick={() => setShown(shown + PAGE)}>Tampilkan lebih banyak ({items.length - shown})</button>}
            {items.length === 0 && <div class="kj-empty" role="status"><img class="kj-empty-mascot" src="/img/mascot-empty.webp" alt="Maskot Ku Jie membawa keranjang kosong" loading="lazy" />{filtered
                ? <><h3 aria-level={2}>Menu belum ditemukan</h3><p>Coba kata kunci lain atau lihat semua menu.</p><button type="button" class="kj-reset-menu" onClick={reset}>Lihat semua menu</button></>
                : <><h3 aria-level={2}>Menu belum tersedia</h3><p>Silakan hubungi staf.</p></>}</div>}
        </div></div>
        {quantity > 0 && <div class="kj-bottom"><button type="button" class="kj-cart" onClick={() => { window.location.hash = cartHref; }}><div><strong>{formatRupiah(total)}</strong><span aria-live="polite">{quantity} item dipilih</span></div><div class="kj-cart-label"><Icon name="shopping-bag" />Lihat keranjang</div></button></div>}
    </div>;
}

import { useState } from 'preact/hooks';
import { formatRupiah, type Catalog, type MenuItem, type Order } from '@/lib/api';
import { EmptyState } from '@/components/State';

type Props = { table: { name: string }; open: boolean; orders: Order[]; ordersHref: string; catalog: Catalog; category: string; query: string; items: MenuItem[]; onCategory: (id: string) => void; onQuery: (value: string) => void; onAdd: (item: MenuItem) => void };
function Photo({ item }: { item: MenuItem }) {
    const [broken, setBroken] = useState(false);
    return <div class="menu-image">{item.image_url && !broken ? <img src={item.image_url} alt={item.name} loading="lazy" width="320" height="240" onError={() => setBroken(true)} /> : <span aria-hidden="true">✦</span>}{item.status === 'sold_out' && <span class="sold-out">Habis</span>}</div>;
}
export function MenuBrowser({ table, open, orders, ordersHref, catalog, category, query, items, onCategory, onQuery, onAdd }: Props) {
    const filtered = query !== '' || category !== 'all';
    return <section>{orders.some(entry => !entry.access_until || Date.parse(entry.access_until) > Date.now()) && <a href={ordersHref}>Lihat pesanan saya</a>}<p class="eyebrow">Menu The Kujie</p><h1>Pilih yang kamu suka.</h1><p class="intro">Nikmati pilihan menu di {table.name}.</p>
        {!open && <div class="closed-banner" role="status">Pemesanan sedang tutup. Menu tetap dapat dilihat.</div>}
        <label class="search-label">Cari menu<input type="search" value={query} onInput={event => onQuery(event.currentTarget.value)} placeholder="Cari makanan atau minuman" /></label>
        <nav class="categories" aria-label="Kategori menu"><button aria-pressed={category === 'all'} onClick={() => onCategory('all')}>Semua</button>{catalog.categories.map(entry => <button key={entry.id} aria-pressed={category === entry.id} onClick={() => onCategory(entry.id)}>{entry.name}</button>)}</nav>
        <div class="menu-grid">{items.map(item => <article class="menu-card" key={item.id}><Photo item={item} /><div class="card-body"><h2>{item.name}</h2>{item.description && <p>{item.description}</p>}<div class="card-bottom"><strong>{formatRupiah(item.price)}</strong><button disabled={!open || item.status !== 'available'} aria-label={'Tambah ' + item.name} onClick={() => onAdd(item)}>{item.status === 'sold_out' ? 'Habis' : item.option_groups.length > 0 ? 'Pilih' : 'Tambah'}</button></div></div></article>)}</div>
        {items.length === 0 && (filtered
            ? <EmptyState title="Menu tidak ditemukan"><button class="btn" onClick={() => { onQuery(''); onCategory('all'); }}>Reset filter</button></EmptyState>
            : <EmptyState title="Menu belum tersedia"><p>Silakan hubungi staf.</p></EmptyState>)}
    </section>;
}

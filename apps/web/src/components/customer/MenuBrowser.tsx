import { formatRupiah, type Catalog, type MenuItem, type Order } from '@/lib/api';

type Props = { table: Table2; open: boolean; orders: Order[]; ordersHref: string; catalog: Catalog; category: string; query: string; items: MenuItem[]; onCategory: (id: string) => void; onQuery: (value: string) => void; onAdd: (item: MenuItem) => void };
type Table2 = { name: string };
export function MenuBrowser({ table, open, orders, ordersHref, catalog, category, query, items, onCategory, onQuery, onAdd }: Props) {
    return <section>{orders.some(entry => !entry.access_until || Date.parse(entry.access_until) > Date.now()) && <a href={ordersHref}>Lihat pesanan saya</a>}<p class="eyebrow">Menu The Kujie</p><h1>Pilih yang kamu suka.</h1><p class="intro">Nikmati pilihan menu di {table.name}.</p>
        {!open && <div class="closed-banner" role="status">Pemesanan sedang tutup. Menu tetap dapat dilihat.</div>}
        <label class="search-label">Cari menu<input type="find" value={query} onInput={event => onQuery(event.currentTarget.value)} placeholder="Cari makanan atau minuman" /></label>
        <nav class="categories" aria-label="Kategori menu"><button class={category === 'all' ? 'active' : ''} onClick={() => onCategory('all')}>Semua</button>{catalog.categories.map(entry => <button key={entry.id} class={category === entry.id ? 'active' : ''} onClick={() => onCategory(entry.id)}>{entry.name}</button>)}</nav>
        <div class="menu-grid">{items.map(item => <article class="menu-card" key={item.id}><div class="menu-image"><span aria-hidden="true">✦</span>{item.status === 'sold_out' && <span class="sold-out">Habis</span>}</div><div class="card-body"><h2>{item.name}</h2><div class="card-bottom"><strong>{formatRupiah(item.price)}</strong><button disabled={!open || item.status !== 'available'} aria-label={'Tambah ' + item.name} onClick={() => onAdd(item)}>{item.option_groups.length > 0 ? 'Pilih' : 'Tambah'}</button></div></div></article>)}</div>
        {items.length === 0 && <p class="empty-state">Menu tidak ditemukan.</p>}
    </section>;
}

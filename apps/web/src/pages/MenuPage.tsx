import { useEffect, useState } from 'preact/hooks';
import { api, formatRupiah, type Catalog, type ServiceStatus, type Table } from '@/lib/api';
import { addItem, cartTotal, changeQuantity, type Cart } from '@/lib/cart';

type Props = { token: string; showCart?: boolean; cart: Cart; setCart: (update: (current: Cart) => Cart) => void };
export function MenuPage({ token, showCart = false, cart, setCart }: Props) {
    const [table, setTable] = useState<Table | null>(null);
    const [catalog, setCatalog] = useState<Catalog | null>(null);
    const [status, setStatus] = useState<ServiceStatus | null>(null);
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const [category, setCategory] = useState('all');
    const [query, setQuery] = useState('');
    useEffect(() => {
        const controller = new AbortController();
        setError('');
        setTable(null);
        setCatalog(null);
        setStatus(null);
        api.tableContext(token, controller.signal).then(async context => {
            if (controller.signal.aborted) return;
            sessionStorage.setItem('thekujie:table-token', token);
            setTable(context.table);
            const [nextCatalog, nextStatus] = await Promise.all([api.catalog(controller.signal), api.serviceStatus(controller.signal)]);
            if (!controller.signal.aborted) { setCatalog(nextCatalog); setStatus(nextStatus); }
        }).catch(reason => { if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : 'Gagal memuat menu.'); });
        return () => controller.abort();
    }, [token, retry]);
    const open = status?.ordering_open === true;
    const items = catalog?.items.filter(item => item.status !== 'inactive' && (category === 'all' || item.category_id === category) && item.name.toLocaleLowerCase('id').includes(query.toLocaleLowerCase('id'))) ?? [];
    const cartHref = '#/t/' + encodeURIComponent(token) + (showCart ? '' : '/cart');
    return <div class="page-shell">
        <header class="site-header"><div class="brand"><span class="brand-mark">✦</span><span>The Kujie</span></div><span class="table-name">{table?.name ?? 'Memuat meja...'}</span></header>
        <main class="menu-content">
            {error ? <section class="error-state" role="alert"><h1>Menu tidak dapat dibuka</h1><p>{error}</p><p>Silakan hubungi staf jika masalah berlanjut.</p><button onClick={() => setRetry(value => value + 1)}>Coba lagi</button></section> :
            !table || !catalog || !status ? <section aria-label="Memuat menu"><div class="skeleton title-skeleton" /><div class="skeleton search-skeleton" /><div class="menu-grid">{[1, 2, 3, 4].map(n => <div class="skeleton card-skeleton" key={n} />)}</div></section> :
            showCart ? <section><a href={cartHref} class="back-link">← Kembali ke menu</a><h1>Keranjang</h1>{cart.length === 0 ? <p>Keranjangmu masih kosong.</p> : <div class="cart-list">{cart.map((item, index) => <article class="cart-row" key={index}><div><strong>{item.name}</strong><p>{formatRupiah(item.unit_price)}</p></div><div class="quantity"><button aria-label={'Kurangi ' + item.name} onClick={() => setCart(current => changeQuantity(current, index, -1))}>−</button><span>{item.quantity}</span><button aria-label={'Tambah ' + item.name} disabled={!open} onClick={() => setCart(current => changeQuantity(current, index, 1))}>+</button></div></article>)}</div>}<h2>Total {formatRupiah(cartTotal(cart))}</h2></section> :
            <section><p class="eyebrow">Menu The Kujie</p><h1>Pilih yang kamu suka.</h1><p class="intro">Nikmati pilihan menu di {table.name}.</p>
                {!open && <div class="closed-banner" role="status">{status.message || 'Pemesanan sedang tutup. Menu tetap dapat dilihat.'}</div>}
                <label class="search-label">Cari menu<input type="search" value={query} onInput={event => setQuery(event.currentTarget.value)} placeholder="Cari makanan atau minuman" /></label>
                <nav class="categories" aria-label="Kategori menu"><button class={category === 'all' ? 'active' : ''} onClick={() => setCategory('all')}>Semua</button>{catalog.categories.map(entry => <button key={entry.id} class={category === entry.id ? 'active' : ''} onClick={() => setCategory(entry.id)}>{entry.name}</button>)}</nav>
                <div class="menu-grid">{items.map(item => <article class="menu-card" key={item.id}><div class="menu-image">{item.image_url ? <img src={item.image_url} alt="" /> : <span aria-hidden="true">✦</span>}{item.status === 'sold_out' && <span class="sold-out">Habis</span>}</div><div class="card-body"><h2>{item.name}</h2><p>{item.description}</p><div class="card-bottom"><strong>{formatRupiah(item.price)}</strong><button disabled={!open || item.status !== 'available' || item.option_groups.length > 0} aria-label={'Tambah ' + item.name} title={item.option_groups.length > 0 ? 'Pilihan menu belum tersedia' : undefined} onClick={() => setCart(current => addItem(current, { menu_item_id: item.id, name: item.name, unit_price: item.price, options: [], notes: '', quantity: 1 }))}>Tambah</button></div></div></article>)}</div>
                {items.length === 0 && <p class="empty-state">Menu tidak ditemukan.</p>}
            </section>}
        </main>
        {table && catalog && status && !error && !showCart && <div class="cart-bar"><span>Total <strong>{formatRupiah(cartTotal(cart))}</strong></span><a href={cartHref}>Lihat keranjang ({cart.reduce((sum, item) => sum + item.quantity, 0)})</a></div>}
    </div>;
}

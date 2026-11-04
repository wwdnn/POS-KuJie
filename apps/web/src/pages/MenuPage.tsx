import { useEffect, useRef, useState } from 'preact/hooks';
import { api, ApiError, formatRupiah, type Catalog, type Order, type ServiceStatus, type ServiceType, type Table } from '@/lib/api';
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
    const [serviceType, setServiceType] = useState<ServiceType>('dine_in');
    const [confirmed, setConfirmed] = useState(false);
    const [order, setOrder] = useState<Order | null>(null);
    const [notice, setNotice] = useState('');
    const [busy, setBusy] = useState(false);
    const [now, setNow] = useState(Date.now());
    const pendingOrderId = useRef<string | null>(null);
    const sessionType = useRef<ServiceType | null>(null);
    useEffect(() => {
        const controller = new AbortController();
        setError('');
        setTable(null);
        setCatalog(null);
        setStatus(null);
        setConfirmed(false);
        api.tableContext(token, controller.signal).then(async context => {
            if (controller.signal.aborted) return;
            sessionStorage.setItem('thekujie:table-token', token);
            setTable(context.table);
            const [nextCatalog, nextStatus] = await Promise.all([api.catalog(controller.signal), api.serviceStatus(controller.signal)]);
            if (!controller.signal.aborted) { setCatalog(nextCatalog); setStatus(nextStatus); }
        }).catch(reason => { if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : 'Gagal memuat menu.'); });
        return () => controller.abort();
    }, [token, retry]);
    useEffect(() => {
        if (!order || order.payment_status === 'verified' || order.order_status === 'expired') return;
        const clock = setInterval(() => setNow(Date.now()), 1000);
        const poll = setInterval(() => api.getOrder(order.order_id).then(setOrder).catch(reason => setNotice(String(reason))), 3000);
        return () => { clearInterval(clock); clearInterval(poll); };
    }, [order?.order_id, order?.payment_status, order?.order_status]);
    const open = status?.ordering_open === true;
    const items = catalog?.items.filter(item => item.status !== 'inactive' && (category === 'all' || item.category_id === category) && item.name.toLocaleLowerCase('id').includes(query.toLocaleLowerCase('id'))) ?? [];
    const total = cartTotal(cart) + (serviceType === 'takeaway' && cart.length ? 2000 : 0);
    const seconds = order ? Math.max(0, Math.ceil((Date.parse(order.checkout.deadline_at) - now) / 1000)) : 0;
    async function submitOrder() {
        if (!table || busy || !cart.length) return;
        setBusy(true);
        setNotice('');
        try {
            if (sessionType.current !== serviceType) {
                await api.createSession(serviceType === 'dine_in' ? table.table_id : '');
                sessionType.current = serviceType;
            }
            const orderId = pendingOrderId.current || crypto.randomUUID();
            pendingOrderId.current = orderId;
            setOrder(await api.createOrder({ order_id: orderId, service_type: serviceType, accepted_total_rp: total, items: cart.map(item => ({ item_id: crypto.randomUUID(), menu_id: item.menu_item_id, quantity: item.quantity, notes: item.notes, option_ids: item.options.map(option => option.option_id) })) }));
            pendingOrderId.current = null;
            setNow(Date.now());
        } catch (reason) {
            if (reason instanceof ApiError && reason.code === 'REPRICE_REQUIRED') {
                setNotice('Harga berubah, tinjau ulang pesanan.');
                pendingOrderId.current = null;
                try { const refreshed = await api.catalog(); setCatalog(refreshed); setCart(current => current.map(item => { const menu = refreshed.items.find(entry => entry.id === item.menu_item_id); const optionsPrice = item.options.reduce((sum, option) => sum + (menu?.option_groups.find(group => group.id === option.group_id)?.options.find(entry => entry.id === option.option_id)?.price ?? 0), 0); return menu ? { ...item, unit_price: menu.price + optionsPrice } : item; })); } catch { setNotice('Harga berubah, tinjau ulang pesanan. Gagal memuat harga terbaru.'); }
            } else setNotice(reason instanceof Error ? reason.message : 'Pesanan gagal dikirim.');
        } finally { setBusy(false); }
    }
    async function claimPayment() {
        if (!order || busy) return;
        setBusy(true);
        try { setOrder(await api.claimPayment(order.order_id)); }
        catch (reason) {
            if (reason instanceof ApiError && reason.code === 'PAYMENT_WINDOW_EXPIRED') setOrder({ ...order, order_status: 'expired' });
            else setNotice(reason instanceof Error ? reason.message : 'Klaim pembayaran gagal.');
        } finally { setBusy(false); }
    }
    const cartHref = '#/t/' + encodeURIComponent(token) + (showCart ? '' : '/cart');
    return <div class="page-shell">
        <header class="site-header"><div class="brand"><span class="brand-mark">✦</span><span>The Kujie</span></div><span class="table-name">{serviceType === 'takeaway' ? 'Bawa pulang' : table?.name ?? 'Memuat meja...'}</span></header>
        <main class="menu-content">{notice && <div class="closed-banner" role="alert">{notice}</div>}
            {error ? <section class="error-state" role="alert"><h1>Menu tidak dapat dibuka</h1><p>{error}</p><p>Silakan hubungi staf jika masalah berlanjut.</p><button onClick={() => setRetry(value => value + 1)}>Coba lagi</button></section> :
            !table || !catalog || !status ? <section aria-label="Memuat menu"><div class="skeleton title-skeleton" /><div class="skeleton search-skeleton" /><div class="menu-grid">{[1, 2, 3, 4].map(n => <div class="skeleton card-skeleton" key={n} />)}</div></section> :
            order ? <section class="checkout-sheet" aria-label="Status pembayaran"><h1>Pesanan {order.order_code}</h1><p>Total pembayaran <strong>{formatRupiah(order.total_due_rp)}</strong></p>{order.payment_status === 'verified' ? <div role="status"><h2>Pembayaran berhasil</h2><p>Nomor antrean: <strong>{order.queue_number}</strong></p></div> : order.order_status === 'expired' || seconds === 0 ? <div role="status"><h2>Waktu pembayaran habis</h2><button onClick={() => setOrder(null)}>Buat pesanan baru</button></div> : <><p role="timer">Sisa waktu {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}</p>{order.payment_status === 'partial' && <p>Sisa pembayaran {formatRupiah(order.remaining_due_rp)}</p>}{order.order_status === 'awaiting_verification' ? <p role="status">Menunggu verifikasi kasir</p> : <button disabled={busy} onClick={claimPayment}>Saya sudah bayar</button>}</>}</section> :
            !confirmed && serviceType === 'dine_in' ? <section class="checkout-sheet"><h1>Pesanan untuk {table.name}?</h1><button onClick={() => setConfirmed(true)}>Ya, pesanan untuk meja ini</button><button onClick={() => setServiceType('takeaway')}>Bawa pulang</button></section> :
            showCart ? <section class="checkout-sheet"><a href={cartHref} class="back-link">← Kembali ke menu</a><h1>Keranjang</h1>{cart.length === 0 ? <p>Keranjangmu masih kosong.</p> : <div class="cart-list">{cart.map((item, index) => <article class="cart-row" key={index}><div><strong>{item.name}</strong><p>{formatRupiah(item.unit_price)}</p></div><div class="quantity"><button aria-label={'Kurangi ' + item.name} onClick={() => setCart(current => changeQuantity(current, index, -1))}>−</button><span>{item.quantity}</span><button aria-label={'Tambah ' + item.name} disabled={!open} onClick={() => setCart(current => changeQuantity(current, index, 1))}>+</button></div></article>)}</div>}<div class="service-choice"><label><input type="radio" name="service" checked={serviceType === 'dine_in'} onChange={() => setServiceType('dine_in')} /> Makan di tempat</label><label><input type="radio" name="service" checked={serviceType === 'takeaway'} onChange={() => setServiceType('takeaway')} /> Bawa pulang</label></div>{serviceType === 'takeaway' && <p>Biaya bawa pulang {formatRupiah(2000)}</p>}<h2>Total {formatRupiah(total)}</h2><button disabled={!open || !cart.length || busy} onClick={submitOrder}>Kirim Pesanan</button></section> :
            <section><p class="eyebrow">Menu The Kujie</p><h1>Pilih yang kamu suka.</h1><p class="intro">Nikmati pilihan menu di {table.name}.</p>
                {!open && <div class="closed-banner" role="status">Pemesanan sedang tutup. Menu tetap dapat dilihat.</div>}
                <label class="search-label">Cari menu<input type="search" value={query} onInput={event => setQuery(event.currentTarget.value)} placeholder="Cari makanan atau minuman" /></label>
                <nav class="categories" aria-label="Kategori menu"><button class={category === 'all' ? 'active' : ''} onClick={() => setCategory('all')}>Semua</button>{catalog.categories.map(entry => <button key={entry.id} class={category === entry.id ? 'active' : ''} onClick={() => setCategory(entry.id)}>{entry.name}</button>)}</nav>
                <div class="menu-grid">{items.map(item => <article class="menu-card" key={item.id}><div class="menu-image"><span aria-hidden="true">✦</span>{item.status === 'sold_out' && <span class="sold-out">Habis</span>}</div><div class="card-body"><h2>{item.name}</h2><div class="card-bottom"><strong>{formatRupiah(item.price)}</strong><button disabled={!open || item.status !== 'available' || item.option_groups.length > 0} aria-label={'Tambah ' + item.name} title={item.option_groups.length > 0 ? 'Pilihan menu belum tersedia' : undefined} onClick={() => setCart(current => addItem(current, { menu_item_id: item.id, name: item.name, unit_price: item.price, options: [], notes: '', quantity: 1 }))}>Tambah</button></div></div></article>)}</div>
                {items.length === 0 && <p class="empty-state">Menu tidak ditemukan.</p>}
            </section>}
        </main>
        {table && catalog && status && !error && !showCart && !order && (confirmed || serviceType === 'takeaway') && <div class="cart-bar"><span>Total <strong>{formatRupiah(total)}</strong></span><a href={cartHref}>Lihat keranjang ({cart.reduce((sum, item) => sum + item.quantity, 0)})</a></div>}
    </div>;
}

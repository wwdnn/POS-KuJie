import { useEffect, useRef, useState } from 'preact/hooks';
import { api, ApiError, ConnectionError, formatRupiah, type Catalog, type MenuItem, type NewOrder, type Order, type ServiceStatus, type ServiceType, type Table } from '@/lib/api';
import { addItem, cartTotal, changeQuantity, type Cart } from '@/lib/cart';

type Props = { token: string; showCart?: boolean; showOrders?: boolean; cart: Cart; setCart: (update: (current: Cart) => Cart) => void };
export function MenuPage({ token, showCart = false, showOrders = false, cart, setCart }: Props) {
    const [table, setTable] = useState<Table | null>(null);
    const [catalog, setCatalog] = useState<Catalog | null>(null);
    const [status, setStatus] = useState<ServiceStatus | null>(null);
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const [category, setCategory] = useState('all');
    const [query, setQuery] = useState('');
    const [serviceType, setServiceType] = useState<ServiceType>('dine_in');
    const [confirmed, setConfirmed] = useState(false);
    const [order, setOrder] = useState<Order | null>(() => { try { return JSON.parse(sessionStorage.getItem('thekujie:order') || 'null') as Order | null; } catch { return null; } });
    const [orders, setOrders] = useState<Order[]>([]);
    const [connectionIssue, setConnectionIssue] = useState(false);
    const [uncertain, setUncertain] = useState(false);
    const [online, setOnline] = useState(navigator.onLine);
    const [notice, setNotice] = useState('');
    const [busy, setBusy] = useState(false);
    const [now, setNow] = useState(Date.now());
    const [optionItem, setOptionItem] = useState<MenuItem | null>(null);
    const [optionChoices, setOptionChoices] = useState<Record<string, string>>({});
    const pendingOrder = useRef<NewOrder | null>(null);
    const sessionType = useRef<ServiceType | null>(null);
    useEffect(() => { const update = () => setOnline(navigator.onLine); window.addEventListener('online', update); window.addEventListener('offline', update); return () => { window.removeEventListener('online', update); window.removeEventListener('offline', update); }; }, []);
    useEffect(() => { if (order) sessionStorage.setItem('thekujie:order', JSON.stringify(order)); else sessionStorage.removeItem('thekujie:order'); }, [order]);
    useEffect(() => { if (showOrders) setOrder(null); }, [showOrders]);
    useEffect(() => { if (!showOrders) return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, [showOrders]);
    useEffect(() => { let active = true; const refresh = () => api.orders().then(result => { if (active) { setOrders(result.items); setConnectionIssue(false); } }).catch(reason => { if (active) { if (reason instanceof ApiError && reason.status === 401) { setOrders([]); setConnectionIssue(false); } else setConnectionIssue(true); } }); refresh(); if (!showOrders) return () => { active = false; }; const timer = setInterval(refresh, 5000); return () => { active = false; clearInterval(timer); }; }, [showOrders, token]);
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
        const poll = setInterval(() => api.getOrder(order.order_id).then(next => { setOrder(next); setConnectionIssue(false); }).catch(() => setConnectionIssue(true)), 3000);
        return () => { clearInterval(clock); clearInterval(poll); };
    }, [order?.order_id, order?.payment_status, order?.order_status]);
    const open = status?.ordering_open === true;
    const items = catalog?.items.filter(item => item.status !== 'inactive' && (category === 'all' || item.category_id === category) && item.name.toLocaleLowerCase('id').includes(query.toLocaleLowerCase('id'))) ?? [];
    const total = cartTotal(cart) + (serviceType === 'takeaway' && cart.length ? 2000 : 0);
    const seconds = order ? Math.max(0, Math.ceil((Date.parse(order.checkout.deadline_at) - now) / 1000)) : 0;
    const menuHref = '#/t/' + encodeURIComponent(token);
    const ordersHref = menuHref + '/orders';
    function repeatOrder(source: Order) {
        const lines = source.items ?? [];
        const available = lines.map(line => ({ line, menu: catalog?.items.find(item => item.id === line.menu_id || item.name === line.name) })).filter(entry => entry.menu?.status === 'available');
        if (available.length !== lines.length) { setNotice('Sebagian menu tidak tersedia. Tinjau ulang sebelum memesan.'); return; }
        setCart(() => available.map(({ line, menu }) => ({ menu_item_id: menu!.id, name: menu!.name, quantity: line.quantity, notes: line.notes, options: line.options.map(option => { const group = menu!.option_groups.find(entry => entry.id === option.group_id || entry.options.some(choice => choice.id === option.option_id || choice.name === option.name)); const choice = group?.options.find(entry => entry.id === option.option_id || entry.name === option.name); return group && choice ? { group_id: group.id, option_id: choice.id } : null; }).filter((option): option is { group_id: string; option_id: string } => Boolean(option)), unit_price: menu!.price + line.options.reduce((sum, option) => sum + (menu!.option_groups.flatMap(group => group.options).find(choice => choice.id === option.option_id || choice.name === option.name)?.price ?? 0), 0) })));
        pendingOrder.current = null;
        setOrder(null);
        setServiceType(source.service_type);
        setConfirmed(true);
        setNotice('Tinjau ulang total dan ketersediaan sebelum mengirim pesanan baru.');
        window.location.hash = menuHref + '/cart';
    }
    async function submitOrder() {
        if (!table || busy || !cart.length) return;
        setBusy(true);
        setNotice('');
        try {
            if (sessionType.current !== serviceType) {
                await api.createSession(serviceType === 'dine_in' ? table.table_id : '');
                sessionType.current = serviceType;
            }
            const payload = pendingOrder.current || { order_id: crypto.randomUUID(), service_type: serviceType, accepted_total_rp: total, items: cart.map(item => ({ item_id: crypto.randomUUID(), menu_id: item.menu_item_id, quantity: item.quantity, notes: item.notes, option_ids: item.options.map(option => option.option_id) })) };
            pendingOrder.current = payload;
            setOrder(await api.createOrder(payload));
            pendingOrder.current = null;
            setUncertain(false);
            setConnectionIssue(false);
            setNow(Date.now());
        } catch (reason) {
            if (reason instanceof ApiError && reason.code === 'REPRICE_REQUIRED') {
                setNotice('Harga berubah, tinjau ulang pesanan.');
                pendingOrder.current = null;
                try { const refreshed = await api.catalog(); setCatalog(refreshed); setCart(current => current.map(item => { const menu = refreshed.items.find(entry => entry.id === item.menu_item_id); const optionsPrice = item.options.reduce((sum, option) => sum + (menu?.option_groups.find(group => group.id === option.group_id)?.options.find(entry => entry.id === option.option_id)?.price ?? 0), 0); return menu ? { ...item, unit_price: menu.price + optionsPrice } : item; })); } catch { setNotice('Harga berubah, tinjau ulang pesanan. Gagal memuat harga terbaru.'); }
            } else if (reason instanceof ConnectionError) { setConnectionIssue(true); setUncertain(true); setNotice('Hasil kirim belum pasti. Keranjang tetap tersimpan. Coba lagi dengan ID pesanan yang sama.'); }
            else { pendingOrder.current = null; setNotice(reason instanceof Error ? reason.message : 'Pesanan gagal dikirim.'); }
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
    function openItem(item: MenuItem) {
        if (item.option_groups.length === 0) { setCart(current => addItem(current, { menu_item_id: item.id, name: item.name, unit_price: item.price, options: [], notes: '', quantity: 1 })); return; }
        const defaults: Record<string, string> = {};
        for (const group of item.option_groups) if (group.required && group.max >= 1) defaults[group.id] = group.options[0]?.id ?? '';
        setOptionChoices(defaults);
        setOptionItem(item);
    }
    function confirmOptions() {
        if (!optionItem) return;
        const chosen = optionItem.option_groups.map(group => ({ group, option: group.options.find(option => option.id === optionChoices[group.id]) })).filter(entry => entry.option);
        if (optionItem.option_groups.some(group => group.required && !optionChoices[group.id])) { setNotice('Lengkapi pilihan wajib dulu.'); return; }
        const extra = chosen.reduce((sum, entry) => sum + entry.option!.price, 0);
        setCart(current => addItem(current, { menu_item_id: optionItem.id, name: optionItem.name, unit_price: optionItem.price + extra, options: chosen.map(entry => ({ group_id: entry.group.id, option_id: entry.option!.id })), notes: '', quantity: 1 }));
        setOptionItem(null);
        setNotice('');
    }
    const cartHref = '#/t/' + encodeURIComponent(token) + (showCart ? '' : '/cart');
    return <div class="page-shell">
        <header class="site-header"><div class="brand"><span class="brand-mark">✦</span><span>The Kujie</span></div><span class="table-name">{serviceType === 'takeaway' ? 'Bawa pulang' : table?.name ?? 'Memuat meja...'}</span></header>
        <main class="menu-content">{(!online || connectionIssue) && <div class="closed-banner" role="status">{online ? 'Koneksi terganggu. Coba lagi.' : 'Sedang offline. Sambungkan internet untuk melanjutkan.'}</div>}{notice && <div class="closed-banner" role="alert">{notice}</div>}
            {error ? <section class="error-state" role="alert"><h1>Menu tidak dapat dibuka</h1><p>{error}</p><p>Silakan hubungi staf jika masalah berlanjut.</p><button onClick={() => setRetry(value => value + 1)}>Coba lagi</button></section> :
            !table || !catalog || !status ? <section aria-label="Memuat menu"><div class="skeleton title-skeleton" /><div class="skeleton search-skeleton" /><div class="menu-grid">{[1, 2, 3, 4].map(n => <div class="skeleton card-skeleton" key={n} />)}</div></section> :
            showOrders && !order ? <section class="checkout-sheet" aria-label="Pesanan Saya"><a href={menuHref}>← Kembali ke menu</a><h1>Pesanan Saya</h1>{orders.length === 0 && <p>Belum ada pesanan.</p>}{orders.map(entry => <article class="cart-row" key={entry.order_id}><div><h2>{entry.order_code}</h2><p>Status bayar: {entry.payment_status}</p><p>Status pesanan: {entry.order_status}</p>{entry.queue_number ? <p>Nomor antrean: {entry.queue_number}</p> : null}<button onClick={() => setOrder(entry)}>Lihat rincian</button>{entry.payment_status === 'verified' && entry.queue_number ? <button onClick={() => setOrder(entry)}>Lihat nomor antrean</button> : entry.order_status === 'expired' || entry.order_status === 'cancelled' ? <button disabled={!open} onClick={() => repeatOrder(entry)}>Pesan ulang</button> : entry.order_status === 'awaiting_verification' ? <p>Menunggu verifikasi kasir</p> : entry.payment_status === 'not_found' ? <><p>Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p><button onClick={() => setOrder(entry)}>Coba bayar lagi</button></> : Date.parse(entry.checkout.deadline_at) > now ? <button onClick={() => setOrder(entry)}>Bayar sekarang</button> : <button disabled={!open} onClick={() => repeatOrder(entry)}>Pesan ulang</button>}</div></article>)}</section> :
            order ? <section class="checkout-sheet" aria-label="Status pembayaran"><button onClick={() => setOrder(null)}>← Kembali ke menu</button><a href={ordersHref}>Pesanan Saya</a><h1>Pesanan {order.order_code}</h1><p>Total pembayaran <strong>{formatRupiah(order.total_due_rp)}</strong></p>{order.payment_status === 'verified' ? <div role="status"><h2>Pembayaran berhasil</h2>{order.queue_number ? <p>Nomor antrean: <strong>{order.queue_number}</strong></p> : <p>Menunggu nomor antrean</p>}</div> : order.order_status === 'awaiting_verification' ? <p role="status">Menunggu verifikasi kasir</p> : order.order_status === 'expired' || order.order_status === 'cancelled' || (seconds === 0 && order.payment_status !== 'not_found') ? <div role="status"><h2>Waktu pembayaran habis</h2><button disabled={!open} onClick={() => repeatOrder(order)}>Pesan ulang</button></div> : <>{order.payment_status !== 'not_found' && <p role="timer">Sisa waktu {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}</p>}{order.payment_status === 'partial' && <p>Sisa pembayaran {formatRupiah(order.remaining_due_rp)}</p>}{order.payment_status === 'not_found' && <p>Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p>}<button disabled={busy} onClick={claimPayment}>Saya sudah bayar</button></>}</section> :
            !confirmed && serviceType === 'dine_in' ? <section class="checkout-sheet"><h1>Pesanan untuk {table.name}?</h1><button onClick={() => setConfirmed(true)}>Ya, pesanan untuk meja ini</button><button onClick={() => setServiceType('takeaway')}>Bawa pulang</button></section> :
            showCart ? <section class="checkout-sheet"><a href={cartHref} class="back-link">← Kembali ke menu</a><h1>Keranjang</h1>{cart.length === 0 ? <p>Keranjangmu masih kosong.</p> : <div class="cart-list">{cart.map((item, index) => <article class="cart-row" key={index}><div><strong>{item.name}</strong><p>{formatRupiah(item.unit_price)}</p></div><div class="quantity"><button aria-label={'Kurangi ' + item.name} onClick={() => setCart(current => changeQuantity(current, index, -1))}>−</button><span>{item.quantity}</span><button aria-label={'Tambah ' + item.name} disabled={!open} onClick={() => setCart(current => changeQuantity(current, index, 1))}>+</button></div></article>)}</div>}<div class="service-choice"><label><input type="radio" name="service" checked={serviceType === 'dine_in'} onChange={() => setServiceType('dine_in')} /> Makan di tempat</label><label><input type="radio" name="service" checked={serviceType === 'takeaway'} onChange={() => setServiceType('takeaway')} /> Bawa pulang</label></div>{serviceType === 'takeaway' && <p>Biaya bawa pulang {formatRupiah(2000)}</p>}<h2>Total {formatRupiah(total)}</h2><button disabled={!open || !cart.length || busy} onClick={submitOrder}>{uncertain ? 'Coba kirim lagi' : 'Kirim Pesanan'}</button></section> :
            <section>{orders.some(entry => !entry.access_until || Date.parse(entry.access_until) > Date.now()) && <a href={ordersHref}>Lihat pesanan saya</a>}<p class="eyebrow">Menu The Kujie</p><h1>Pilih yang kamu suka.</h1><p class="intro">Nikmati pilihan menu di {table.name}.</p>
                {!open && <div class="closed-banner" role="status">Pemesanan sedang tutup. Menu tetap dapat dilihat.</div>}
                <label class="search-label">Cari menu<input type="search" value={query} onInput={event => setQuery(event.currentTarget.value)} placeholder="Cari makanan atau minuman" /></label>
                <nav class="categories" aria-label="Kategori menu"><button class={category === 'all' ? 'active' : ''} onClick={() => setCategory('all')}>Semua</button>{catalog.categories.map(entry => <button key={entry.id} class={category === entry.id ? 'active' : ''} onClick={() => setCategory(entry.id)}>{entry.name}</button>)}</nav>
                <div class="menu-grid">{items.map(item => <article class="menu-card" key={item.id}><div class="menu-image"><span aria-hidden="true">✦</span>{item.status === 'sold_out' && <span class="sold-out">Habis</span>}</div><div class="card-body"><h2>{item.name}</h2><div class="card-bottom"><strong>{formatRupiah(item.price)}</strong><button disabled={!open || item.status !== 'available'} aria-label={'Tambah ' + item.name} onClick={() => openItem(item)}>{item.option_groups.length > 0 ? 'Pilih' : 'Tambah'}</button></div></div></article>)}</div>
                {items.length === 0 && <p class="empty-state">Menu tidak ditemukan.</p>}
            </section>}
        </main>
        {optionItem && <div class="option-backdrop" role="dialog" aria-modal="true" aria-label={'Pilih ' + optionItem.name}><section class="checkout-sheet option-sheet"><button onClick={() => setOptionItem(null)}>← Batal</button><h1>{optionItem.name}</h1><p class="intro">{formatRupiah(optionItem.price)}</p>{optionItem.option_groups.map(group => <fieldset class="service-choice" key={group.id}><legend>{group.name}{group.required ? ' (wajib)' : ''}</legend>{group.options.map(option => <label key={option.id}><input type="radio" name={group.id} checked={optionChoices[group.id] === option.id} onChange={() => setOptionChoices(current => ({ ...current, [group.id]: option.id }))} />{option.name}{option.price > 0 ? ` (+${formatRupiah(option.price)})` : ''}</label>)}</fieldset>)}<button disabled={busy} onClick={confirmOptions}>Tambah ke keranjang</button></section></div>}
        {table && catalog && status && !error && !showCart && !order && (confirmed || serviceType === 'takeaway') && <div class="cart-bar"><span>Total <strong>{formatRupiah(total)}</strong></span><a href={cartHref}>Lihat keranjang ({cart.reduce((sum, item) => sum + item.quantity, 0)})</a></div>}
    </div>;
}

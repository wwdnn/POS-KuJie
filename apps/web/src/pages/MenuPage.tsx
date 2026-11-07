import { useEffect, useRef, useState } from 'preact/hooks';
import { api, ApiError, ConnectionError, formatRupiah, type Catalog, type MenuItem, type NewOrder, type Order, type ServiceStatus, type ServiceType, type Table } from '@/lib/api';
import { loadConfirmed, loadJSON, saveConfirmed, saveOrder, saveTableToken } from '@/lib/persistence';
import { poll } from '@/lib/polling';
import { menuHref as menuHrefFor } from '@/lib/routes';
import { addItem, cartTotal, type Cart } from '@/lib/cart';
import { ErrorState, Loading } from '@/components/State';
import { MenuBrowser } from '@/components/customer/MenuBrowser';
import { OptionSheet } from '@/components/customer/OptionSheet';
import { OrdersList } from '@/components/customer/OrdersList';
import { OrderStatus } from '@/components/customer/OrderStatus';
import { CartView } from '@/components/customer/CartView';
import { TableConfirm } from '@/components/customer/TableConfirm';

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
    const [confirmed, setConfirmedState] = useState(() => loadConfirmed(token));
    const setConfirmed = (value: boolean) => { setConfirmedState(value); if (value) saveConfirmed(token); };
    const [order, setOrder] = useState<Order | null>(() => loadJSON<Order>());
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
    useEffect(() => { saveOrder(order); }, [order]);
    useEffect(() => { if (showOrders) setOrder(null); }, [showOrders]);
    useEffect(() => { if (!showOrders) return; const timer = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(timer); }, [showOrders]);
    useEffect(() => { let active = true; const refresh = () => api.orders().then(result => { if (active) { setOrders(result.items); setConnectionIssue(false); } }).catch(reason => { if (active) { if (reason instanceof ApiError && reason.status === 401) { setOrders([]); setConnectionIssue(false); } else setConnectionIssue(true); } }); refresh(); if (!showOrders) return () => { active = false; }; const stop = poll(refresh, 5000); return () => { active = false; stop(); }; }, [showOrders, token]);
    useEffect(() => {
        const controller = new AbortController();
        setError('');
        setTable(null);
        setCatalog(null);
        setStatus(null);
        setConfirmedState(loadConfirmed(token));
        api.tableContext(token, controller.signal).then(async context => {
            if (controller.signal.aborted) return;
            saveTableToken(token);
            setTable(context.table);
            const [nextCatalog, nextStatus] = await Promise.all([api.catalog(controller.signal), api.serviceStatus(controller.signal)]);
            if (!controller.signal.aborted) { setCatalog(nextCatalog); setStatus(nextStatus); }
        }).catch(reason => { if (!controller.signal.aborted) setError(reason instanceof ApiError && reason.status === 404 ? 'Kode QR tidak valid atau meja nonaktif.' : reason instanceof ConnectionError ? 'Koneksi bermasalah, menu belum bisa dimuat.' : 'Menu belum bisa dimuat.'); });
        return () => controller.abort();
    }, [token, retry]);
    useEffect(() => {
        if (!order || order.payment_status === 'verified' || order.order_status === 'expired') return;
        const clock = setInterval(() => setNow(Date.now()), 1000);
        const stopPoll = poll(() => api.getOrder(order.order_id).then(next => { setOrder(next); setConnectionIssue(false); }).catch(() => setConnectionIssue(true)), 3000);
        return () => { clearInterval(clock); stopPoll(); };
    }, [order?.order_id, order?.payment_status, order?.order_status]);
    const open = status?.ordering_open === true;
    const items = catalog?.items.filter(item => item.status !== 'inactive' && (category === 'all' || item.category_id === category) && item.name.toLocaleLowerCase('id').includes(query.toLocaleLowerCase('id'))) ?? [];
    const total = cartTotal(cart) + (serviceType === 'takeaway' && cart.length ? 2000 : 0);
    const seconds = order ? Math.max(0, Math.ceil((Date.parse(order.checkout.deadline_at) - now) / 1000)) : 0;
    const menuHref = menuHrefFor(token);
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
            {error ? <ErrorState title="Menu tidak dapat dibuka" detail={error + ' Silakan hubungi staf jika masalah berlanjut.'} onRetry={() => setRetry(value => value + 1)} /> :
            !table || !catalog || !status ? <Loading label="Memuat menu" /> :
            showOrders && !order ? <OrdersList orders={orders} open={open} now={now} onSelect={setOrder} onRepeat={repeatOrder} menuHref={menuHref} /> :
            order ? <OrderStatus order={order} seconds={seconds} busy={busy} open={open} onBack={() => setOrder(null)} ordersHref={ordersHref} onClaim={claimPayment} onRepeat={repeatOrder} /> :
            !confirmed && serviceType === 'dine_in' ? <TableConfirm table={table} open={open} ordersHref={ordersHref} hasOrders={orders.length > 0} onConfirm={() => setConfirmed(true)} onTakeaway={() => setServiceType('takeaway')} /> :
            showCart ? <CartView cart={cart} total={total} open={open} busy={busy} uncertain={uncertain} serviceType={serviceType} cartHref={cartHref} setCart={setCart} onServiceType={setServiceType} onSubmit={submitOrder} /> :
            <MenuBrowser table={table} open={open} orders={orders} ordersHref={ordersHref} catalog={catalog} category={category} query={query} items={items} onCategory={setCategory} onQuery={setQuery} onAdd={openItem} />}
        </main>
        {optionItem && <OptionSheet item={optionItem} choices={optionChoices} busy={busy} onChoice={(groupId: string, optionId: string) => setOptionChoices(current => ({ ...current, [groupId]: optionId }))} onCancel={() => setOptionItem(null)} onConfirm={confirmOptions} />}
        {table && catalog && status && !error && !showCart && !order && (confirmed || serviceType === 'takeaway') && <div class="cart-bar"><span>Total <strong>{formatRupiah(total)}</strong></span><a href={cartHref}>Lihat keranjang ({cart.reduce((sum, item) => sum + item.quantity, 0)})</a></div>}
    </div>;
}

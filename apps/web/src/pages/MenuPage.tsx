import { uuid } from '../lib/uuid';
import { useEffect, useRef, useState } from 'preact/hooks';
import type { ComponentChildren } from 'preact';
import { api, ApiError, ConnectionError, type Catalog, type MenuItem, type NewOrder, type Order, type ServiceStatus, type ServiceType, type Table } from '@/lib/api';
import { loadConfirmed, loadJSON, loadPending, rememberKitchen, removedFor, saveConfirmed, savePending, saveOrder } from '@/lib/persistence';
import { poll, pollVisible } from '@/lib/polling';
import { now as serverNow } from '@/lib/clock';
import { BACK_EVENT, menuHref as menuHrefFor } from '@/lib/routes';
import { addItem, cartTotal, changeQuantity, type Cart } from '@/lib/cart';
import { ErrorState, Loading, type Notice } from '@/components/State';
import { MenuBrowser } from '@/components/customer/MenuBrowser';
import { OptionSheet, type OptionSelection } from '@/components/customer/OptionSheet';
import { OrdersList } from '@/components/customer/OrdersList';
import { OrderStatus } from '@/components/customer/OrderStatus';
import { CartView } from '@/components/customer/CartView';
import { TableConfirm } from '@/components/customer/TableConfirm';

type Props = { token: string; reserve?: boolean; showCart?: boolean; showOrders?: boolean; cart: Cart; setCart: (update: (current: Cart) => Cart) => void; cartDiscarded?: boolean };
const CATALOG_POLL_MS = 15000;
const RESERVE_TABLE: Table = { table_id: '', name: 'Reserve', code: 'reserve', active: true };
export function MenuPage({ token, reserve = false, showCart = false, showOrders = false, cart, setCart, cartDiscarded = false }: Props) {
    const [table, setTable] = useState<Table | null>(null);
    const [catalog, setCatalog] = useState<Catalog | null>(null);
    const [status, setStatus] = useState<ServiceStatus | null>(null);
    const [error, setError] = useState('');
    const [retry, setRetry] = useState(0);
    const [category, setCategory] = useState('all');
    const [query, setQuery] = useState('');
    const [serviceType, setServiceType] = useState<ServiceType>(reserve ? 'reserve' : 'dine_in');
    const [confirmed, setConfirmedState] = useState(() => reserve || loadConfirmed(token));
    const setConfirmed = (value: boolean) => { setConfirmedState(value); if (value) saveConfirmed(token); };
    const [order, setOrder] = useState<Order | null>(() => { const saved = loadJSON<Order>(); return saved && typeof saved.order_id === 'string' && Number.isFinite(Date.parse(saved.checkout?.deadline_at)) ? saved : null; }); // order korup/versi lama: abaikan, polling /orders memulihkan
    const [orders, setOrders] = useState<Order[]>([]);
    const [connectionIssue, setConnectionIssue] = useState(false);
    const [uncertain, setUncertain] = useState(false);
    const [online, setOnline] = useState(navigator.onLine);
    const [notice, setNotice] = useState(cartDiscarded ? 'Keranjang lama tidak bisa dipulihkan dan dikosongkan.' : '');
    const [busy, setBusy] = useState(false);
    const [now, setNow] = useState(serverNow());
    const [optionItem, setOptionItem] = useState<MenuItem | null>(null);
    const pendingOrder = useRef<NewOrder | null>(loadPending<NewOrder>());
    const sending = useRef(false);
    useEffect(() => { const update = () => setOnline(navigator.onLine); window.addEventListener('online', update); window.addEventListener('offline', update); return () => { window.removeEventListener('online', update); window.removeEventListener('offline', update); }; }, []);
    useEffect(() => { saveOrder(order); if (order) rememberKitchen(order); }, [order]);
    useEffect(() => { if (showOrders) setOrder(null); }, [showOrders]);
    useEffect(() => { const back = () => setOrder(null); window.addEventListener(BACK_EVENT, back); return () => window.removeEventListener(BACK_EVENT, back); }, []);
    useEffect(() => { if (!showOrders) return; const timer = setInterval(() => setNow(serverNow()), 1000); return () => clearInterval(timer); }, [showOrders]);
    useEffect(() => { let active = true; const refresh = () => api.orders().then(result => { if (active) { setOrders(result.items); setConnectionIssue(false); } }).catch(reason => { if (active) { if (reason instanceof ApiError && reason.status === 401) { setOrders([]); setConnectionIssue(false); return; } setConnectionIssue(true); } throw reason; }); refresh().catch(() => undefined); if (!showOrders) return () => { active = false; }; const stop = poll(refresh, 5000); return () => { active = false; stop(); }; }, [showOrders, token]);
    useEffect(() => {
        const controller = new AbortController();
        setError('');
        setTable(null);
        setCatalog(null);
        setStatus(null);
        setConfirmedState(reserve || loadConfirmed(token));
        // Tautan reserve umum tidak punya meja (FR84): tidak ada table-context, sesi dibuat dengan entry 'reserve'.
        (reserve ? Promise.resolve({ table: RESERVE_TABLE }) : api.tableContext(token, controller.signal)).then(async context => {
            if (controller.signal.aborted) return;
            setTable(context.table);
            const [nextCatalog, nextStatus] = await Promise.all([api.catalog(controller.signal), api.serviceStatus(controller.signal)]);
            if (!controller.signal.aborted) { setCatalog(nextCatalog); setStatus(nextStatus); }
        }).catch(reason => { if (!controller.signal.aborted) setError(reason instanceof ApiError && reason.status === 404 ? 'Kode QR tidak valid atau meja nonaktif.' : reason instanceof ConnectionError ? 'Koneksi bermasalah, menu belum bisa dimuat.' : 'Menu belum bisa dimuat.'); });
        return () => controller.abort();
    }, [token, retry, reserve]);
    const ready = Boolean(table && catalog && status);
    const lastCatalog = useRef('');
    // Katalog segar tiap 15 dtk (jeda saat tab tersembunyi) agar menu Habis muncul tanpa muat ulang. Server belum mengirim ETag, jadi bandingkan isi di klien.
    useEffect(() => {
        if (!ready) return;
        let active = true;
        const stop = pollVisible(() => api.catalog().then(next => { const sig = JSON.stringify(next); if (active && sig !== lastCatalog.current) { lastCatalog.current = sig; setCatalog(next); } }), CATALOG_POLL_MS);
        return () => { active = false; stop(); };
    }, [ready, token]);
    useEffect(() => {
        if (!order || order.payment_status === 'verified' || order.order_status === 'expired') return;
        const clock = setInterval(() => setNow(serverNow()), 1000);
        const stopPoll = poll(() => api.getOrder(order.order_id).then(next => { setOrder(prev => prev?.order_id === next.order_id ? next : prev); setConnectionIssue(false); }).catch(reason => { if (reason instanceof ApiError && reason.status === 404) { lost(); return; } setConnectionIssue(true); throw reason; }), 3000);
        return () => { clearInterval(clock); stopPoll(); };
    }, [order?.order_id, order?.payment_status, order?.order_status]);
    const open = status?.ordering_open === true;
    const takeawayFee = status?.takeaway_fee_rp ?? 0;
    const items = catalog?.items.filter(item => item.status !== 'inactive' && (category === 'all' || item.category_id === category) && item.name.toLocaleLowerCase('id').includes(query.toLocaleLowerCase('id'))) ?? [];
    const total = cartTotal(cart) + (serviceType === 'takeaway' && cart.length ? takeawayFee : 0);
    const seconds = order ? Math.max(0, Math.ceil((Date.parse(order.checkout.deadline_at) - now) / 1000)) : 0;
    const menuHref = menuHrefFor(token, reserve);
    const ordersHref = menuHref + '/orders';
    function repeatOrder(source: Order) {
        const lines = source.items ?? [];
        if (lines.length === 0) { setOrder(null); setNotice('Semua menu pesananmu tidak tersedia. Pilih menu lain.'); window.location.hash = menuHref; return; }
        const available = lines.map(line => ({ line, menu: catalog?.items.find(item => item.id === line.menu_id) })).filter(entry => entry.menu?.status === 'available');
        if (available.length !== lines.length) { setNotice('Sebagian menu tidak tersedia. Tinjau ulang sebelum memesan.'); return; }
        const optionsChanged = lines.some(line => { const menu = catalog?.items.find(item => item.id === line.menu_id); return line.options.some(option => !menu?.option_groups.some(group => group.id === option.group_id && group.options.some(choice => choice.id === option.option_id))); });
        if (optionsChanged) { setNotice('Sebagian pilihan menu sudah berubah. Pesan ulang dibatalkan, pilih ulang dari menu.'); return; }
        setCart(() => available.map(({ line, menu }) => ({ menu_item_id: menu!.id, name: menu!.name, quantity: line.quantity, notes: line.notes, options: line.options.map(option => { const group = menu!.option_groups.find(entry => entry.id === option.group_id); const choice = group?.options.find(entry => entry.id === option.option_id); return group && choice ? { group_id: group.id, option_id: choice.id } : null; }).filter((option): option is { group_id: string; option_id: string } => Boolean(option)), unit_price: menu!.price + line.options.reduce((sum, option) => sum + (menu!.option_groups.flatMap(group => group.options).find(choice => choice.id === option.option_id)?.price ?? 0), 0) })));
        clearPending();
        setOrder(null);
        setServiceType(source.service_type);
        setConfirmed(true);
        setNotice('Tinjau ulang total dan ketersediaan sebelum mengirim pesanan baru.');
        window.location.hash = menuHref + '/cart';
    }
    async function submitOrder() {
        if (!table || sending.current || !cart.length) return;
        sending.current = true; // klik ganda sinkron: busy (state) baru terlihat setelah render
        setBusy(true);
        setNotice('');
        try {
            const payload = pendingOrder.current || { order_id: uuid(), service_type: serviceType, accepted_total_rp: total, items: cart.map(item => ({ item_id: uuid(), menu_id: item.menu_item_id, quantity: item.quantity, notes: item.notes, option_ids: item.options.map(option => option.option_id) })) };
            pendingOrder.current = payload;
            savePending(payload);
            if (uncertain) {
                // Respons sebelumnya hilang: tanyakan server dulu sebelum mengirim ulang.
                const found = await api.submission(payload.order_id);
                if (found.state === 'created') return finishOrder(found.order);
            }
            await api.ensureSession(table.table_id);
            finishOrder(await api.createOrder(payload));
        } catch (reason) {
            if (reason instanceof ApiError && reason.code === 'REPRICE_REQUIRED') {
                setNotice('Harga berubah, tinjau ulang pesanan.');
                clearPending();
                try { const refreshed = await api.catalog(); setCatalog(refreshed); setCart(current => current.map(item => { const menu = refreshed.items.find(entry => entry.id === item.menu_item_id); const optionsPrice = item.options.reduce((sum, option) => sum + (menu?.option_groups.find(group => group.id === option.group_id)?.options.find(entry => entry.id === option.option_id)?.price ?? 0), 0); return menu ? { ...item, unit_price: menu.price + optionsPrice } : item; })); } catch { setNotice('Harga berubah, tinjau ulang pesanan. Gagal memuat harga terbaru.'); }
            } else if (reason instanceof ApiError && reason.status === 404) {
                // Menu habis/nonaktif sejak masuk keranjang (FR72): buang barisnya, pelanggan meninjau ulang total.
                clearPending();
                try {
                    const refreshed = await api.catalog(); setCatalog(refreshed);
                    const gone = new Set(cart.filter(line => refreshed.items.find(entry => entry.id === line.menu_item_id)?.status !== 'available').map(line => line.name));
                    setCart(current => current.filter(line => refreshed.items.find(entry => entry.id === line.menu_item_id)?.status === 'available'));
                    setNotice((gone.size ? [...gone].join(', ') + ' sudah habis dan dikeluarkan. ' : '') + 'Tinjau ulang pesanan sebelum mengirim.');
                } catch { setNotice('Ada menu yang sudah habis. Muat ulang halaman lalu tinjau pesanan.'); }
            } else if (reason instanceof ApiError && reason.code === 'ACTIVE_UNPAID_ORDER') {
                // Tab lain sudah membuat pesanan: lanjutkan yang itu, jangan buat kedua.
                clearPending();
                try { const existing = (await api.orders()).items.find(entry => entry.order_status === 'awaiting_payment' || entry.order_status === 'awaiting_kitchen'); if (existing) { setOrder(existing); setNotice('Kamu masih punya pesanan yang belum dibayar. Lanjutkan pembayaran ini.'); } else setNotice('Masih ada pesanan belum lunas.'); } catch { setNotice('Masih ada pesanan belum lunas. Buka Pesanan Saya.'); }
            } else if (reason instanceof ApiError && reason.code === 'ORDER_RATE_LIMITED') {
                // Diblokir sementara oleh server (batas pesanan per IP): pesanan tetap tersimpan, tidak dikirim ulang otomatis.
                setNotice(reason.message);
            } else if (reason instanceof ConnectionError) { setConnectionIssue(true); setUncertain(true); setNotice('Hasil kirim belum pasti. Keranjang tetap tersimpan. Coba lagi, kami cek dulu apakah pesananmu sudah masuk.'); }
            else { clearPending(); setNotice(reason instanceof Error ? reason.message : 'Pesanan gagal dikirim.'); }
        } finally { sending.current = false; setBusy(false); }
    }
    // Sesi diganti (cookie hilang): pesanan lama tidak terbaca di sesi baru, jangan buntu di layar bayar.
    function lost() { setOrder(null); setNotice('Sesi berakhir dan pesanan tidak terbaca lagi. Jika sudah membayar, hubungi kasir dengan kode pesananmu.'); }
    function clearPending() { pendingOrder.current = null; savePending(null); }
    function finishOrder(created: Order) {
        clearPending();
        setOrder(created);
        setCart(() => []);
        setUncertain(false);
        setConnectionIssue(false);
        setNow(serverNow());
    }
    async function claimPayment() {
        if (!order || sending.current) return;
        sending.current = true;
        setBusy(true);
        try { setOrder(await api.claimPayment(order.order_id)); }
        catch (reason) {
            if (reason instanceof ApiError && reason.status === 404) lost();
            else if (reason instanceof ApiError && reason.code === 'PAYMENT_WINDOW_EXPIRED') setOrder({ ...order, order_status: 'expired' });
            else if (reason instanceof ConnectionError) {
                // Jangan bilang gagal atau sukses sebelum status resmi ditemukan.
                setNotice('Hasil klaim belum pasti. Kami cek status resmi, kamu tidak perlu membayar ulang.');
                try { setOrder(await api.getOrder(order.order_id)); } catch { /* polling akan mencoba lagi */ }
            } else setNotice(reason instanceof Error ? reason.message : 'Klaim pembayaran gagal.');
        } finally { sending.current = false; setBusy(false); }
    }
    function openItem(item: MenuItem) {
        if (item.option_groups.length === 0) { setCart(current => addItem(current, { menu_item_id: item.id, name: item.name, unit_price: item.price, options: [], notes: '', quantity: 1 })); return; }
        setOptionItem(item);
    }
    function confirmOptions(selection: OptionSelection) {
        if (!optionItem) return;
        const chosen = optionItem.option_groups.flatMap(group => group.options.filter(option => selection.optionIds[group.id]?.includes(option.id)).map(option => ({ group_id: group.id, option_id: option.id, price: option.price })));
        setCart(current => addItem(current, { menu_item_id: optionItem.id, name: optionItem.name, unit_price: optionItem.price + chosen.reduce((sum, entry) => sum + entry.price, 0), options: chosen.map(({ group_id, option_id }) => ({ group_id, option_id })), notes: selection.notes, quantity: selection.quantity }));
        setOptionItem(null);
        setNotice('');
    }
    const cartHref = menuHref + '/cart';
    const notices: Notice[] = [...(!online || connectionIssue ? [{ role: 'status' as const, text: online ? 'Koneksi terganggu. Coba lagi.' : 'Sedang offline. Sambungkan internet untuk melanjutkan.' }] : []), ...(notice ? [{ role: 'alert' as const, text: notice, onDismiss: () => setNotice('') }] : []), ...(table && status && !open ? [{ role: 'status' as const, text: 'Pemesanan sedang tutup. Menu tetap dapat dilihat.' }] : [])];
    const counts: Record<string, number> = {};
    for (const line of cart) counts[line.menu_item_id] = (counts[line.menu_item_id] ?? 0) + line.quantity;
    const quantity = cart.reduce((sum, line) => sum + line.quantity, 0);
    function removeOne(item: MenuItem) { // baris terakhir untuk menu ini; opsi berbeda diubah dari keranjang
        const index = cart.map(line => line.menu_item_id).lastIndexOf(item.id);
        if (index >= 0) setCart(current => changeQuantity(current, index, -1));
    }
    const needsConfirm = !reserve && !confirmed && serviceType === 'dine_in';
    const shell = (children: ComponentChildren) => <div id="kujie-preview"><main id="kujie-menu" aria-label="Menu pelanggan Ku Jie">{children}</main></div>;
    if (error) return shell(<ErrorState title="Menu tidak dapat dibuka" detail={error + ' Silakan hubungi staf jika masalah berlanjut.'} onRetry={() => setRetry(value => value + 1)} />);
    if (!table || !catalog || !status) return shell(<Loading label="Memuat menu" />);
    if (showOrders && !order) return <OrdersList orders={orders} open={open} now={now} onSelect={setOrder} onRepeat={repeatOrder} menuHref={menuHref} />;
    if (order) return <OrderStatus order={order} removed={removedFor(order)} seconds={seconds} busy={busy} open={open} notices={notices} ordersHref={ordersHref} onClaim={claimPayment} onRepeat={repeatOrder} loadReceipt={api.receipt} />;
    return shell(<>
        {showCart && !needsConfirm
            ? <CartView cart={cart} catalog={catalog} total={total} subtotal={cartTotal(cart)} takeawayFee={takeawayFee} open={open} busy={busy} uncertain={uncertain} serviceType={serviceType} menuHref={menuHref} notices={notices} setCart={setCart} onServiceType={setServiceType} onSubmit={submitOrder} />
            : <MenuBrowser table={table} takeaway={serviceType === 'takeaway'} reserve={reserve} open={open} hasOrders={orders.some(entry => !entry.access_until || Date.parse(entry.access_until) > now)} latest={orders[0]} ordersHref={ordersHref} cartHref={cartHref} catalog={catalog} category={category} query={query} items={items} counts={counts} total={cartTotal(cart)} quantity={quantity} notices={notices} onCategory={setCategory} onQuery={setQuery} onAdd={openItem} onRemove={removeOne} />}
        {needsConfirm && <TableConfirm table={table} open={open} ordersHref={ordersHref} hasOrders={orders.length > 0} onConfirm={() => setConfirmed(true)} onTakeaway={() => setServiceType('takeaway')} />}
        {optionItem && <OptionSheet item={optionItem} busy={busy} onCancel={() => setOptionItem(null)} onConfirm={confirmOptions} />}
    </>);
}

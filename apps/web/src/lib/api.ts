import { syncClock } from './clock';
import { ParseError, arr, bool, num, oneOf, rec, str } from './parse';
export { formatRupiah } from './money';
export type Category = { id: string; name: string };
export type MenuOption = { id: string; name: string; price: number };
export type OptionGroup = { id: string; name: string; min: number; max: number; required: boolean; options: MenuOption[] };
export type MenuItem = { id: string; category_id: string; name: string; description: string; image_url: string; price: number; status: 'available' | 'sold_out' | 'inactive'; option_groups: OptionGroup[] };
export type Table = { table_id: string; name: string; code: string; active: boolean };
export type TableContext = { table: Table; confirm_required: boolean };
export type Catalog = { categories: Category[]; items: MenuItem[] };
export type ServiceStatus = { ordering_open: boolean; status: string; takeaway_fee_rp: number };
export type CustomerSession = { session_id: string };
export type ServiceType = 'dine_in' | 'takeaway' | 'reserve';
const ORDER_STATUS = ['awaiting_kitchen', 'reserve_paid', 'awaiting_payment', 'awaiting_verification', 'expired', 'queued', 'cancelled', 'completed'] as const;
const PAYMENT_STATUS = ['unpaid', 'partial', 'verified', 'not_found', 'late_arrival'] as const;
export type Order = { order_id: string; order_code: string; service_type: ServiceType; order_status: typeof ORDER_STATUS[number] | 'unknown'; payment_status: typeof PAYMENT_STATUS[number] | 'unknown'; total_due_rp: number; remaining_due_rp: number; queue_number: number | null; checkout: { started_at: string; deadline_at: string }; items?: { item_id: string; menu_id?: string; name: string; quantity: number; notes: string; options: { name: string; price_rp: number; option_id?: string; group_id?: string }[]; unit_price_rp: number; line_total_rp: number }[]; access_until?: string; cancel_reason?: string; takeaway_fee_rp: number; payment_instructions: PaymentInstructions | null; fulfillment?: Progress[]; refund?: Refund; receipt_available?: boolean };
export type Progress = { required_qty: number; produced_qty: number; delivered_qty: number };
export type Refund = { status: 'none' | 'pending' | 'done'; total_rp: number; paid_rp: number; pending_rp: number };
export type ReceiptPayment = { method: string; amount_rp: number; verified_at: string };
export type PaymentInstructions = { merchant_name: string; qr_url: string };
export type NewOrder = { order_id: string; service_type: ServiceType; accepted_total_rp: number; items: { item_id: string; menu_id: string; quantity: number; notes: string; option_ids: string[] }[] };
type RawCatalog = { categories: { category_id: string; name: string; active: boolean }[]; items: { menu_id: string; category_id: string; name: string; description: string; image_url: string; price_rp: number; active: boolean; available: boolean; option_group_ids: string[] }[]; option_groups: { group_id: string; name: string; min: number; max: number; required: boolean; options: { option_id: string; name: string; price_rp: number; active: boolean }[] }[] };
export class ApiError extends Error { constructor(message: string, public status: number, public code = '') { super(message); } }
export class ConnectionError extends Error {}
export { ParseError } from './parse';
const base = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '') + '/api/v1/customer';
let csrf = '';
const mutating = (init: RequestInit) => init.method !== undefined && init.method !== 'GET';
// null = belum ada sesi; '' = sesi reserve (tanpa meja, FR84).
let sessionTable: string | null = null;
async function loadCSRF(signal?: AbortSignal): Promise<string> {
    const body = rec(await send<unknown>('/csrf-token', {}, signal), 'csrf');
    csrf = str(body.csrf_token, 'csrf_token');
    sessionTable = typeof body.table_id === 'string' ? body.table_id : ''; // sesi reserve: tanpa meja
    return csrf;
}
// tableId '' = sesi reserve. Sesi yang masih hidup untuk meja ini dipakai ulang, supaya tab/muat ulang tidak membuat sesi baru (FR38: satu tagihan terbuka per sesi).
async function ensureSession(tableId: string, signal?: AbortSignal): Promise<void> {
    try { await loadCSRF(signal); if (sessionTable === tableId) return; } catch (reason) { if (!(reason instanceof ApiError) || reason.status !== 401) throw reason; }
    await createSession(tableId, signal);
}
let creating: Promise<{ session_id: string }> | null = null;
// Beberapa 401 bersamaan berbagi satu pembuatan sesi.
function createSession(tableId: string, signal?: AbortSignal) {
    creating ??= openSession(tableId, signal).finally(() => { creating = null; });
    return creating;
}
async function openSession(tableId: string, signal?: AbortSignal) {
    const v = await send<unknown>('/sessions', { method: 'POST', body: JSON.stringify(tableId ? { table_id: tableId } : { entry: 'reserve' }) }, signal);
    const r = rec(v, 'session');
    if (typeof r.csrf_token === 'string') csrf = r.csrf_token;
    sessionTable = tableId;
    return { session_id: str(r.session_id, 'session_id') };
}
async function send<T>(path: string, init: RequestInit, signal?: AbortSignal): Promise<T> {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 10000);
    const onAbort = () => controller.abort();
    signal?.addEventListener('abort', onAbort, { once: true });
    try {
        let response: Response;
        try { response = await fetch(base + path, { ...init, credentials: 'include', signal: controller.signal, headers: { 'Content-Type': 'application/json', ...init.headers } }); }
        catch { throw new ConnectionError('Koneksi terputus atau hasil belum pasti. Coba lagi.'); }
        if (!response.ok) {
            const problem = await response.json().catch(() => ({})) as { code?: string; detail?: string };
            throw new ApiError(problem.detail || 'Gagal memuat data. Coba lagi.', response.status, problem.code);
        }
        const body = await response.json().catch(() => null) as { data?: T; meta?: { server_time?: unknown } } | null;
        syncClock(body?.meta?.server_time);
        if (!body || body.data === undefined) throw new ParseError('data');
        return body.data;
    } finally {
        clearTimeout(timeout);
        signal?.removeEventListener('abort', onAbort);
    }
}
// Mutasi membawa X-CSRF-Token; 403 sekali dicoba ulang dengan token baru (aman: order memakai Idempotency-Key).
// 401 = cookie sesi hilang: buat sesi baru untuk meja yang sama lalu coba sekali lagi.
async function request<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
    try { return await attempt<T>(path, init, signal); }
    catch (reason) {
        if (!(reason instanceof ApiError) || reason.status !== 401 || sessionTable === null || path.startsWith('/table-contexts') || path === '/orders') throw reason; // POST /orders: idempotensi per sesi, jangan kirim ulang di sesi baru
        await createSession(sessionTable, signal);
        return attempt<T>(path, init, signal);
    }
}
async function attempt<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
    if (!mutating(init)) return send<T>(path, init, signal);
    const withToken = async (token: string) => send<T>(path, { ...init, headers: { ...init.headers, 'X-CSRF-Token': token } }, signal);
    try { return await withToken(csrf || await loadCSRF(signal)); }
    catch (reason) {
        if (!(reason instanceof ApiError) || reason.status !== 403) throw reason;
        return withToken(await loadCSRF(signal));
    }
}
function parseInstructions(v: unknown): PaymentInstructions | null {
    if (v === null || v === undefined) return null;
    const r = rec(v, 'payment_instructions');
    const path = str(r.qr_url, 'qr_url');
    return { merchant_name: str(r.merchant_name, 'merchant_name'), qr_url: /^https?:\/\//.test(path) ? path : (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '') + path };
}
export type SubmissionLookup = { state: 'created'; order: Order } | { state: 'not_found' };
function parseRefund(v: unknown): Refund {
    if (typeof v !== 'object' || v === null) return { status: 'none', total_rp: 0, paid_rp: 0, pending_rp: 0 };
    const r = v as Record<string, unknown>;
    return { status: r.status === 'pending' || r.status === 'done' ? r.status : 'none', total_rp: num(r.total_rp, 'total_rp'), paid_rp: num(r.paid_rp, 'paid_rp'), pending_rp: num(r.pending_rp, 'pending_rp') };
}
function parseOrder(v: unknown): Order {
    const o = rec(v, 'order');
    const checkout = rec(o.checkout, 'checkout');
    return {
        ...(o as unknown as Order),
        order_id: str(o.order_id, 'order_id'), order_code: str(o.order_code, 'order_code'),
        service_type: o.service_type === 'takeaway' || o.service_type === 'reserve' ? o.service_type : 'dine_in',
        order_status: oneOf(o.order_status, ORDER_STATUS), payment_status: oneOf(o.payment_status, PAYMENT_STATUS),
        total_due_rp: num(o.total_due_rp, 'total_due_rp'), remaining_due_rp: num(o.remaining_due_rp, 'remaining_due_rp'),
        queue_number: typeof o.queue_number === 'number' && o.queue_number > 0 ? o.queue_number : null, // server memakai 0 untuk 'belum ada nomor'
        takeaway_fee_rp: typeof o.takeaway_fee_rp === 'number' ? o.takeaway_fee_rp : 0,
        payment_instructions: parseInstructions(o.payment_instructions),
        fulfillment: Array.isArray(o.fulfillment) ? o.fulfillment.map(p => { const r = rec(p, 'fulfillment'); return { required_qty: num(r.required_qty, 'required_qty'), produced_qty: num(r.produced_qty, 'produced_qty'), delivered_qty: num(r.delivered_qty, 'delivered_qty') }; }) : [],
        refund: parseRefund(o.refund),
        receipt_available: typeof o.receipt === 'object' && o.receipt !== null && (o.receipt as { available?: unknown }).available === true,
        checkout: { started_at: str(checkout.started_at, 'started_at'), deadline_at: str(checkout.deadline_at, 'deadline_at') },
        items: arr(o.items, 'items').map(item => { const i = rec(item, 'item'); return { ...(i as unknown as NonNullable<Order['items']>[number]), item_id: str(i.item_id, 'item_id'), name: str(i.name, 'name'), quantity: num(i.quantity, 'quantity'), unit_price_rp: num(i.unit_price_rp, 'unit_price_rp'), line_total_rp: num(i.line_total_rp, 'line_total_rp'), notes: typeof i.notes === 'string' ? i.notes : '', options: arr(i.options, 'options') as NonNullable<Order['items']>[number]['options'] }; }),
    };
}
function parseCatalog(v: unknown): RawCatalog {
    const c = rec(v, 'catalog');
    const categories = arr(c.categories, 'categories').map(x => { const r = rec(x, 'category'); return { category_id: str(r.category_id, 'category_id'), name: str(r.name, 'name'), active: bool(r.active, 'active') }; });
    const items = arr(c.items, 'items').map(x => { const r = rec(x, 'item'); return { menu_id: str(r.menu_id, 'menu_id'), category_id: str(r.category_id, 'category_id'), name: str(r.name, 'name'), description: typeof r.description === 'string' ? r.description : '', image_url: typeof r.image_url === 'string' ? r.image_url : '', price_rp: num(r.price_rp, 'price_rp'), active: bool(r.active, 'active'), available: bool(r.available, 'available'), option_group_ids: arr(r.option_group_ids, 'option_group_ids').map(id => str(id, 'option_group_id')) }; });
    const option_groups = arr(c.option_groups, 'option_groups').map(x => { const r = rec(x, 'group'); return { group_id: str(r.group_id, 'group_id'), name: str(r.name, 'name'), min: num(r.min, 'min'), max: num(r.max, 'max'), required: bool(r.required, 'required'), options: arr(r.options, 'options').map(y => { const p = rec(y, 'option'); return { option_id: str(p.option_id, 'option_id'), name: str(p.name, 'name'), price_rp: num(p.price_rp, 'price_rp'), active: bool(p.active, 'active') }; }) }; });
    return { categories, items, option_groups };
}
function parseTableContext(v: unknown): TableContext {
    const c = rec(v, 'table_context');
    const t = rec(c.table, 'table');
    return { table: { table_id: str(t.table_id, 'table_id'), name: str(t.name, 'name'), code: str(t.code, 'code'), active: bool(t.active, 'active') }, confirm_required: bool(c.confirm_required, 'confirm_required') };
}
function parseStatus(v: unknown): ServiceStatus { const r = rec(v, 'service_status'); return { ordering_open: bool(r.ordering_open, 'ordering_open'), status: str(r.status, 'status'), takeaway_fee_rp: num(r.takeaway_fee_rp, 'takeaway_fee_rp') }; }
export const api = {
    tableContext: (code: string, signal?: AbortSignal) => request<unknown>('/table-contexts/' + encodeURIComponent(code), {}, signal).then(parseTableContext),
    catalog: async (signal?: AbortSignal): Promise<Catalog> => {
        const raw = parseCatalog(await request<unknown>('/catalog', {}, signal));
        return {
            categories: raw.categories.filter(category => category.active).map(category => ({ id: category.category_id, name: category.name })),
            items: raw.items.map(item => ({ id: item.menu_id, category_id: item.category_id, name: item.name, description: item.description, image_url: item.image_url, price: item.price_rp, status: !item.active ? 'inactive' as const : item.available ? 'available' as const : 'sold_out' as const, option_groups: (item.option_group_ids ?? []).map(id => raw.option_groups.find(group => group.group_id === id)).filter((group): group is RawCatalog['option_groups'][number] => Boolean(group)).map(group => ({ id: group.group_id, name: group.name, min: group.min, max: group.max, required: group.required, options: (group.options ?? []).filter(option => option.active).map(option => ({ id: option.option_id, name: option.name, price: option.price_rp })) })) })),
        };
    },
    serviceStatus: (signal?: AbortSignal) => request<unknown>('/service-status', {}, signal).then(parseStatus),
    // Sesi menerbitkan CSRF-nya sendiri, jadi tidak boleh minta token lebih dulu (tanpa cookie, /csrf-token 401).
    createSession, ensureSession,
    createOrder: (order: NewOrder) => request<unknown>('/orders', { method: 'POST', headers: { 'Idempotency-Key': order.order_id }, body: JSON.stringify(order) }).then(parseOrder),
    claimPayment: (orderId: string) => request<unknown>('/orders/' + encodeURIComponent(orderId) + '/payment-claims', { method: 'POST' }).then(parseOrder),
    // Hasil kirim belum pasti: tanyakan server sebelum kirim ulang. 404 = pesanan memang belum ada.
    submission: (orderId: string): Promise<SubmissionLookup> => request<unknown>('/submissions/' + encodeURIComponent(orderId))
        .then(v => ({ state: 'created' as const, order: parseOrder(rec(v, 'submission').order) }))
        .catch(reason => { // 401 = sesi belum pernah terbentuk (kirim pertama putus sebelum sesi): berarti memang belum ada pesanan.
            if (reason instanceof ApiError && (reason.status === 404 || reason.status === 401)) return { state: 'not_found' as const }; throw reason; }),
    receipt: (orderId: string): Promise<ReceiptPayment[]> => request<unknown>('/orders/' + encodeURIComponent(orderId) + '/receipt')
        .then(v => arr(rec(v, 'receipt').payments, 'payments').map(p => { const r = rec(p, 'payment'); return { method: str(r.method, 'method'), amount_rp: num(r.amount_rp, 'amount_rp'), verified_at: str(r.verified_at, 'verified_at') }; })),
    getOrder: (orderId: string) => request<unknown>('/orders/' + encodeURIComponent(orderId)).then(parseOrder),
    orders: () => request<unknown>('/orders').then(v => ({ items: arr(rec(v, 'orders').items, 'items').map(parseOrder) })),
};

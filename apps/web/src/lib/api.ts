export type Category = { id: string; name: string };
export type MenuOption = { id: string; name: string; price: number };
export type OptionGroup = { id: string; name: string; min: number; max: number; required: boolean; options: MenuOption[] };
export type MenuItem = { id: string; category_id: string; name: string; price: number; status: 'available' | 'sold_out' | 'inactive'; option_groups: OptionGroup[] };
export type Table = { table_id: string; name: string; code: string; active: boolean };
export type TableContext = { table: Table; confirm_required: boolean };
export type Catalog = { categories: Category[]; items: MenuItem[] };
export type ServiceStatus = { ordering_open: boolean; status: string };
export type CustomerSession = { session_id: string };
export type ServiceType = 'dine_in' | 'takeaway';
export type Order = { order_id: string; order_code: string; service_type: ServiceType; order_status: 'awaiting_payment' | 'awaiting_verification' | 'expired' | 'queued' | 'cancelled'; payment_status: 'unpaid' | 'partial' | 'verified' | 'not_found'; total_due_rp: number; remaining_due_rp: number; queue_number: number | null; checkout: { started_at: string; deadline_at: string }; items?: { item_id: string; menu_id?: string; name: string; quantity: number; notes: string; options: { name: string; price_rp: number; option_id?: string; group_id?: string }[]; unit_price_rp: number; line_total_rp: number }[]; access_until?: string; cancel_reason?: string };
export type NewOrder = { order_id: string; service_type: ServiceType; accepted_total_rp: number; items: { item_id: string; menu_id: string; quantity: number; notes: string; option_ids: string[] }[] };
type RawCatalog = { categories: { category_id: string; name: string; active: boolean }[]; items: { menu_id: string; category_id: string; name: string; price_rp: number; active: boolean; available: boolean; option_group_ids: string[] }[]; option_groups: { group_id: string; name: string; min: number; max: number; required: boolean; options: { option_id: string; name: string; price_rp: number; active: boolean }[] }[] };
export class ApiError extends Error { constructor(message: string, public status: number, public code = '') { super(message); } }
export class ConnectionError extends Error {}
const base = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '') + '/api/v1/customer';
async function request<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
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
        const body = await response.json() as { data: T };
        return body.data;
    } finally {
        clearTimeout(timeout);
        signal?.removeEventListener('abort', onAbort);
    }
}
export const api = {
    tableContext: (code: string, signal?: AbortSignal) => request<TableContext>('/table-contexts/' + encodeURIComponent(code), {}, signal),
    catalog: async (signal?: AbortSignal): Promise<Catalog> => {
        const raw = await request<RawCatalog>('/catalog', {}, signal);
        return {
            categories: raw.categories.filter(category => category.active).map(category => ({ id: category.category_id, name: category.name })),
            items: raw.items.map(item => ({ id: item.menu_id, category_id: item.category_id, name: item.name, price: item.price_rp, status: !item.active ? 'inactive' as const : item.available ? 'available' as const : 'sold_out' as const, option_groups: (item.option_group_ids ?? []).map(id => raw.option_groups.find(group => group.group_id === id)).filter((group): group is RawCatalog['option_groups'][number] => Boolean(group)).map(group => ({ id: group.group_id, name: group.name, min: group.min, max: group.max, required: group.required, options: (group.options ?? []).filter(option => option.active).map(option => ({ id: option.option_id, name: option.name, price: option.price_rp })) })) })),
        };
    },
    serviceStatus: (signal?: AbortSignal) => request<ServiceStatus>('/service-status', {}, signal),
    createSession: (tableId: string, signal?: AbortSignal) => request<CustomerSession>('/sessions', { method: 'POST', body: JSON.stringify({ table_id: tableId }) }, signal),
    createOrder: (order: NewOrder) => request<Order>('/orders', { method: 'POST', body: JSON.stringify(order) }),
    claimPayment: (orderId: string) => request<Order>('/orders/' + encodeURIComponent(orderId) + '/payment-claims', { method: 'POST' }),
    getOrder: (orderId: string) => request<Order>('/orders/' + encodeURIComponent(orderId)),
    orders: () => request<{ items: Order[] }>('/orders'),
};
export function formatRupiah(value: number): string { return new Intl.NumberFormat('id-ID', { style: 'currency', currency: 'IDR', maximumFractionDigits: 0 }).format(value); }

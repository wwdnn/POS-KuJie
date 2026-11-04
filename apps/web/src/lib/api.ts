export type Category = { id: string; name: string };
export type MenuOption = { id: string; name: string; price: number };
export type OptionGroup = { id: string; name: string; min: number; max: number; required: boolean; options: MenuOption[] };
export type MenuItem = { id: string; category_id: string; name: string; description?: string; price: number; image_url?: string | null; status: 'available' | 'sold_out' | 'inactive'; option_groups: OptionGroup[] };
export type Table = { table_id: string; name: string; confirm_required: boolean };
export type TableContext = { table: Table };
export type Catalog = { categories: Category[]; items: MenuItem[] };
export type ServiceStatus = { ordering_open: boolean; message?: string };
export type CustomerSession = { id: string; table_id: string };
export class ApiError extends Error { constructor(message: string, public status: number) { super(message); } }
const base = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/$/, '') + '/api/v1';
const mocks = import.meta.env.VITE_USE_MOCKS === '1';
const fixture: Catalog = {
    categories: [{ id: 'kopi', name: 'Kopi' }, { id: 'makanan', name: 'Makanan' }],
    items: [
        { id: 'latte', category_id: 'kopi', name: 'Kopi Susu Kujie', description: 'Kopi susu lembut dengan gula aren.', price: 25000, status: 'available', option_groups: [] },
        { id: 'americano', category_id: 'kopi', name: 'Americano', description: 'Espresso dan air, disajikan segar.', price: 22000, status: 'sold_out', option_groups: [] },
        { id: 'roti', category_id: 'makanan', name: 'Roti Bakar', description: 'Roti hangat untuk teman ngopi.', price: 28000, status: 'available', option_groups: [] },
    ],
};
async function request<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 10000);
    const onAbort = () => controller.abort();
    signal?.addEventListener('abort', onAbort, { once: true });
    try {
        const response = await fetch(base + '/' + path, { ...init, signal: controller.signal, headers: { 'Content-Type': 'application/json', ...init.headers } });
        if (!response.ok) throw new ApiError(response.status === 404 || response.status === 410 ? 'Kode QR tidak valid atau meja tidak aktif. Hubungi staf.' : 'Gagal memuat data. Coba lagi.', response.status);
        return await response.json() as T;
    } finally {
        clearTimeout(timeout);
        signal?.removeEventListener('abort', onAbort);
    }
}
export const api = {
    tableContext: async (token: string, signal?: AbortSignal): Promise<TableContext> => {
        if (mocks) {
            if (token === 'invalid' || token === 'inactive') throw new ApiError('Kode QR tidak valid atau meja tidak aktif. Hubungi staf.', 404);
            return { table: { table_id: 'table-5', name: 'Meja 5', confirm_required: false } };
        }
        return request<TableContext>('customer/table-contexts/' + encodeURIComponent(token), {}, signal);
    },
    catalog: (signal?: AbortSignal): Promise<Catalog> => mocks ? Promise.resolve(fixture) : request<Catalog>('customer/catalog', {}, signal),
    serviceStatus: (signal?: AbortSignal): Promise<ServiceStatus> => mocks ? Promise.resolve({ ordering_open: false, message: 'Pemesanan sedang tutup. Menu tetap dapat dilihat.' }) : request<ServiceStatus>('customer/service-status', {}, signal),
    createSession: (qrToken: string, signal?: AbortSignal): Promise<CustomerSession> => mocks ? Promise.resolve({ id: 'mock-session', table_id: 'table-5' }) : request<CustomerSession>('customer/sessions', { method: 'POST', body: JSON.stringify({ qr_token: qrToken }) }, signal),
};
export function formatRupiah(value: number): string { return new Intl.NumberFormat('id-ID', { style: 'currency', currency: 'IDR', maximumFractionDigits: 0 }).format(value); }

import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, ParseError } from './api';
import { poll } from './polling';
import { loadJSON, saveOrder } from './persistence';
import { menuHref, parseRoute } from './routes';

const ok = (data: unknown) => new Response(JSON.stringify({ data }), { status: 200 });
const orderJSON = { order_id: 'o1', order_code: 'P-1', service_type: 'dine_in', order_status: 'queued', payment_status: 'verified', total_due_rp: 100, remaining_due_rp: 0, queue_number: 3, checkout: { started_at: 'a', deadline_at: 'b' }, items: null };
afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); sessionStorage.clear(); });

describe('klien API', () => {
    it('mutasi order mengirim Idempotency-Key dan CSRF, 403 diulang dengan token baru', async () => {
        const calls: { url: string; headers: Record<string, string> }[] = [];
        const tokens = ['stale', 'fresh'];
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (url, init) => {
            const headers = (init?.headers ?? {}) as Record<string, string>;
            calls.push({ url: String(url), headers });
            if (String(url).endsWith('/csrf-token')) return ok({ csrf_token: tokens.shift() });
            if (headers['X-CSRF-Token'] === 'stale') return new Response(JSON.stringify({ code: 'FORBIDDEN', detail: 'x' }), { status: 403 });
            return ok(orderJSON);
        });
        const order = await api.createOrder({ order_id: 'o1', service_type: 'dine_in', accepted_total_rp: 100, items: [] });
        expect(order.queue_number).toBe(3);
        const posts = calls.filter(c => c.url.endsWith('/orders'));
        expect(posts).toHaveLength(2);
        expect(posts.every(c => c.headers['Idempotency-Key'] === 'o1')).toBe(true);
        expect(posts[1].headers['X-CSRF-Token']).toBe('fresh');
    });
    it('membuat sesi tidak meminta CSRF dulu (belum ada cookie, token justru diterbitkan sesi)', async () => {
        const urls: string[] = [];
        vi.spyOn(globalThis, 'fetch').mockImplementation(async url => { urls.push(String(url)); return ok({ session_id: 's', csrf_token: 'c' }); });
        await api.createSession('T1');
        expect(urls.filter(u => u.endsWith('/csrf-token'))).toHaveLength(0);
        expect(urls.filter(u => u.endsWith('/sessions'))).toHaveLength(1);
    });
    it('cek submission tanpa sesi dianggap belum ada pesanan, bukan galat', async () => {
        vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ code: 'UNAUTHORIZED', detail: 'x' }), { status: 401 }));
        expect(await api.submission('o1')).toEqual({ state: 'not_found' });
    });
    it('field wajib salah tipe jadi ParseError, enum asing jadi unknown', async () => {
        vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(ok({ ...orderJSON, total_due_rp: '100' }));
        await expect(api.getOrder('o1')).rejects.toBeInstanceOf(ParseError);
        vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(ok({ ...orderJSON, order_status: 'teleported' }));
        expect((await api.getOrder('o1')).order_status).toBe('unknown');
    });
    it('error server tetap ApiError dengan kode', async () => {
        vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(new Response(JSON.stringify({ code: 'NOPE', detail: 'd' }), { status: 409 }));
        await expect(api.getOrder('o1')).rejects.toMatchObject({ status: 409, code: 'NOPE' });
        expect(ApiError).toBeDefined();
    });
});
describe('polling', () => {
    it('tidak tumpang tindih dan bisa dihentikan', async () => {
        vi.useFakeTimers();
        let release = () => {};
        const task = vi.fn(() => new Promise<void>(resolve => { release = resolve; }));
        const stop = poll(task, 100);
        await vi.advanceTimersByTimeAsync(350);
        expect(task).toHaveBeenCalledTimes(1);
        release();
        await vi.advanceTimersByTimeAsync(100);
        expect(task).toHaveBeenCalledTimes(2);
        stop();
        release();
        await vi.advanceTimersByTimeAsync(500);
        expect(task).toHaveBeenCalledTimes(2);
    });
});
describe('persistence dan rute', () => {
    it('storage rusak atau menolak tulis tidak melempar', () => {
        sessionStorage.setItem('thekujie:order', '{rusak');
        expect(loadJSON()).toBeNull();
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('penuh'); });
        expect(() => saveOrder({ a: 1 })).not.toThrow();
    });
    it('rute dan href', () => {
        expect(parseRoute('#/t/a%20b/orders')).toEqual({ token: 'a b', cart: false, orders: true });
        expect(parseRoute('#/t/%E0%A4%A').error).toContain('tidak valid');
        expect(menuHref('a b')).toBe('#/t/a%20b');
    });
});

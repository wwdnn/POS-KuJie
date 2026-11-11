import { describe, expect, it, vi } from 'vitest';
import { api, formatRupiah } from './api';
describe('format harga', () => {
    it('memakai rupiah Indonesia tanpa desimal', () => {
        expect(formatRupiah(25000)).toMatch(/Rp\s?25\.000/);
    });
});

describe('pemulihan sesi', () => {
    const json = (data: unknown, status = 200) => new Response(JSON.stringify({ data, meta: {} }), { status, headers: { 'Content-Type': 'application/json' } });
    const run = async (replies: Response[], table: string) => {
        const calls: string[] = [];
        const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(async url => { calls.push(String(url).replace(/^.*customer/, '')); return replies.shift()!; });
        await api.ensureSession(table);
        spy.mockRestore();
        return calls;
    };
    it('sesi hidup untuk meja yang sama dipakai ulang', async () => {
        expect(await run([json({ csrf_token: 'a', table_id: 'T1' })], 'T1')).toEqual(['/csrf-token']);
    });
    it('meja beda atau cookie hilang membuat sesi baru', async () => {
        expect(await run([json({ csrf_token: 'a', table_id: 'T1' }), json({ session_id: 's', csrf_token: 'b' })], 'T2')).toEqual(['/csrf-token', '/sessions']);
        expect(await run([json({}, 401), json({ session_id: 's', csrf_token: 'c' })], 'T2')).toEqual(['/csrf-token', '/sessions']);
    });
});

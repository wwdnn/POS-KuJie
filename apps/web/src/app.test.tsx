import { describe, expect, it } from 'vitest';
import { parseRoute } from './app';
describe('rute QR', () => {
    it('menolak token kosong atau path tak dikenal', () => {
        expect(parseRoute('#/').error).toContain('hubungi staf');
        expect(parseRoute('#/t/').error).toContain('hubungi staf');
    });
    it('menerima token dan rute keranjang', () => {
        expect(parseRoute('#/t/abc/cart')).toEqual({ token: 'abc', cart: true });
    });
});

import { describe, expect, it } from 'vitest';
import { formatRupiah } from './api';
describe('format harga', () => {
    it('memakai rupiah Indonesia tanpa desimal', () => {
        expect(formatRupiah(25000)).toMatch(/Rp\s?25\.000/);
    });
});

import { describe, expect, it } from 'vitest';
import { addItem, changeQuantity, cartTotal, type CartItem } from './cart';
const item: CartItem = { menu_item_id: 'latte', name: 'Latte', unit_price: 25000, options: [{ group_id: 'size', option_id: 'large' }], notes: 'hangat', quantity: 1 };
describe('keranjang', () => {
    it('menggabungkan item dengan pilihan dan catatan sama', () => {
        expect(addItem([item], { ...item, options: [...item.options] })[0].quantity).toBe(2);
    });
    it('memisahkan pilihan atau catatan berbeda', () => {
        expect(addItem([item], { ...item, notes: 'dingin' })).toHaveLength(2);
        expect(addItem([item], { ...item, notes: 'hangat ' })).toHaveLength(2);
        expect(addItem([item], { ...item, options: [] })).toHaveLength(2);
    });
    it('mengurangi kuantitas sampai item hilang dan menghitung total', () => {
        expect(changeQuantity([item], 0, -1)).toEqual([]);
        expect(cartTotal(addItem([item], item))).toBe(50000);
    });
});

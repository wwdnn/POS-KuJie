export type CartOption = { group_id: string; option_id: string };
export type CartItem = {
    menu_item_id: string;
    name: string;
    unit_price: number;
    options: CartOption[];
    notes: string;
    quantity: number;
};
export type Cart = CartItem[];

// Sama dengan batas server (domain.MaxItemQuantity, MaxItemNotes).
export const MAX_QUANTITY = 99;
export const MAX_NOTES = 200;
const clamp = (quantity: number) => Math.min(MAX_QUANTITY, Math.max(1, quantity));

function key(item: CartItem): string {
    const options = [...item.options].sort((a, b) =>
        (a.group_id + ':' + a.option_id).localeCompare(b.group_id + ':' + b.option_id)
    );
    return JSON.stringify([item.menu_item_id, options, item.notes]);
}

export function addItem(cart: Cart, item: CartItem): Cart {
    const existing = cart.findIndex(entry => key(entry) === key(item));
    if (existing < 0) return [...cart, { ...item, notes: item.notes.slice(0, MAX_NOTES), quantity: clamp(item.quantity) }];
    return cart.map((entry, index) =>
        index === existing
            ? { ...entry, quantity: clamp(entry.quantity + Math.max(1, item.quantity)) }
            : entry
    );
}

export function changeQuantity(cart: Cart, index: number, delta: number): Cart {
    return cart
        .map((item, position) =>
            position === index ? { ...item, quantity: Math.min(MAX_QUANTITY, item.quantity + delta) } : item
        )
        .filter(item => item.quantity > 0);
}

export function cartTotal(cart: Cart): number {
    return cart.reduce((sum, item) => sum + item.unit_price * item.quantity, 0);
}

export function removeItem(cart: Cart, index: number): Cart {
    return cart.filter((_, position) => position !== index);
}

export function setNotes(cart: Cart, index: number, notes: string): Cart {
    return cart.map((item, position) => (position === index ? { ...item, notes: notes.slice(0, MAX_NOTES) } : item));
}

export function setQuantity(cart: Cart, index: number, quantity: number): Cart {
    return cart.map((item, position) => (position === index ? { ...item, quantity: clamp(quantity) } : item));
}

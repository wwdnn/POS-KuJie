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

function key(item: CartItem): string {
    const options = [...item.options].sort((a, b) =>
        (a.group_id + ':' + a.option_id).localeCompare(b.group_id + ':' + b.option_id)
    );
    return JSON.stringify([item.menu_item_id, options, item.notes]);
}

export function addItem(cart: Cart, item: CartItem): Cart {
    const existing = cart.findIndex(entry => key(entry) === key(item));
    if (existing < 0) return [...cart, { ...item, quantity: Math.max(1, item.quantity) }];
    return cart.map((entry, index) =>
        index === existing
            ? { ...entry, quantity: entry.quantity + Math.max(1, item.quantity) }
            : entry
    );
}

export function changeQuantity(cart: Cart, index: number, delta: number): Cart {
    return cart
        .map((item, position) =>
            position === index ? { ...item, quantity: item.quantity + delta } : item
        )
        .filter(item => item.quantity > 0);
}

export function cartTotal(cart: Cart): number {
    return cart.reduce((sum, item) => sum + item.unit_price * item.quantity, 0);
}

import { useState } from 'preact/hooks';
import { formatRupiah, type MenuItem } from '@/lib/api';
import { MAX_NOTES, MAX_QUANTITY } from '@/lib/cart';
import { Modal } from '@/components/Modal';

export type OptionSelection = { optionIds: Record<string, string[]>; notes: string; quantity: number };
type Props = { item: MenuItem; busy: boolean; onCancel: () => void; onConfirm: (selection: OptionSelection) => void };

function initial(item: MenuItem): Record<string, string[]> {
    const chosen: Record<string, string[]> = {};
    for (const group of item.option_groups) chosen[group.id] = group.min > 0 ? group.options.slice(0, group.min).map(option => option.id) : [];
    return chosen;
}
export function OptionSheet({ item, busy, onCancel, onConfirm }: Props) {
    const [chosen, setChosen] = useState(() => initial(item));
    const [notes, setNotes] = useState('');
    const [quantity, setQuantity] = useState(1);
    const invalid = item.option_groups.find(group => (chosen[group.id]?.length ?? 0) < group.min || (group.max > 0 && (chosen[group.id]?.length ?? 0) > group.max));
    function toggle(groupId: string, optionId: string, max: number) {
        setChosen(current => {
            const now = current[groupId] ?? [];
            if (max === 1) return { ...current, [groupId]: [optionId] };
            return { ...current, [groupId]: now.includes(optionId) ? now.filter(id => id !== optionId) : now.length < max || max === 0 ? [...now, optionId] : now };
        });
    }
    return <Modal label={'Pilih ' + item.name} onClose={onCancel} class="option-sheet"><section class="checkout-sheet">
        <button type="button" onClick={onCancel}>← Batal</button><h1>{item.name}</h1><p class="intro">{formatRupiah(item.price)}</p>
        {item.option_groups.map(group => <fieldset class="service-choice" key={group.id}><legend>{group.name}{group.min > 0 ? ' (wajib)' : ' (opsional)'}{group.max > 1 ? ` · pilih sampai ${group.max}` : ''}</legend>
            {group.options.map(option => <label key={option.id}><input type={group.max === 1 ? 'radio' : 'checkbox'} name={group.id} checked={(chosen[group.id] ?? []).includes(option.id)} onChange={() => toggle(group.id, option.id, group.max)} />{option.name}{option.price > 0 ? ` (+${formatRupiah(option.price)})` : ''}</label>)}</fieldset>)}
        <label class="search-label">Catatan<textarea maxLength={MAX_NOTES} value={notes} onInput={event => setNotes(event.currentTarget.value)} placeholder="Contoh: tanpa es" /></label>
        <div class="quantity"><button type="button" aria-label="Kurangi jumlah" disabled={quantity <= 1} onClick={() => setQuantity(quantity - 1)}>−</button><span aria-live="polite">{quantity}</span><button type="button" aria-label="Tambah jumlah" disabled={quantity >= MAX_QUANTITY} onClick={() => setQuantity(quantity + 1)}>+</button></div>
        {invalid && <p role="alert">Lengkapi pilihan {invalid.name}.</p>}
        <button type="button" disabled={busy || Boolean(invalid)} onClick={() => onConfirm({ optionIds: chosen, notes: notes.trim(), quantity })}>Tambah ke keranjang</button>
    </section></Modal>;
}

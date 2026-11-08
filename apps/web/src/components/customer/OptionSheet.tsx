import { useState } from 'preact/hooks';
import { formatRupiah, type MenuItem } from '@/lib/api';
import { MAX_NOTES, MAX_QUANTITY } from '@/lib/cart';
import { Dialog } from '@/components/Dialog';
import { Icon } from '@/components/Icon';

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
    const extra = item.option_groups.reduce((sum, group) => sum + group.options.filter(option => chosen[group.id]?.includes(option.id)).reduce((inner, option) => inner + option.price, 0), 0);
    function toggle(groupId: string, optionId: string, max: number) {
        setChosen(current => {
            const now = current[groupId] ?? [];
            if (max === 1) return { ...current, [groupId]: [optionId] };
            return { ...current, [groupId]: now.includes(optionId) ? now.filter(id => id !== optionId) : now.length < max || max === 0 ? [...now, optionId] : now };
        });
    }
    return <Dialog class="kp-dialog" labelledBy="kp-title" onClose={onCancel}><form id="kp-form" onSubmit={event => { event.preventDefault(); if (!invalid && !busy) onConfirm({ optionIds: chosen, notes: notes.trim(), quantity }); }}>
        <div class="kp-grip" aria-hidden="true" />
        <div class="kp-top"><span class="kp-eyebrow">Bikin sesuai seleramu</span><button type="button" class="kp-close" aria-label="Tutup pilihan menu" onClick={onCancel}>×</button></div>
        <div class="kp-body"><div class="kp-product"><div class="kp-thumb">{item.image_url ? <img src={item.image_url} alt="" width="64" height="64" /> : <Icon name="utensils" />}</div><div><h2 id="kp-title">{item.name}</h2>{item.description && <p>{item.description}</p>}<strong>{formatRupiah(item.price)}</strong></div></div>
            {item.option_groups.map(group => <fieldset class={'kp-group' + (group.min > 0 ? ' kp-required-group' : '')} key={group.id}><legend>{group.name}</legend>
                <div class="kp-rule">{group.min > 0 ? <><span>Wajib dipilih</span><b>{group.max === 1 ? 'Pilih salah satu' : `Pilih ${group.min} sampai ${group.max || 'semua'}`}</b></> : group.max > 1 ? `Opsional · Maksimal ${group.max} pilihan` : 'Opsional'}</div>
                {group.options.map(option => <label class="kp-option" key={option.id}><input type={group.max === 1 ? 'radio' : 'checkbox'} name={group.id} checked={(chosen[group.id] ?? []).includes(option.id)} onChange={() => toggle(group.id, option.id, group.max)} /><span>{option.name}</span><small>{option.price > 0 ? '+' + formatRupiah(option.price) : 'Gratis'}</small></label>)}</fieldset>)}
            <div class="kp-group"><label for="kp-notes" class="kp-label">Catatan untuk dapur <small>Opsional</small></label><textarea id="kp-notes" rows={2} maxLength={MAX_NOTES} value={notes} placeholder="Misalnya, tanpa daun bawang…" onInput={event => setNotes(event.currentTarget.value)} /></div></div>
        <div class="kp-footer"><div class="kp-quantity-row"><strong>Jumlah</strong><div class="kj-quantity"><button type="button" class="kp-minus" aria-label="Kurangi jumlah" disabled={quantity <= 1} onClick={() => setQuantity(quantity - 1)}>−</button><output aria-live="polite">{quantity}</output><button type="button" class="kp-plus" aria-label="Tambah jumlah" disabled={quantity >= MAX_QUANTITY} onClick={() => setQuantity(quantity + 1)}>+</button></div></div>
            <button type="submit" class="kp-submit" disabled={busy || Boolean(invalid)}><span>Tambah ke keranjang</span><strong>{formatRupiah((item.price + extra) * quantity)}</strong></button>
            {invalid && <p class="kp-hint" role="alert">Lengkapi pilihan {invalid.name}.</p>}</div>
    </form></Dialog>;
}

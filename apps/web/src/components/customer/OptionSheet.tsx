import { formatRupiah, type MenuItem } from '@/lib/api';

type Props = { item: MenuItem; choices: Record<string, string>; busy: boolean; onChoice: (groupId: string, optionId: string) => void; onCancel: () => void; onConfirm: () => void };
export function OptionSheet({ item, choices, busy, onChoice, onCancel, onConfirm }: Props) {
    return <div class="option-backdrop" role="dialog" aria-modal="true" aria-label={'Pilih ' + item.name}><section class="checkout-sheet option-sheet"><button onClick={onCancel}>← Batal</button><h1>{item.name}</h1><p class="intro">{formatRupiah(item.price)}</p>{item.option_groups.map(group => <fieldset class="service-choice" key={group.id}><legend>{group.name}{group.required ? ' (wajib)' : ''}</legend>{group.options.map(option => <label key={option.id}><input type="radio" name={group.id} checked={choices[group.id] === option.id} onChange={() => onChoice(group.id, option.id)} />{option.name}{option.price > 0 ? ` (+${formatRupiah(option.price)})` : ''}</label>)}</fieldset>)}<button disabled={busy} onClick={onConfirm}>Tambah ke keranjang</button></section></div>;
}

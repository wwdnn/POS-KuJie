import { Icon } from '@/components/Icon';

export type Notice = { role: 'status' | 'alert'; text: string; onDismiss?: () => void };
export function Notices({ items, extra = '' }: { items: Notice[]; extra?: string }) {
    return <>{items.map((item, index) => <p class={'tf-notice ' + extra} role={item.role} key={index + item.text}><span>{item.text}</span>{item.onDismiss && <button type="button" class="tf-notice-close" aria-label="Tutup pemberitahuan" onClick={item.onDismiss}><Icon name="x" /></button>}</p>)}</>;
}
export function Loading({ label = 'Memuat' }: { label?: string }) {
    return <section class="state" role="status" aria-live="polite" aria-label={label}><div class="skeleton title-skeleton" /><div class="skeleton search-skeleton" />{[1, 2, 3].map(n => <div class="skeleton card-skeleton" key={n} />)}</section>;
}
export function ErrorState({ title, detail, onRetry }: { title: string; detail: string; onRetry?: () => void }) {
    return <section class="kj-empty" role="alert"><img class="kj-empty-mascot" src="/img/mascot-empty.webp" alt="" /><h3>{title}</h3><p>{detail}</p>{onRetry && <button type="button" class="kj-reset-menu" onClick={onRetry}>Coba lagi</button>}</section>;
}
export { Icon };

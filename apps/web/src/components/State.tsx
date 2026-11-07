import type { ComponentChildren } from 'preact';

export function Loading({ label = 'Memuat' }: { label?: string }) {
    return <section class="state" role="status" aria-live="polite" aria-label={label}><div class="skeleton title-skeleton" /><div class="skeleton search-skeleton" /><div class="menu-grid">{[1, 2, 3, 4].map(n => <div class="skeleton card-skeleton" key={n} />)}</div></section>;
}
export function ErrorState({ title, detail, onRetry }: { title: string; detail: string; onRetry?: () => void }) {
    return <section class="state state-error" role="alert"><h1>{title}</h1><p>{detail}</p>{onRetry && <button class="btn" onClick={onRetry}>Coba lagi</button>}</section>;
}
export function EmptyState({ title, children }: { title: string; children?: ComponentChildren }) {
    return <section class="state"><h2>{title}</h2>{children}</section>;
}

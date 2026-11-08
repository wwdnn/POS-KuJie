import { useEffect, useRef } from 'preact/hooks';
import type { ComponentChildren } from 'preact';

// <dialog> native: focus trap, Escape, dan fokus kembali ditangani browser. Judul wajib lewat labelledBy.
type Props = { labelledBy: string; describedBy?: string; class: string; onClose: () => void; children: ComponentChildren };
export function Dialog({ labelledBy, describedBy, class: className, onClose, children }: Props) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const dialog = ref.current!;
        if (typeof dialog.showModal === 'function') dialog.showModal(); else dialog.setAttribute('open', '');
        return () => { if (dialog.open && typeof dialog.close === 'function') dialog.close(); };
    }, []);
    return <dialog ref={ref} class={className} aria-labelledby={labelledBy} aria-describedby={describedBy} onCancel={event => { event.preventDefault(); onClose(); }} onClick={event => { if (event.target === ref.current) onClose(); }}>{children}</dialog>;
}

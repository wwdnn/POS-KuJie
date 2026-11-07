import { useEffect, useRef } from 'preact/hooks';
import type { ComponentChildren } from 'preact';

// <dialog> native: focus trap, Escape, dan pemulihan fokus ke pemicu ditangani browser.
type Props = { label: string; onClose: () => void; children: ComponentChildren; class?: string };
export function Modal({ label, onClose, children, class: className }: Props) {
    const ref = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const dialog = ref.current!;
        if (typeof dialog.showModal === 'function') dialog.showModal(); else dialog.setAttribute('open', '');
        return () => { if (dialog.open && typeof dialog.close === 'function') dialog.close(); };
    }, []);
    return <dialog ref={ref} class={'modal ' + (className ?? '')} aria-label={label} onCancel={event => { event.preventDefault(); onClose(); }} onClick={event => { if (event.target === ref.current) onClose(); }}>{children}</dialog>;
}

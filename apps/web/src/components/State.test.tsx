import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { EmptyState, ErrorState, Loading } from './State';

afterEach(cleanup);
describe('state primitives', () => {
    it('loading berstatus, error beralert dan bisa dicoba ulang, empty menampilkan judul', () => {
        const retry = vi.fn();
        render(<><Loading /><ErrorState title="Gagal" detail="Coba sebentar lagi" onRetry={retry} /><EmptyState title="Kosong" /></>);
        expect(screen.getByRole('status')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toContain('Gagal');
        fireEvent.click(screen.getByText('Coba lagi'));
        expect(retry).toHaveBeenCalled();
        expect(screen.getByText('Kosong')).toBeTruthy();
    });
});

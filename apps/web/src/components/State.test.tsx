import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ErrorState, Loading } from './State';

afterEach(cleanup);
describe('state primitives', () => {
    it('loading berstatus, error beralert dan bisa dicoba ulang', () => {
        const retry = vi.fn();
        render(<><Loading /><ErrorState title="Gagal" detail="Coba sebentar lagi" onRetry={retry} /></>);
        expect(screen.getByRole('status')).toBeTruthy();
        expect(screen.getByRole('alert').textContent).toContain('Gagal');
        fireEvent.click(screen.getByText('Coba lagi'));
        expect(retry).toHaveBeenCalled();
    });
});

import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { MenuPage } from './MenuPage';
describe('MenuPage', () => {
    it('menampilkan loading sebelum data tiba', () => {
        render(<MenuPage token="valid" cart={[]} setCart={() => {}} />);
        expect(screen.getByLabelText('Memuat menu')).toBeTruthy();
    });
});

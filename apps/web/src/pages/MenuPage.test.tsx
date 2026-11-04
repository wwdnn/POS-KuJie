import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { MenuPage } from './MenuPage';

describe('MenuPage', () => {
    it('menampilkan identitas dan placeholder menu', () => {
        render(<MenuPage />);
        expect(screen.getByText('The Kujie')).toBeTruthy();
        expect(screen.getByRole('heading', { name: 'Temukan pilihan yang pas untukmu.' })).toBeTruthy();
        expect(screen.getByText('Menu segera hadir')).toBeTruthy();
    });
});

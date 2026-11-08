// @vitest-environment node
import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const css = readFileSync('src/tokens.css', 'utf8');
const token = (name: string) => new RegExp('--' + name + ': (#[0-9a-f]{6})').exec(css)![1];
function luminance(hex: string): number {
    const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(c => c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
const ratio = (a: string, b: string) => { const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x); return (hi + 0.05) / (lo + 0.05); };

describe('kontras token (WCAG AA 4.5)', () => {
    const pairs: [string, string][] = [['ink', 'cream'], ['ink', 'paper'], ['ink', 'soft'], ['paper', 'leaf'], ['muted', 'cream'], ['muted', 'paper'], ['muted', 'soft'], ['leaf', 'paper'], ['leaf', 'cream'], ['error', 'paper'], ['attention', 'paper'], ['info', 'paper'], ['success', 'paper']];
    for (const [fg, bg] of pairs) it(fg + ' di atas ' + bg, () => expect(ratio(token(fg), token(bg))).toBeGreaterThanOrEqual(4.5));
});
describe('css dasar', () => {
    const app = readFileSync('src/app.css', 'utf8');
    it('fokus terlihat, reduced motion, safe area, dvh, target sentuh 44px', () => {
        expect(app).toContain(':focus-visible');
        expect(app).toContain('prefers-reduced-motion');
        expect(css).toContain('safe-area-inset-bottom');
        expect(app).toContain('100dvh');
        expect(css).toContain('--touch: 44px');
    });
});

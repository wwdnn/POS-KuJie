// Validasi respons server tanpa dependensi. Field wajib salah tipe melempar ParseError; enum tak dikenal jadi 'unknown'.
export class ParseError extends Error { constructor(field: string) { super('Respons server tidak dikenali (' + field + ').'); } }
type Rec = Record<string, unknown>;
export const rec = (v: unknown, f: string): Rec => { if (typeof v !== 'object' || v === null || Array.isArray(v)) throw new ParseError(f); return v as Rec; };
export const str = (v: unknown, f: string): string => { if (typeof v !== 'string') throw new ParseError(f); return v; };
export const num = (v: unknown, f: string): number => { if (typeof v !== 'number' || !Number.isFinite(v)) throw new ParseError(f); return v; };
export const bool = (v: unknown, f: string): boolean => { if (typeof v !== 'boolean') throw new ParseError(f); return v; };
export const arr = (v: unknown, f: string): unknown[] => { if (v === null || v === undefined) return []; if (!Array.isArray(v)) throw new ParseError(f); return v; };
export function oneOf<T extends string>(v: unknown, allowed: readonly T[]): T | 'unknown' { return typeof v === 'string' && (allowed as readonly string[]).includes(v) ? v as T : 'unknown'; }

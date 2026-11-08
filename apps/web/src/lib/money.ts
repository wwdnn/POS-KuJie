// "Rp28.000" tanpa spasi, sama dengan mockup.
export function formatRupiah(value: number): string { return 'Rp' + new Intl.NumberFormat('id-ID', { maximumFractionDigits: 0 }).format(value); }

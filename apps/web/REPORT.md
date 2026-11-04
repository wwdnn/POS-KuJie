# Laporan fondasi web pelanggan

Dijalankan pada 4 November 2026 dari direktori `apps/web/` dengan pnpm 10.20.0.

| Perintah | Hasil | Bukti ringkas |
| --- | --- | --- |
| `pnpm install` | Lulus (exit 0) | 171 paket ditambahkan; selesai dalam 30,6 detik. |
| `pnpm build` | Lulus (exit 0) | TypeScript tanpa emisi lulus; Vite 7.3.7 membangun 8 modul dan menghasilkan `dist/index.html` serta aset CSS/JS. |
| `pnpm typecheck` | Lulus (exit 0) | `tsc --noEmit` tanpa diagnostik. |
| `pnpm test` | Lulus (exit 0) | Vitest: 1 berkas tes lulus, 1 tes lulus (`MenuPage.test.tsx`). |

Catatan: pnpm mencetak peringatan bahwa skrip build `esbuild` diabaikan oleh kebijakan instalasi setempat. Build dan test tetap lulus.

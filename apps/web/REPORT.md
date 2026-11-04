# Laporan T022 web pelanggan

Dijalankan pada 4 November 2026 dari direktori `apps/web/`.

| Perintah | Hasil |
| --- | --- |
| `pnpm typecheck` | Lulus, tanpa diagnostik TypeScript. |
| `pnpm test` | Lulus, 4 berkas dan 7 tes. |
| `pnpm build` | Lulus, 11 modul dibangun. |

Alur `#/t/{qr_token}` memvalidasi konteks meja sebelum menampilkan menu; `#/` dan token tidak valid menampilkan arahan untuk menghubungi staf. Katalog memiliki kategori, pencarian, status habis, harga Rupiah, skeleton, retry, dan banner pemesanan tutup. Keranjang dasar menggabungkan item dengan pilihan dan catatan yang sama serta menghitung total dan kuantitas.

Mode pengembangan: jalankan dengan `VITE_USE_MOCKS=1 pnpm dev`, lalu buka `#/t/demo`. Token `invalid` dan `inactive` menghasilkan galat mock. Mock menampilkan status pemesanan tutup. URL API baku adalah `http://localhost:8080/api/v1`, dapat diubah melalui `VITE_API_URL`.

Kontrak endpoint pelanggan belum tersedia di `apps/server` saat pengerjaan. Klien mengasumsikan respons `{ table }`, `{ categories, items }`, dan `{ ordering_open, message? }` sesuai tipe di `src/lib/api.ts`; integrasi perlu dicocokkan ketika endpoint server selesai. Item dengan grup opsi belum dapat ditambahkan karena pemilih opsi adalah lingkup T030. Vite memberi peringatan bahwa Node 22.11.0 lebih lama dari versi yang didukung; build tetap lulus.

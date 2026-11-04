# Referensi kasir

Status: referensi visual dan perilaku demonstrasi; **bukan kode produksi**.

Salinan HTML terakhir dari percakapan kasir dibekukan pada 2 November 2026. Lihat `manifest.json` untuk asal dan SHA-256. Acuan kebutuhan: `../../cashier-product-brief.md`.

## Bagian yang dapat dijadikan acuan

Enam halaman, hierarki informasi, warna bermakna, panel internal bergulir, login/opening/closing, variasi menu, input jumlah/uang, popover user, keadaan kosong dan informasi transaksi ringkas. Proporsi tetap perlu adaptasi serta uji tablet nyata saat dibangun di Android.

## Kesenjangan terhadap aplikasi produksi

- Login dan role adalah simulasi; bukan autentikasi/otorisasi aman.
- Data, sesi, draft dan keuangan berada dalam memori; belum Room, server, backup, pemulihan atau sinkronisasi nyata.
- Pengaturan pembulatan belum membuktikan perhitungan pembayaran/refund benar. Total POS masih memakai data contoh, termasuk biaya takeaway.
- Printer, jaringan, antrean pengiriman dan pemeriksaan QRIS disimulasikan. Tidak ada integrasi ECO80BT atau bukti uang sebenarnya diterima.
- Batas jumlah 999 dan gambar 500 KB pada demo bukan ketentuan produksi yang disetujui.
- Harga, saldo, nama akun, tanggal dan kredensial demo bukan data operasional.
- Timer dan state di browser bukan otoritas waktu/status produksi. Server harus mengesahkan pembayaran, identitas, antrean dan aturan bisnis.
- HTML memiliki tambahan gaya/skrip dari iterasi mockup. Jangan mengubahnya menjadi fondasi aplikasi Android atau menyalin logika bisnisnya langsung.
- Penampilan stabil tidak membuktikan skor Core Web Vitals maupun performa Android. Keduanya perlu diukur pada implementasi.

Jika mockup berbeda dari FR/keputusan terbaru, catat perbedaannya sebelum implementasi; jangan menyesuaikan aturan keuangan agar mengikuti demo.

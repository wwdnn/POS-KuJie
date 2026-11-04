# Phase implementasi — The Kujie

Status: **usulan untuk review**, 2 November 2026. Disusun atas permintaan pemilik untuk menuliskan phase/task; bukan persetujuan product spec, kontrak teknis, atau izin melewati gerbang implementasi.

## Dasar dan prioritas

- [Product spec pelanggan](product-spec.md), [acuan produk Android kasir/admin](cashier-product-brief.md), serta FR/NFR dan keputusan di vault `Proyek/The Kujie/`.
- [Referensi pelanggan terakhir](references/customer-table/README.md) dan [referensi kasir terakhir](references/cashier/README.md) dikunci terpisah. HTML adalah acuan desain, bukan kode produksi.
- Prioritas: pelanggan memesan dari meja. Android minimum yang dibutuhkan untuk mengesahkan alur ikut dibuat dalam satu jalur ujung ke ujung; prioritas ini tidak berarti membangun seluruh frontend dahulu lalu server belakangan.
- Reserve ditunda ke phase tersendiri. Payment gateway FR61–FR62 tetap di luar rencana awal.
- Detail pekerjaan dan kriteria penerimaan hanya di [tasks](tasks.md). Status task belum dikerjakan; dokumen/mockup yang sudah ada adalah input, bukan bukti fitur produksi selesai.

## Batas platform

| Bagian | Tanggung jawab | Bukan tanggung jawab |
|---|---|---|
| Web pelanggan — Preact/TypeScript statis | Menu, QR meja, pilihan item, keranjang, QRIS manual, klaim bayar, akses pesanan sendiri, nomor antrean dan bukti transaksi | Login staf, mengesahkan uang masuk, menentukan antrean atau mengoreksi transaksi |
| Android kasir/admin — Kotlin/Room | Satu aplikasi berdasarkan role; operasional tablet landscape, pencatatan lokal, sinkronisasi, verifikasi QRIS, POS, pengerjaan/penyerahan, printer Bluetooth, kas, master dan riwayat sesuai izin | Web admin terpisah, aplikasi dapur terpisah, menyatakan catatan lokal sebagai pengesahan server |
| Server bersama — Go/PostgreSQL | Waktu/status resmi, validasi harga/uang/hak akses, nomor antrean, satu sesi aktif, snapshot transaksi, deduplikasi dan jejak audit | Memercayai nominal/status dari tampilan atau menganggap SSE sebagai sumber kebenaran |
| Pekerjaan pendukung | Sheets manual admin, backup Drive dan peringatan Telegram; persisten dan di luar transaksi utama | Menghalangi transaksi karena layanan pendukung gagal |

Keselarasan berarti istilah, aturan, data dan warna sama. Layout HP pelanggan tidak dipaksakan pada tablet kasir; komponen web tidak disalin menjadi UI Android.

## Urutan phase

| Phase | Hasil | Ketergantungan / syarat keluar |
|---|---|---|
| P0 — Selaraskan kebutuhan dan persetujuan | Cakupan per platform, perbedaan mockup/FR, features dan tech-spec cukup jelas untuk tugas implementasi | Product spec → features → tech-spec → tasks disetujui berurutan; keputusan terkait diselesaikan sebelum kodenya dikerjakan |
| P1 — Fondasi bersama dan desain platform | Proyek dapat dibangun/diuji; pola layer, kontrak dasar, migrasi serta UI dasar web/Android | P0; belum ada klaim transaksi operasional selesai |
| P2 — Menu dan sesi yang dapat dipakai | Kasir login/opening; server mengenali meja/menu; web membaca menu; status buka/tutup konsisten | P1; fondasi penyimpanan lokal dan pengiriman tindakan tidak menjadi jalur sementara yang akan dibuang |
| P3 — Satu pesanan meja sampai antrean | Pilih menu → keranjang → QRIS → klaim → kasir verifikasi → antrean → rincian | P2; jalur nyata dan uji integritas uang, bukan tombol simulasi atau endpoint khusus demo |
| P4 — Lengkapi alur pelanggan dan pengecualian | Pesanan Saya, pesan ulang, akses browser, kedaluwarsa, kurang/lebih/ganda, perubahan menu dan koneksi | P3; ketergantungan tindakan staf/admin yang diperlukan masuk bersama kasusnya |
| P5 — Ketahanan tablet, pengerjaan dan cetak | Pemulihan lokal, sync/reconnect/konflik, tiket dapur/bar, penyerahan, printer dan pencatatan darurat | Dasar lokal/sync sudah ada di P1–P3; P5 memperluas dan menguji, bukan baru menambah penyimpanan aman |
| P6 — Lengkapi operasional kasir/admin | POS tunai/QRIS, master, draf, kas/tempat uang/transfer, koreksi, riwayat, penghentian penerimaan dan closing | P3–P5 sesuai task; reserve tidak menjadi penghalang selama fitur reserve belum diaktifkan |
| P7 — Kesiapan layanan dan rilis | Deployment, pembaruan aman, backup/restore, monitor eksternal, Sheets/Telegram | Dapat dirancang sejak P0 dan diuji bertahap; seluruh kewajiban rilis harus siap sebelum P8 selesai |
| P8 — Penerimaan dan uji coba terbatas | Bukti fungsi, keamanan, performa perangkat/jaringan sasaran dan operasional sebelum pemakaian nyata | P4–P7; kegagalan kriteria wajib menghalangi rilis |
| P9 — Reserve, ditunda | Alur reserve dan ketergantungan closing/refundnya | Mulai hanya setelah pemilik mengaktifkan scope ini, menyetujui kebutuhan terkait dan urutannya; bukan komitmen rilis pertama |

P3 adalah milestone demonstrasi transaksi terintegrasi, bukan rilis operasional. P8 hanya untuk cakupan yang secara eksplisit disetujui; tidak mengklaim seluruh FR produk selesai ketika reserve ditunda.

## Gerbang dan keputusan

1. Dokumen sebelumnya masih draf; permintaan menulis phase/task tidak otomatis menyetujui isinya.
2. D-01–D-04 pada product spec, hak admin opening/closing, hak menambah tempat uang dan pencocokan saldo QRIS, protokol auth/sync, batas input, perangkat/versi serta strategi deployment belum boleh dianggap final hanya karena muncul dalam task.
3. Transfer kasir/admin telah disetujui; jangan membahasnya kembali seolah belum ada keputusan. Siapa menambah master tempat uang adalah pertanyaan berbeda.
4. Reserve memerlukan penetapan pelaku pencatat keputusan dapur; jangan membuat role/aplikasi baru tanpa persetujuan.
5. Fitur besar memiliki Plan B beserta pemicunya di tech-spec. Tidak membuat microservices, broker, abstraksi atau pattern tambahan tanpa masalah konkret yang membenarkannya.
6. Repo dan bukti uji menentukan status implementasi. Obsidian menyimpan ringkasan/tautan; tidak menyimpan daftar task kedua.

## Performa dan kriteria lintas phase

- NFR04–NFR05: penyimpanan aman ≤2 detik, 50 pengiriman hampir bersamaan terlihat pada kasir online ≤2 detik tanpa hilang/ganda.
- NFR06: maksimal 100 tindakan tertunda tersinkron ≤30 detik setelah koneksi stabil; jumlah lebih banyak tetap menunjukkan progres.
- NFR07: web LCP ≤2,5 detik, INP ≤200 ms, CLS ≤0,1 pada perangkat/jaringan sasaran. Target Android startup/respons/frame dirinci di tech-spec, bukan disamakan dengan skor web.
- NFR27–NFR30: backup 00.00 WIB/retensi 30 hari, deteksi layanan ≤5 menit, target pemulihan ≤1 jam dalam batas NFR; uji restore wajib sebelum operasional.
- Setiap fitur diperiksa saat kosong/padat/memuat/gagal, reload/restart, duplikasi tindakan dan koneksi terputus. Bahasa Indonesia, warna semantik, foto proporsional, frame stabil dan hak akses tetap konsisten.

Status target: belum terbukti sampai implementasi diukur. Tidak menetapkan tanggal/estimasi durasi tanpa kapasitas tim dan detail task yang disetujui.

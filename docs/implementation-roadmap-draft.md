# Usulan fase dan inventaris pekerjaan keseluruhan — The Kujie

Status: **usulan perencanaan, belum siap eksekusi**. Tanggal: 2 November 2026. Platform: WEB, AND, SRV, OPS sesuai documentation-standard.md. Pemilik persetujuan: Wildan. Tidak berisi estimasi waktu yang belum berdasar, pemilihan library baru atau keputusan otorisasi yang belum disetujui.

## Dasar urutan

Rekomendasi: alur tipis ujung ke ujung, lalu diperluas. Alternatif mengerjakan semua UI dahulu memberi tampilan cepat tetapi menunda risiko uang/sinkronisasi; mengerjakan seluruh server dahulu menunda umpan balik staf. Alur tipis direkomendasikan karena membuktikan kontrak web–server–Android lebih awal. Ini usulan urutan, bukan perubahan prioritas yang sudah disetujui.

Semua FR01–60 dan FR63–119 tetap cakupan awal produk lengkap; FR61–62 terpisah sebagai pengembangan lanjutan. P1–P8 adalah tahap pengembangan internal, bukan izin melayani pelanggan nyata dengan fitur belum lengkap. Ketahanan, keamanan dan kualitas dasar mulai pada setiap fase, kemudian diuji menyeluruh menjelang rilis.

## Fase, dependensi dan hasil

| Fase | Tujuan | Dependensi | Syarat keluar |
|---|---|---|---|
| P0 | Menyetujui kebutuhan serta rancangan | Sumber bisnis dan mockup | Product-spec, features, tech-spec, tasks disetujui berurutan; keputusan yang memblokir fase terkait selesai |
| P1 | Fondasi dan alur awal perangkat nyata | P0 | Akun, menu contoh terkontrol, opening tunggal online; data dapat mengalir ke web dan Android, aturan peran diuji |
| P2 | Pesanan meja QRIS sampai diserahkan | P1 | Pelanggan memesan, kasir memverifikasi uang, antrean/tiket/progres/serah; tidak ganda; contoh printer nyata diuji awal |
| P3 | POS tunai/QRIS dan operasi kas | P2 | Kasir menerima uang, pembulatan, jejak kas/transfer, riwayat dasar; server/lokal konsisten |
| P4 | Offline, sinkronisasi dan gangguan | P3; mekanisme dasarnya mulai P1 | Restart/retry/konflik/paper fallback dan cetak tidak pasti aman; target sync diuji |
| P5 | Reserve dan kasus pembayaran/koreksi lengkap | P4 | Reserve release serta refund/koreksi/kurang/lebih/ganda/terlambat terhubung tanpa rusak antrean/uang |
| P6 | Closing serta rekap operasional lengkap | P5 | Stop semua kanal, blockers, hitung fisik, closing final, sesi berikutnya; kas kafe/laci/QRIS jelas |
| P7 | Integrasi dan kesiapan pemulihan | P6; deployment dan backup dirancang sejak P0 | Sheets manual, backup/restore, insiden, kompatibilitas dan rollback terbukti |
| P8 | Penerimaan dan peluncuran terkendali | P7 | Seluruh cakupan awal terpetakan, uji staf/perangkat/beban/lintas platform lulus, data dan SOP rilis siap |
| P9 | Gateway otomatis, di luar rilis awal | Rilis awal + persetujuan lingkup baru | FR61–62 dan perubahan operasional/provider disepakati sebelum eksekusi |

## Format pekerjaan siap eksekusi nanti

Setiap task final wajib memuat ID, hasil bagi pengguna, FR/NFR, platform/modul dan tanggung jawab, dependensi ID, prasyarat keputusan/data, perubahan yang dibatasi, skenario penerimaan normal/gagal, bukti pengujian, dokumen yang diperbarui, serta status. Task besar dipecah sampai hasilnya bisa diuji terpisah; tidak dipecah sekadar per berkas.

Inventaris di bawah memuat target dan bukti awal. Detail kontrak/layer serta dependensi antar-task baru dibakukan dalam tasks.md setelah features dan tech-spec disetujui. Semua pekerjaan berikut berstatus **belum dimulai**.

## Inventaris pekerjaan

| ID | Bagian | Pekerjaan dan bukti hasil yang diharapkan |
|---|---|---|
| P0-T01 | Semua | Satukan cakupan produk web meja/reserve dan Android kasir/admin; pemetaan seluruh FR/NFR, tidak ada FR hilang atau tertunda diam-diam. |
| P0-T02 | Semua | Selesaikan keputusan yang memblokir: otoritas opening/closing admin, pencatat konfirmasi dapur, tempat uang/rekonsiliasi QRIS, konfirmasi meja dan status pelanggan; keputusan beserta alternatif dicatat. |
| P0-T03 | Semua | Susun dan setujui features dengan izin, state, alur gagal/unknown dan acceptance per fitur. |
| P0-T04 | Semua | Susun dan setujui tech-spec: batas lapisan/modul, kontrak, data, transaksi, auth, cursor, migrasi, resource budget, Plan B dan target Android. |
| P0-T05 | Semua | Turunkan inventaris menjadi tasks siap eksekusi; periksa coverage dan dependensi; setujui sebelum kode. |
| P1-T01 | SRV/OPS | Siapkan proyek/build/migrasi lingkungan uji dan cek batas lapisan; build dapat direproduksi tanpa rahasia tersimpan. |
| P1-T02 | SRV/AND | Akun staf, login online, reset/deaktivasi, pembatasan gagal login dan role; peran terlarang ditolak server, jejak aktor benar. |
| P1-T03 | AND/SRV | Opening online, perbandingan closing sebelumnya, alasan selisih, nol dan perebutan opening; satu sesi aktif, login bukan opening. |
| P1-T04 | SRV/AND | Fondasi simpan lokal atomik, identitas tindakan, penerimaan idempoten, versi, bootstrap/cursor dan SSE-sinyal; retry/reconnect tidak menggandakan perubahan. |
| P1-T05 | Semua | Fondasi desain masing-masing platform: putih/warna semantik, input/empty/error, foto dan layout; kerangka Android tidak meninggi saat data bertambah. |
| P1-T06 | SRV/AND/WEB | Master menu minimal: kategori, grup kerja, pilihan, harga, ketersediaan, snapshot; menu yang sama dapat dibaca pelanggan dan staf. |
| P2-T01 | WEB/SRV | QR meja valid/nonaktif, konfirmasi meja, menu/foto/cari/kategori dan pilihan; link invalid tidak menjadi meja contoh. |
| P2-T02 | WEB/SRV | Keranjang, qty manual, catatan, penggabungan item identik, satu layanan dan takeaway sekali; total disahkan server. |
| P2-T03 | WEB/SRV | Checkout identitas tetap, harga terkunci 15 menit, perubahan ketersediaan, retry/unknown; reload tidak mengulang timer. |
| P2-T04 | AND/SRV/WEB | QRIS manual, klaim tepat waktu, verifikasi kasir dengan penerimaan aktual dan referensi unik; klaim saja tidak melunaskan. |
| P2-T05 | AND/SRV/WEB | Antrean leaderboard dan detail, progress qty per grup, penyerahan, bukti transaksi; antrean hanya setelah syarat sah. |
| P2-T06 | AND | Integrasi awal ECO80BT, tiket per grup, pengakuan diterima dapur dan cetak ulang; cetak berbeda dengan penerimaan pekerjaan. |
| P2-T07 | WEB/SRV | Pesanan saya, akses privat/TTL, satu belum lunas per browser, rincian dan tindakan per status; akses tidak cukup nomor antrean. |
| P3-T01 | AND/SRV | POS lengkap, pagination, variasi list, qty manual, draf tunggal pulih/lanjut staf lain, ringkasan dan pembayaran ringkas. |
| P3-T02 | AND/SRV | Tunai, penerimaan uang/kembalian, pembulatan tunai sesuai konfigurasi, QRIS tanpa pembulatan; hitungan tersimpan sebagai snapshot. |
| P3-T03 | AND/SRV | CRUD menu/unggah foto/preview, kategori dan grup pilihan bersama, nonaktif/tersedia; hak kasir/admin serta riwayat lama tetap benar. |
| P3-T04 | AND/SRV | Kas kafe/laci/QRIS dan tempat uang lain sesuai keputusan izin, mutasi serta transfer seimbang atomik; pelaku/peran dan jejak sumber–tujuan jelas. |
| P3-T05 | AND/SRV | Riwayat dan rincian transaksi, filter/pagination, cetak ulang; transaksi sah tidak diedit/dihapus langsung. |
| P3-T06 | AND/SRV | Setting user/master/pembulatan/printer dan popover sesi/logout; perubahan online dan pengaruh ke transaksi berikutnya mengikuti aturan. |
| P4-T01 | AND/SRV | Cash offline pada sesi sah, antrean pending/status sync, retry bertahap dan data lokal tersinkron minimal 48 jam; login/switch/opening tetap online. |
| P4-T02 | AND/SRV | Konflik uang ke admin dan konflik ketersediaan sementara habis; tidak menimpa keputusan baru atau membuang catatan tertolak. |
| P4-T03 | Semua | Web tetap menerima saat kasir tidak aktif/offline jika sesi menerima; peringatan keterlambatan dan pengerjaan darurat tidak membuat lunas/antrean palsu. |
| P4-T04 | AND/SRV | Paper fallback bernomor, waktu kejadian/input, staf dan rekonsiliasi; pencatatan kembali tidak menggandakan uang/pekerjaan. |
| P4-T05 | AND | Restart/mati proses, disk penuh/rusak, printer gagal/hasil tidak pasti; data pending tidak dihapus otomatis, tindakan staf jelas. |
| P4-T06 | Semua | Uji gangguan lintas komponen, clock skew, respons hilang dan sync ≤100 tindakan; catat hasil serta target yang belum tercapai. |
| P5-T01 | WEB/AND/SRV | Reserve umum tanpa ikatan meja/ETA, nama/kontak, konfirmasi dapur dan revisi sebelum tagihan; akun pencatat mengikuti keputusan. |
| P5-T02 | WEB/AND/SRV | Reserve lunas menunggu pelepasan manual, antrean/tiket baru setelah release; expired pesan ulang perlu cek dapur lagi. |
| P5-T03 | AND/SRV/WEB | Pembayaran kurang, lebih, ganda, tidak ditemukan dan terlambat; alokasi/consent dan refund terhubung, referensi tidak dipakai dua kali. |
| P5-T04 | AND/SRV | Koreksi admin tanpa menimpa asal, pengganti lebih murah/mahal, bayar selisih sebelum kerja, refund pending/selesai aktual; tetap pesanan/antrean asal. |
| P5-T05 | AND/SRV | Refund tunai parsial/kumulatif/penuh dengan konfigurasi pembulatan asal dan efek laci; pengembalian tidak melebihi uang dibayar. |
| P6-T01 | Semua | Stop penerimaan semua kanal, pertahankan sisa tagihan/klaim valid, sesi lintas tanggal dan pergantian staf; tidak membuka sesi kedua. |
| P6-T02 | AND/SRV | Penghalang closing dan reserve tak diambil: qty sudah dibuat hangus, belum dibuat refund; pesanan meja/kasir aktif tidak otomatis dibatalkan. |
| P6-T03 | AND/SRV | Hitung fisik drawer, expected vs actual, alasan selisih, draf offline/final setelah rekonsiliasi, buka sesi berikutnya dari closing terakhir. |
| P6-T04 | AND/SRV | Rekap rentang tanggal, grafik ringkas, jejak mutasi dan saldo per tempat, hitung fisik kas kafe admin; QRIS diterima berbeda saldo provider. |
| P7-T01 | SRV/OPS | Laporan Sheets manual admin sesudah closing final/sync, retry parsial idempoten; baru berhasil setelah laporan lengkap. |
| P7-T02 | SRV/OPS | Backup Drive 00:00 WIB/30 hari, retry/pantau; restore sebelum rilis dan rekonsiliasi tablet sesudah pemulihan tanpa duplikasi. |
| P7-T03 | SRV/OPS/AND | Monitoring eksternal, storage/sync/integrasi dan notifikasi insiden/pulih Telegram; tidak berisi data sensitif atau reminder berulang. |
| P7-T04 | Semua | Kompatibilitas server/web/Android versi sebelumnya, migrasi, update sesudah closing+sync dan rollback; pending/riwayat tidak hilang. |
| P7-T05 | OPS | Deployment langsung Ubuntu, HTTPS, layanan, batas resource dan runbook pemulihan; gangguan integrasi tidak menghentikan transaksi. |
| P8-T01 | Semua | Audit FR01–60/63–119 dan NFR01–31 ke bukti uji; tidak ada pengecualian yang disembunyikan oleh status “selesai”. |
| P8-T02 | WEB/AND | Uji staf awam dan aksesibilitas praktis: kontras, fokus, tombol, keyboard, foto, kosong/padat; perbaiki masalah yang menghambat operasi. |
| P8-T03 | Semua | Uji beban/ketahanan/keamanan, Core Web Vitals web serta ukuran Android nyata; simpan build, perangkat, kondisi dan hasil. |
| P8-T04 | OPS | Siapkan menu/harga/foto, QRIS, domain/QR meja, akun, saldo awal, printer, pelatihan dan checklist go-live; tidak memakai nilai demo. |
| P8-T05 | Semua | Pilot terkendali, cocokkan kas/order/refund/backup, rencana rollback dan persetujuan rilis Wildan; hanya klaim siap setelah bukti lengkap. |
| P9-T01 | Semua | Kajian gateway/provider dan refund otomatis FR61–62 sebagai scope baru; jangan mengaktifkan berdasarkan simulasi QRIS manual. |

## Peta cakupan awal untuk audit

| Kelompok FR | Pekerjaan utama |
|---|---|
| FR01–09, FR78, FR88, FR108–109 | P1-T06; P2-T01–02; P3-T01/03/06 |
| FR10–17, FR84, FR86–87, FR112 | P2-T01–05; P3-T01–02 |
| FR18–26, FR85, FR89 | P5-T01–02 |
| FR27–35, FR66–72, FR100, FR107, FR113–114 | P2-T03–04/07; P5-T03–05 |
| FR36–49, FR60, FR74, FR101 | P2-T05–06; P3-T05; P4-T05; P6-T02 |
| FR50–55, FR90–91, FR102–103, FR106 | P3-T02/05/06; P5-T04–05 |
| FR56–59, FR63–65, FR73, FR75–77, FR79–83, FR110–111, FR115–119 | P1-T03; P3-T04; P6-T01–04 |
| FR92–99 | P1-T02/04; P3-T01; P4-T01–06; P6-T03 |
| FR104–105 | P7-T01–03 |
| FR61–62 | P9-T01, di luar rilis awal |

Peta ini tingkat kelompok, bukan pengganti matriks per-FR pada features dan per-task final. NFR01–03/26 masuk UX/perangkat/beban; NFR04–08 kinerja P2/P4/P8; NFR09–20 ketahanan P1/P4/P6; NFR21 printer P2/P4; NFR22–25 keamanan P1/P2/P8; NFR27–31 operasi P7/P8.

## Keputusan sebelum pembakuan

Persetujuan yang diminta berikutnya adalah standar dokumen dan arah roadmap, bukan otomatis persetujuan semua desain teknis atau task final. Durasi/penanggung jawab belum ditetapkan sebelum kontrak, perangkat, data awal dan ukuran pekerjaan disepakati. Keputusan yang belum selesai memblokir pekerjaan terkait, tidak harus seluruh persiapan produk.

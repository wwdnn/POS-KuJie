# Task implementasi — The Kujie

Status: **draf perencanaan atas permintaan pemilik**, 2 November 2026. Semua task belum dikerjakan/disetujui untuk eksekusi. Product spec, features dan tech-spec masih mengikuti gerbang review SOP; task ini dapat direvisi setelah dokumen pendahulu lengkap.

Acuan phase: [implementation-phases](implementation-phases.md). Acuan desain: [pelanggan](references/customer-table/README.md) dan [kasir/admin](references/cashier/README.md). Jangan memakai HTML mockup sebagai fondasi kode produksi atau mengubah aturan transaksi agar mengikuti simulasi.

## Cara memakai daftar

- ID stabil; setiap task memiliki area, dependensi, dasar FR/NFR dan hasil yang dapat diperiksa.
- Pecah task menjadi pekerjaan lebih kecil ketika kontrak teknis sudah disetujui. Tidak menebak nama endpoint, tabel, pustaka, nilai batas atau UI native yang belum diputuskan.
- Perubahan bisnis → perbaiki spec; perubahan kode → perbaiki dokumen terdampak dan peta kode sesuai SOP. Bukti uji/commit dihubungkan ketika benar-benar tersedia.
- Gerbang fase bersifat tambahan terhadap dependensi ID. Menghapus fitur yang ditunda dari rilis tidak menghapus kebutuhan dari produk lengkap.

## P0 — Selaraskan kebutuhan dan persetujuan

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T000 | Produk: review cakupan pelanggan + brief kasir sebagai satu produk | — | FR92, SOP | Web pelanggan, Android role kasir/admin dan server jelas; reserve ditunda; persetujuan tiap dokumen dicatat terpisah |
| T001 | Produk: putuskan perbedaan mockup/FR dan izin yang masih terbuka | T000 | FR14, FR86, FR109–119 | D-01–D-04, status pelanggan dan hak sesi/master terkait memiliki hasil review; hal ditunda punya batas jelas |
| T002 | Produk: susun dan review features.md dengan skenario lintas platform | T000–T001 | FR01–60, FR63–119 sesuai scope | Setiap kebutuhan dalam scope punya perilaku normal/gagal dan pemilik tanggung jawab; FR reserve ditandai ditunda, bukan hilang |
| T003 | Teknis: susun dan review tech-spec.md | T002 | NFR01–31 | Layer, model/status, kontrak REST/SSE/auth/sync, migrasi/rollback, indeks/kompleksitas, anggaran server, Plan B dan metode uji cukup untuk eksekusi |
| T004 | Perencanaan: finalkan/review task serta bukti penerimaan | T003 | SOP Development | Dokumen pendahulu dan task disetujui; setiap keputusan yang menghalangi task telah terselesaikan |

## P1 — Fondasi bersama dan desain platform

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T010 | Bersama: struktur proyek, build dan pemeriksaan otomatis | T004 | System Design; SOP | Web/Go/Android dapat dibangun ulang; batas tanggung jawab dan dependensi satu arah diperiksa; tidak ada rahasia dalam repo |
| T011 | Server: model inti, migrasi dan invariant transaksi | T010 | FR33, FR90–91; NFR10–11 | Integritas referensi QRIS/antrean/action/sesi aktif dijaga; snapshot transaksi tidak berubah oleh edit menu; rollback tidak meninggalkan data setengah sah |
| T012 | Akses: identitas staf/perangkat dan browser pelanggan | T011 | FR92, FR100; NFR22–25 | Otorisasi di server, token/tautan tidak bocor; pembatasan percobaan login berlaku; kode antrean bukan kunci akses |
| T013 | Web: desain dasar dan frame responsif | T010 | NFR07, NFR26; pedoman UI | Latar dominan putih, warna semantik, radius/font/maskot/foto sesuai acuan; footer, scrollbar dan popup stabil di HP |
| T014 | Android: desain native landscape dan penyimpanan lokal dasar | T010 | NFR09, NFR17, NFR26 | Shell sesuai referensi kasir, Room persisten, data+tindakan tertunda tersimpan utuh; restart tidak menghapus draf/pekerjaan |
| T015 | Server + Android: tindakan idempoten, pull perubahan dan sinyal SSE | T011–T012,T014 | NFR10–15; REST/SSE disetujui | Respons terputus tidak menggandakan efek; SSE hanya memicu ambil data resmi; kontrak cursor/versi yang disetujui dipakai |

## P2 — Menu, meja dan sesi

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T020 | Android + server: login/opening dan status sesi | T012,T014–T015 | FR56, FR75, FR79–83, FR115–117 | Login tidak opening otomatis; uang awal Rp0 sah; alasan selisih wajib; dua opening bersamaan ditolak; ganti staf/tanggal tetap sesi sama |
| T021 | Server + Android: data menu, kategori, kelompok pilihan, foto dan meja | T011–T012,T015 | FR01–04, FR78, FR88, FR108–112 | Admin dan kasir berbeda haknya; tersedia/habis berbeda dari nonaktif; konfigurasi asli terpisah dari data contoh |
| T022 | Web + server: QR meja, menu/pencarian/kategori dan keadaan tutup | T013,T020–T021 | FR03, FR10–12, FR79, FR86, FR112 | QR invalid tidak memakai meja default; foto proporsional, menu habis jelas dan tidak dipilih; konfirmasi meja mengikuti keputusan T001 |

## P3 — Satu pesanan meja sampai antrean

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T030 | Web: popup pilihan, jumlah/catatan dan keranjang | T022 | FR04–09, FR87, FR109; NFR26 | Wajib/min/max sah; pilihan berbeda terpisah; edit, input jumlah dan +/− benar; hapus dikonfirmasi; takeaway hanya sekali |
| T031 | Server + web: kirim pesanan dan tagihan beridentitas tetap | T011–T012,T030 | FR27, FR71; NFR10–12 | Total/harga/timer resmi; satu unpaid per browser termasuk verifikasi; klik/reload/dua tab/respons hilang tidak membuat pesanan baru |
| T032 | Web + server: QRIS dan klaim bayar | T031 | FR13, FR28–30, FR107 | QRIS penerima benar; klaim tepat waktu menjadi menunggu verifikasi tanpa antrean; terlambat ditolak sesuai state; tidak menyimpan foto bukti |
| T033 | Android + server: verifikasi manual dan pemberian antrean | T015,T020,T032 | FR32–36; NFR11 | Kasir mencocokkan uang masuk; referensi unik; uang/status/nomor antrean sah atomik; ulang tindakan tidak menggandakan |
| T034 | Web: hasil verifikasi, nomor antrean dan rincian transaksi | T033 | FR14, FR36, FR44 | Nomor resmi saja; LUNAS di rincian; bukti/rincian tidak duplikat; menu lama tetap terbaca setelah master berubah |

## P4 — Lengkapi pelanggan dan pengecualian

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T040 | Web + server: Pesanan Saya dan masa akses browser | T031–T034 | FR38, FR100, FR113–114; NFR24 | Kartu padat sesuai acuan; tindakan di rincian mengikuti state; akses orang lain ditolak; berakhir lima jam setelah selesai/batal tanpa menghapus riwayat staf |
| T041 | Bersama: kedaluwarsa, pesan ulang dan klaim tidak ditemukan | T032,T040 | FR29–30, FR70, FR100, FR114 | Balapan claim/expire diuji; verifikasi tidak autoexpire; pesanan ulang ber-ID baru, ditinjau harga/stok; tidak menghidupkan tagihan kedaluwarsa |
| T042 | Web + server + Android: koneksi/presence dan hasil kirim belum pasti | T015,T031–T032 | FR95, FR99; NFR08, NFR12, NFR18–19 | Keranjang utuh; status belum pasti tidak disebut gagal/sukses; kasir offline tidak menutup web yang masih dibuka server; tidak ada lunas palsu |
| T043 | Bersama: perubahan harga/ketersediaan dan penghentian penerimaan | T020–T022,T031 | FR71–72, FR79–82, FR118 | Tagihan terkunci sesuai aturan; stok berubah meminta tinjau; tagihan berjalan mempertahankan sisa waktu setelah stop; pesanan baru ditolak |
| T044 | Server + Android + web: pembayaran kurang/lebih/ganda/terlambat | T033,T041 | FR35, FR66–70 | Selisih tercatat benar; belum lunas tidak berantrean; satu penerimaan satu pesanan; refund belum diserahkan tidak disebut selesai |
| T045 | Admin + kasir + server: koreksi item berbayar dan refund | T012,T044 | FR50–55, FR90–91 | Kasir mencatat masalah; hanya admin koreksi; pengganti lebih mahal tunggu selisih; riwayat asal utuh, refund kumulatif tidak melebihi hak |

## P5 — Ketahanan tablet, pengerjaan dan cetak

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T050 | Android + server: restart/offline/partial sync/konflik | T014–T015,T033 | FR94–99; NFR09–17 | Uji putus sesudah commit dan ACK hilang, harga lama tidak ditimpa, antrean belum sync dipertahankan, salinan tersinkron ≥48 jam |
| T051 | Android: antrean, jumlah dibuat dan penyerahan per grup | T033,T050 | FR39–43 | Dibuat tidak sama dengan diserahkan; grup independen; selesai hanya setelah semua diserahkan; status konsisten dengan web |
| T052 | Android: antre cetak lokal dan ECO80BT nyata | T051 | FR45–49, FR74, FR101; NFR21 | Tiket per grup, cetak offline, urutan terjaga; hasil unknown diperiksa manual; ulang bertanda CETAK ULANG dan nomor sama |
| T053 | Android + server: jalur darurat/kertas dan pencocokan | T050–T052 | FR95, FR97; NFR19–20 | Nomor manual/lokal berbeda; waktu/pelaku asli terlacak; tidak membuat ulang order online atau pengerjaan saat pulih; pembayaran tidak otomatis sah |

## P6 — Operasional kasir/admin

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T060 | Android + server: POS tunai/QRIS dan draf ✅ server (tunai+rounding, draf menyusul) | T020–T021,T030–T033,T050 | FR15–17, FR93, FR102–103 | Draf lanjut/buang; tunai lunas setelah uang diterima; pembulatan sekali total tunai dan refund sesuai transaksi asal; QRIS tidak dibulatkan |
| T061 | Android + server: menu/master dan Setting sesuai role ✅ server (settings admin, kasir set_availability sudah dari P5) | T021,T050 | FR01–04, FR78, FR88, FR106, FR108–109 | Admin master online, kasir tersedia/habis dapat offline; pilihan bersama hanya bila aturan identik; riwayat nonaktif tetap utuh |
| T062 | Android + server: tempat uang, mutasi dan transfer ✅ server | T011–T012,T020,T060 | FR57–59, FR75–77, FR110–111; keputusan 27 Okt | Laci/kafe/tempat lain terpisah; transfer dua sisi atomik kasir/admin, nama/peran/waktu terlihat; QRIS bukan saldo aktual tanpa pencocokan |
| T063 | Android + server: riwayat dan jejak koreksi/refund ◻ Android UI (endpoint riwayat sesi admin sudah via P7 `GET /api/v1/staff/history`) | T045,T060,T062 | FR44–55, FR90–91, FR107 | Pencarian/rentang/pagination jelas; snapshot asal dan tindak lanjut terlacak; akses per role diuji |
| T064 | Android + server: stop orders, closing dan lanjutan tertunda ✅ server (closing-check+close, stop_orders dari P2) | T043,T050–T053,T060–T063 | FR73, FR76–83, FR98, FR118–119 | Penghalang jelas; pesanan aktif tidak dibatalkan otomatis; hitung fisik+alasan selisih; closing final menunggu sync/kertas/konflik relevan; tidak ada sesi kedua |

## P7 — Kesiapan layanan

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T070 | Server: pekerjaan persisten, Sheets dan Telegram ✅ server (STATE_FILE persist per mutasi; export Sheets idempoten by session; alert Telegram transisi; riwayat admin) | T011,T062–T064 | FR104–105; NFR08, NFR30–31 | Ekspor manual admin setelah closing/sync; retry parsial tidak ganda; gangguan pendukung tidak menahan transaksi/closing sah |
| T071 | Operasi: deployment langsung OS, HTTPS, layanan dan versi | T003,T010 | System Design; NFR02, NFR29 | Build di lingkungan pengembangan; instalasi dapat diulang; batas sumber daya, migrasi/rollback dan Android versi stabil sebelumnya diuji |
| T072 | Operasi: backup Drive, restore dan rekonsiliasi | T015,T050,T070–T071 | NFR27–28 | Backup 00.00 WIB saat sesi aktif, retensi 30 hari; restore diuji; data tablet belum sync tidak dianggap sudah dibackup; replay efek fisik tidak otomatis |
| T073 | Operasi: pemantau eksternal dan peringatan | T070–T072 | FR105; NFR30 | Server mati terdeteksi dari luar ≤5 menit; gangguan/pulih dicatat tanpa spam, Telegram gagal tidak menghambat transaksi |

## P8 — Penerimaan dan rilis terbatas

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T080 | QA bersama: uji uang/status/konkurensi dan keamanan ✅ server (gate test handlers_qa_test.go; Android ikut verifikasi HP) | T040–T045,T050–T053,T060–T073 | NFR10–26 | Referensi QRIS ganda, verifikasi bersamaan, refund kumulatif, closing vs transaksi, revoked account, akses pesanan asing diuji dengan hasil tersimpan |
| T081 | QA web: desain dan performa perangkat/jaringan sasaran | T013,T040–T045 | NFR07, NFR26 | Foto asli proporsional; fungsi sebelum gambar; keyboard/popup/scrollbar/data padat stabil; LCP/INP/CLS terukur sesuai target, bukan hanya skor demo |
| T082 | QA Android/server: ketahanan, beban dan respons ◻ Android (server: load 50/2dtk+100 sync terbukti load_qa_test.go) | T050–T053,T060–T073 | NFR04–06, NFR09, NFR21, NFR28 | 50 kiriman/2 detik dan 100 sync/30 detik diuji; restart/mati/penyimpanan gagal/printer unknown/restore dan rollback punya bukti |
| T083 | Pemilik + staf: UAT dan keputusan rilis | T080–T082 | Seluruh scope disetujui | Staf mencoba alur nyata, menu/foto/QRIS/meja/domain valid; prosedur gangguan dan pemulihan tersedia; blocker wajib tertutup, scope reserve jelas belum aktif |

## P9 — Reserve ditunda

| ID | Area / task | Dependensi | Dasar | Kriteria selesai |
|---|---|---|---|---|
| T090 | Produk: aktifkan scope reserve dan putuskan pelaku/proses dapur | Persetujuan baru scope; T083 sebagai usulan urutan | FR18–26, FR84–85, FR89 | Pintu masuk berbeda dari meja, kontak/akses dan pelaku jelas; tidak membuat aplikasi dapur baru tanpa keputusan |
| T091 | Web + Android + server: reserve sampai pelepasan | T090 dan review features/tech-spec/task terkait | FR18–26, FR31, FR37, FR48, FR82 | Konfirmasi sebelum bayar; lunas ditahan tanpa antrean; pelepasan manual; expire ulang konfirmasi |
| T092 | Bersama: reserve tidak diambil, closing dan refund | T091,T045,T064 | FR63–65 | Jumlah benar dibuat menentukan hangus/refund; refund uang belum kembali tidak selesai otomatis; audit/closing tetap utuh |

## Pemetaan cakupan

- Menu/pilihan: T021–T022,T030,T061; pemesanan meja/pembayaran/akses: T031–T045.
- Kasir/sesi/pengerjaan/cetak: T020,T033,T050–T053,T060,T064.
- Kas, koreksi dan riwayat: T045,T060,T062–T064; integrasi/operasi: T070–T073.
- Reserve: T090–T092 ditunda; gateway FR61–FR62 tidak direncanakan pada rilis awal.
- Ini pemetaan kelompok, belum pengganti matriks setiap FR/NFR → perilaku → uji yang wajib dilengkapi T002–T004. Tidak menyatakan semua kebutuhan sudah dibuktikan atau disetujui.

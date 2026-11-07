# Acuan produk kasir — The Kujie

Status: **pendamping product spec induk dalam review**, revisi 6 November 2026. Detail kasir/admin ini menjelaskan `product-spec.md`, bukan gerbang persetujuan terpisah. Implementasi yang sudah ada tetap harus diaudit terhadap cakupan dan mockup sebelum dinyatakan sesuai.

## Tujuan

Kasir yang tidak terbiasa teknologi dapat menerima pesanan, memastikan pembayaran, mengawasi antrean, serta melacak uang dan menutup sesi tanpa status ambigu atau pencatatan ganda. Admin dapat mengelola master dan menangani koreksi melalui akun sendiri. Bahasa aplikasi Indonesia.

Cakupan produk lengkap: FR01–FR60 dan FR63–FR119. FR61–FR62 (gateway pembayaran) ditunda. Penundaan reserve pada dokumen tahap pelanggan meja tidak menghapus kebutuhan reserve dari produk lengkap; urutan implementasinya belum disetujui di dokumen ini.

## Enam halaman utama

| Halaman | Hasil utama | Aturan penting |
|---|---|---|
| POS | Pilih menu sampai pembayaran dan bukti transaksi | Foto proporsional, pagination, pilihan variasi berupa daftar, jumlah dapat diketik, ringkasan singkat, input uang berformat Rupiah. Keranjang/variasi bergulir di dalam panel, total dan aksi tetap terjangkau. FR04–09, FR15–17, FR27–38, FR44–49, FR71–72, FR93, FR102–103. |
| Antrean | Melihat urutan, mengerjakan dan menyerahkan pesanan | Leaderboard; detail terpilih di kanan; pesanan masuk pada area bawah tetap, kelompok langsung/meja dan reserve dibedakan; refresh dan daftar panjang tetap terkendali. Dibuat berbeda dengan diserahkan. Reserve lunas belum memiliki antrean sebelum dilepas kasir. FR18–26, FR36–43, FR46–49, FR60, FR63–65, FR74. |
| Menu | Meninjau serta mengelola menu dan pilihan | Gambar menjadi fokus, unggah gambar, kartu membuka detail, tombol edit jelas; preview bergambar. Admin mengatur harga/master, kasir ketersediaan saat operasi. Kategori berbeda dengan grup pengerjaan. Grup pilihan dipakai bersama hanya ketika aturan sama. FR01–07, FR78, FR88, FR108–109. |
| Kas | Mengetahui posisi dan jejak uang | Urutan kas kafe, laci kasir, QRIS; tempat uang lain dapat ditambahkan. Penerimaan QRIS berbeda dengan saldo aktual yang belum dicocokkan. Transfer oleh kasir/admin wajib menunjukkan pelaku, peran, asal, tujuan, nominal dan waktu; bukan pendapatan/pengeluaran. Rekap rentang tanggal; tabel tinggi dengan isi saja bergulir. FR57–59, FR75–77, FR91, FR110–111 dan keputusan 27 Oktober. |
| Riwayat | Menemukan transaksi dan tindak lanjut | Informasi utama serta detail ringkas, pembayaran/refund dapat ditelusuri, cetak ulang diberi tanda. Catatan sah tidak ditimpa; koreksi admin menjadi catatan terkait. FR44–55, FR65–70, FR90–91, FR107. |
| Setting | Mengelola konfigurasi sesuai hak akun | User, kategori, grup, pembulatan, printer dan sinkronisasi; proses tambah/ubah/konfirmasi serta hasil jelas. Tidak mengulang identitas user pada header isi. Master yang boleh dihapus dibanding dinonaktifkan perlu dirinci; riwayat sah tetap tersimpan. FR01–04, FR88, FR92, FR96, FR101–109. |

Login, opening, closing dan popover user adalah alur pendukung, bukan tambahan navigasi utama. Pengaturan transfer tidak boleh dikembalikan menjadi admin saja: kasir dan admin sudah disetujui.

## Alur sesi yang wajib dipertahankan

1. Login akun staf terpisah memerlukan online. Login tidak membuka sesi. Tampilkan keadaan belum dibuka, aktif, berhenti menerima, menunggu penutupan, atau ditutup (FR92, FR94, FR115).
2. Opening manual sekali per sesi dan online. Catat uang fisik laci; nol diperbolehkan. Bandingkan closing sebelumnya; selisih memerlukan alasan, bukan transaksi uang buatan. Tinjau lalu konfirmasi; simpan pelaku dan waktu. Cegah dua opening bersamaan (FR56, FR75, FR116).
3. Pergantian staf memakai sesi yang sama, setiap tindakan tercatat pelakunya. Logout, login, dan pergantian tanggal tidak menutup/membuka sesi (FR83, FR117).
4. Hentikan penerimaan pesanan baru pada semua jalur. Tagihan yang sudah masuk tetap menggunakan sisa 15 menitnya; klaim tepat waktu tetap diperiksa. Reserve belum disetujui dapur tidak ditagih (FR73, FR79–82, FR118).
5. Tampilkan penghalang closing beserta tindakan: pesanan aktif, verifikasi, reserve, penyerahan, sinkronisasi, konflik dan catatan darurat. Jangan membatalkan pesanan meja/kasir otomatis agar lolos closing (FR60, FR63–65, FR73–74, FR98).
6. Hitung kas fisik, bandingkan dengan kas seharusnya. Selisih boleh ada dengan alasan wajib; bukan dipaksa nol atau ditutup dengan mutasi buatan. Saat offline simpan hitungan sebagai draf, final menunggu rekonsiliasi. Gangguan Drive/Sheets bukan penghalang closing (FR76–77, FR98, FR119).
7. Closing final tetap tersimpan; sesi berikutnya dibuka manual. Admin boleh menggantikan kasir untuk opening/closing; pelaku dan role admin wajib tercatat.

## Aturan transaksi lintas halaman

- Klaim bayar bukan lunas. Cocokkan uang QRIS sebenarnya, nominal, waktu dan referensi unik; screenshot pelanggan bukan pengesahan. Kurang bayar tetap belum lunas; lebih bayar dan pembayaran ganda memiliki tindak lanjut terkait pesanan asal (FR27–35, FR66–70, FR107).
- Harga dan pilihan disimpan sebagai snapshot. Pembulatan hanya total akhir tunai, bukan QRIS; refund memakai aturan transaksi asal. Pengeluaran kas fisik tidak menggantikan koreksi transaksi (FR71, FR90–91, FR102–103).
- Simpan draf dan tindakan offline secara aman sebelum menyatakan berhasil. Tersimpan lokal berbeda dengan disahkan server. Pengiriman ulang tidak menggandakan pesanan, uang, antrean atau pekerjaan (FR93–99; NFR09–20).
- Tiket tercetak berbeda dengan diterima dapur. Cetak gagal/hasil tidak pasti ditangani staf; tidak otomatis mengulang hingga pekerjaan ganda (FR74, FR101).
- Tindakan sensitif dan aturan akses ditegakkan server, bukan tombol role pada mockup. Akun terpisah tidak berarti meminta autentikasi ulang setiap tindakan; persyaratan tambahan itu tidak disetujui (FR92, FR106; NFR22–23).

## Pedoman pengalaman yang sudah disepakati

Latar utama putih dan warna lebih cerah. Hijau untuk aksi/aktif/berhasil; biru informasi dan input; amber perhatian; merah masalah/destruktif. Tetap ada ikon/label dan kontras teks yang jelas; kartu netral tidak terlihat seperti terpilih.

Landscape; tinggi kerangka konsisten pada viewport yang sama, daftar panjang menggulir di dalam panel. Angka tinggi 760 pada prototipe bukan ukuran wajib semua perangkat. Header hanya logo/nama kafe dan user. Sidebar ikon dengan nama di bawah. User membuka popover untuk sesi/logout. Tidak ada footer global. Empty/loading/error harus rapi dengan tindakan yang relevan. Informasi singkat, angka penting menonjol, target sentuh mudah digunakan.

## Bukti penerimaan sebelum operasional

| Area | Bukti yang dibutuhkan |
|---|---|
| Kemudahan | Staf mencoba pesan–bayar, verifikasi, antrean, catat uang, opening–closing; bisa membedakan status tanpa penjelasan panjang. Uji kosong maupun daftar padat. |
| Aman tersimpan | Konfirmasi simpan ≤2 detik; uji restart, jaringan putus, pengiriman berulang, hasil belum pasti, konflik dan pemulihan. |
| Beban | 50 pengiriman hampir bersamaan tersimpan dan terlihat kasir online ≤2 detik tanpa hilang/ganda; bukan batas jumlah pelanggan. |
| Sinkronisasi | Sampai 100 tindakan tertunda tersinkron ≤30 detik pada koneksi stabil; di atas itu progres tetap terlihat. |
| Performa | Web pelanggan LCP ≤2,5 detik, INP ≤200 ms, CLS ≤0,1 pada kondisi NFR07. Android native memerlukan ukuran startup/respons/frame tersendiri pada tech-spec; skor web tidak otomatis membuktikan Android cepat. |
| Operasional | Uji printer ECO80BT nyata; closing dengan selisih dan kasus tertunda; pemulihan backup sebelum rilis. Backup 00:00 WIB meski sesi belum ditutup, retensi Drive 30 hari; tidak mencakup data tablet yang belum sinkron. |
| Akses | Kasir tidak mengubah harga/koreksi admin, akun nonaktif ditangani sesuai aturan, jejak pelaku tetap ada, tidak menyimpan foto bukti bayar. |

Tidak ada klaim target performa sudah tercapai hanya berdasarkan mockup.

## Hal yang masih perlu diputuskan atau disediakan

| Hal | Kapan diperlukan |
|---|---|
| Siapa memasukkan konfirmasi dapur untuk reserve | Sebelum fitur reserve; reserve ditunda dan tidak boleh menciptakan role/aplikasi dapur tanpa persetujuan. |
| Hak menambah tempat uang dan sumber pencocokan saldo QRIS | Sebelum fitur master kas dan saldo aktual. Transfer kasir/admin sudah disetujui. |
| Tarif takeaway, menu/harga/foto, daftar meja, domain, QRIS penerima, data kas awal pertama | Sebelum konfigurasi operasional/rilis; nilai contoh bukan kebijakan. |
| Batas unggah/jumlah, penghapusan master, format Sheets | Dirinci pada dokumen fitur/teknis sesuai tahap persetujuan. |
| UI Android, versi, kontrak auth/API/cursor, migrasi, kompatibilitas | Dibahas pada tech-spec; tidak ditentukan oleh prototipe HTML. |

## Arah teknis yang sudah disetujui

Server modular monolith Go dan PostgreSQL; web pelanggan statis Preact/TypeScript; kasir/admin native Android Kotlin dengan Room/SQLite. REST untuk data/tindakan; SSE sebagai sinyal untuk mengambil perubahan resmi. Antarmuka, aturan bisnis, dan penyimpanan dipisah dengan arah dependensi ke dalam. Integrasi luar menggunakan kontrak milik lapisan dalam. Tidak perlu microservices, broker atau pattern tambahan tanpa kebutuhan nyata.

Ini catatan keputusan yang sudah ada, bukan tech-spec baru. Rincian API di vault masih usulan selain REST/SSE; skema SQL final dan pilihan pustaka belum disahkan.

## Sumber dan tahap selanjutnya

Sumber utama: vault `Proyek/The Kujie/` — Functional Requirement, Tambahan Functional Requirement, Status dan aturan lintas jalur, Opening/kas/penutupan, Non Functional Requirement, Pedoman UI/UX/Performa, System Design — Keputusan Awal; serta keputusan terbaru percakapan kasir. Referensi historis tidak membatalkan keputusan terbaru.

Dokumen ini ditinjau sebagai pendamping tahap product-spec. Setelah cakupan produk disetujui, baru susun features, kemudian tech-spec dan tasks secara berurutan. Semua perlu disetujui sebelum kode produksi. Dokumentasi pelanggan yang sudah ada dipertahankan; prioritas pelanggan dahulu atau kasir dahulu tidak diubah melalui catatan ini.

## Metadata standar lintas platform

Status: Pendamping product spec induk dalam review. Revisi: 6 November 2026. Platform: AND, kasir/admin; dependensi WEB, SRV dan OPS. Pemilik persetujuan: Wildan.

Struktur, istilah, sumber utama dan cara pembuktian mengikuti [standar dokumentasi](documentation-standard.md). Cakupan dokumen ini tetap sesuai judul/subjek di atas, bukan spesifikasi lengkap seluruh produk. [Roadmap keseluruhan](implementation-roadmap-draft.md) menghubungkan web, Android, server dan operasi; statusnya usulan perencanaan. Keputusan terbuka pada dokumen ini tetap belum disetujui.

# Standar dokumentasi lintas platform — The Kujie

Status: usulan untuk review Wildan. Tanggal: 2 November 2026. Pemilik review: Wildan. Berlaku untuk dokumen produk, fitur, rancangan, dan pekerjaan seluruh aplikasi. Tidak mengubah FR/NFR atau keputusan teknologi yang sudah disetujui.

## Peta produk dan sumber utama

| Bagian | Pengguna dan tanggung jawab | Acuan |
|---|---|---|
| WEB — web pelanggan | Browser HP, tanpa akun; meja dan kemudian reserve; menu, keranjang, QRIS, pesanan saya | product-spec.md saat ini khusus tahap meja; referensi customer-table |
| AND — aplikasi mobile Android native | Akun kasir/admin sesuai peran; tablet landscape, enam halaman, offline, printer | cashier-product-brief.md; referensi cashier |
| SRV — server bersama | Validasi identitas/hak, harga/status/waktu resmi, pembayaran, antrean, penyimpanan pusat | FR/NFR dan System Design — Keputusan Awal di vault |
| OPS — operasi dan integrasi | Deployment, backup/pemulihan, Sheets, Drive, Telegram, dukungan staf | NFR dan SOP proyek |

Admin menggunakan Android berdasarkan role, bukan web admin baru. Tidak ada aplikasi iOS native atau aplikasi dapur yang disetujui. Pelanggan iPhone memakai web. Reserve tetap bagian produk lengkap, meskipun tidak termasuk tahap meja saat ini.

Dokumen produk yang ada belum menjadi spesifikasi lengkap semua platform: product-spec.md khusus pelanggan meja, cashier-product-brief.md pendamping kasir. Keduanya dipertahankan sebagai sumber detail, bukan dianggap saling menggantikan. Pada persetujuan cakupan berikutnya, product spec induk harus mencakup semua bagian sebelum features lengkap dibakukan.

## Struktur dokumen yang konsisten

Setiap dokumen aktif memuat: judul; status; tanggal revisi; cakupan platform; sumber; pemilik persetujuan; tujuan; termasuk/tidak termasuk; aturan dan batas peran; alur normal serta gagal; kriteria penerimaan; keputusan terbuka; dependensi; riwayat perubahan. Bagian tidak relevan diberi alasan, bukan diisi asumsi. Status baku: Usulan → Dalam review → Disetujui → Digantikan. Bukti implementasi dan hasil ukur dicatat terpisah dari persetujuan desain.

| Dokumen | Isi dan batas |
|---|---|
| product-spec | Masalah, pengguna, cakupan seluruh produk dan tahapnya, tujuan serta ukuran sukses; bahasa bisnis |
| features | Fitur, aktor, platform, prasyarat, alur, penolakan, izin, keadaan data, acceptance dan pemetaan FR/NFR |
| tech-spec | Penerapan arsitektur per platform, kontrak lintas platform, data, keamanan, migrasi, pengukuran, operasi, trade-off dan Plan B |
| tasks | Pekerjaan siap eksekusi berdasarkan fitur dan desain yang disetujui; dependensi, hasil dan bukti selesai |
| implementation-roadmap-draft | Peta fase serta inventaris pekerjaan awal untuk diskusi; bukan tasks siap eksekusi atau pengganti persetujuan dokumen di atas |
| references | Snapshot mockup dan asalnya; bukan sumber aturan bisnis atau kode produksi |

## Satu aturan bersama, implementasi sesuai platform

- Pertahankan ID FR/NFR asli. ID pekerjaan Pxx-Txx hanya untuk pelacakan pekerjaan, bukan FR baru.
- Aturan uang, status, izin, pembulatan dan snapshot ditulis satu kali sebagai aturan domain. Setiap layar menautkan aturan yang sama. Server tetap mengesahkan; validasi UI hanya membantu input.
- Pisahkan status bisnis, pembayaran, pengerjaan, dan sinkronisasi. Tersimpan lokal, diterima server, lunas, dibuat, diserahkan, dan tercetak bukan sinonim.
- Nilai uang Rupiah berupa bilangan bulat; waktu sesi tidak dibatasi tanggal; timer resmi mengikuti server. Detail representasi kontrak ditetapkan pada tech-spec.
- Model API, model domain, model Room, dan model tampilan tidak harus identik. Kontrak menyatukan makna, bukan memaksa semua platform berbagi kelas atau struktur folder.
- Dependensi lapisan mengarah ke dalam; aturan bisnis terpisah dari UI/data. Kontrak integrasi dimiliki lapisan dalam. Reuse komponen hanya untuk struktur/perilaku identik; jangan membuat komponen universal web–Android.
- Bahasa pengguna Indonesia. Nama tombol/status dan format nominal/tanggal konsisten maknanya; mekanisme teknis mengikuti platform.

## Standar UX bersama dan perbedaan yang disengaja

| Aspek | Bersama | Web pelanggan | Android kasir/admin |
|---|---|---|---|
| Visual | Putih, warna cerah bermakna, foto proporsional, kontras dan ikon/label | Responsif layar HP, tanpa gulir horizontal | Tablet landscape; panel internal bergulir, kerangka stabil pada viewport sama |
| Navigasi | Aksi utama mudah ditemukan, informasi singkat | Alur menu–keranjang–pembayaran–pesanan | POS, Antrean, Menu, Kas, Riwayat, Setting; sidebar ikon dan nama |
| Header/footer | Hierarki stabil | Meja dan identitas sesuai mockup; footer aksi boleh ada | Header logo/nama/user, popover user; tanpa footer global |
| Input | Qty bisa diketik, pilihan wajib jelas, uang mudah dibaca | Keyboard/touch browser dan safe area | Keyboard Android, tombol sentuh besar, fokus dan scroll saat input |
| Keadaan | Kosong, memuat, gagal, penuh/panjang, tidak berhak, offline, hasil belum pasti | Keranjang bertahan; retry identitas sama; akses pesanan privat | Draf, pending sync, konflik, ruang simpan gagal, printer tidak pasti |
| Gangguan | Jangan menyatakan berhasil sebelum aman | Belum pasti tidak membuat tagihan/timer baru | Lokal aman berbeda dari pengesahan server |

## Standar pembuktian kualitas

| Bagian | Target/skenario yang dicatat | Bukti |
|---|---|---|
| WEB | LCP ≤2,5 detik, INP ≤200 ms, CLS ≤0,1; kondisi NFR07; Chrome Android dan Safari iPhone | Perangkat, jaringan, build, skenario, metode ukur, hasil dan keterbatasan; bukan hanya screenshot |
| AND | Respons simpan ≤2 detik; layout stabil; startup/frame/input dan pemulihan proses | Target startup/frame ditentukan saat tech-spec pada tablet nyata, jangan memakai skor CLS/INP Android native |
| SRV + AND | 50 submit hampir bersamaan terlihat kasir online ≤2 detik; ≤100 pending sinkron ≤30 detik di koneksi stabil | Uji lintas komponen, deduplikasi, konflik dan restart; target bukan hasil yang sudah tercapai |
| OPS | Backup 00:00 WIB, retensi 30 hari, monitor eksternal ≤5 menit; pemulihan sesuai batas NFR28 | Uji restore sebelum rilis, kegagalan integrasi dan rollback; jangan menjanjikan 1 jam pada kehancuran total penyedia |

Setiap fitur mencakup uji aturan/izin, integrasi dan skenario penting; hindari uji yang hanya mengulang implementasi. Uji beban/performa bukan pengganti uji kebenaran keuangan.

## Sumber, salinan Obsidian dan persetujuan

Dokumen kerja implementasi berada di docs proyek. Obsidian menyimpan keputusan, indeks dan snapshot bertanggal atas permintaan Wildan. Snapshot tidak diedit sebagai sumber aktif kedua; manifest mencatat hash dan asal. Perubahan dokumen aktif harus disertai pembaruan indeks/snapshot agar pembaca mengetahui versi terbaru. Snapshot lama tetap historis.

Urutan SOP: product-spec → features → tech-spec → tasks → kode; persetujuan satu tahap tidak otomatis menyetujui tahap berikutnya. Permintaan merancang fase dan daftar pekerjaan mengizinkan roadmap usulan, bukan mengubah keputusan terbuka menjadi final. Belum ada kode produksi yang dibuat melalui dokumen ini.

Sumber: SOP Development, Standar Development, SOP Dokumentasi Proyek, FR01–FR119, NFR01–NFR31, keputusan arsitektur 22 Oktober, keputusan kas dan pedoman UI percakapan terbaru. FR61–62 tetap tahap berikutnya. Tidak mengklaim standar ISO/IEEE tertentu telah disertifikasi.

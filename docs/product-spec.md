# Product Spec The Kujie

Status: **Disetujui Wildan, 6 November 2026**

Revisi: 6 November 2026

Platform: WEB pelanggan, Android kasir/admin, server bersama, operasi

Pemilik persetujuan: Wildan

## 1. Masalah yang diselesaikan

The Kujie membutuhkan satu sistem operasional yang menyambungkan pelanggan, kasir, admin, dan pengerjaan pesanan tanpa pencatatan ganda atau status ambigu.

Pelanggan perlu memindai QR meja, memilih menu, membayar QRIS, dan melihat status pesanan dari browser HP. Kasir perlu menerima pesanan meja maupun kasir, memeriksa pembayaran, mengelola antrean, mencatat uang, dan menyelesaikan sesi dari aplikasi Android. Admin memakai aplikasi Android yang sama sesuai hak akun untuk mengelola menu, konfigurasi, dan koreksi catatan sah.

Web pelanggan dan Android kasir/admin harus mengikuti UI, UX, navigasi, state, dan design system pada mockup masing-masing. Mockup menjadi acuan pengalaman pengguna, bukan sumber aturan transaksi atau data produksi. Server tetap mengesahkan identitas, hak akses, harga, waktu, pembayaran, antrean, dan status.

## 2. Tujuan produk

1. Menyelesaikan alur meja dari pemindaian QR sampai pembayaran sah, nomor antrean, pengerjaan, penyerahan, dan riwayat.
2. Menyelesaikan alur kasir tunai maupun QRIS dari pemilihan menu sampai bukti transaksi dan antrean.
3. Memberi kasir satu ruang kerja Android untuk POS, Antrean, Menu, Kas, Riwayat, dan Setting.
4. Menjaga status web, Android, dan server tetap konsisten saat online, offline, retry, restart, atau hasil kirim belum pasti.
5. Menjaga transaksi, pembayaran, kas, opening, closing, refund, dan koreksi tetap dapat ditelusuri tanpa menimpa catatan sah.
6. Menampilkan pengalaman yang konsisten dengan identitas The Kujie pada perangkat pelanggan dan staf.

## 3. Pengguna dan batas peran

| Pengguna | Platform | Kebutuhan | Batas |
|---|---|---|---|
| Pelanggan meja | Web HP tanpa akun | Menu, keranjang, QRIS, Pesanan Saya, status, antrean, bukti transaksi | Tidak mengesahkan pembayaran, mengatur antrean, atau membuka pesanan orang lain |
| Kasir | Android dengan akun pribadi | Opening/closing, POS, verifikasi, antrean, menu tersedia/habis, kas, riwayat operasional | Tidak mengubah harga/master admin atau membuat koreksi atas catatan sah |
| Admin/pemilik | Android dengan akun pribadi | Seluruh pengawasan operasional, master, harga, konfigurasi, koreksi, opening/closing pengganti | Tindakan tetap tercatat sebagai admin; catatan sah tidak dapat ditimpa atau dihapus |
| Sistem server | Layanan bersama | Mengatur waktu, status, hak, keunikan transaksi, penyimpanan, sinkronisasi, backup | Tidak menggantikan keputusan operasional manusia yang memang wajib diperiksa |

Tidak ada aplikasi iOS native, aplikasi dapur terpisah, atau web admin pada cakupan ini. Pelanggan iPhone memakai web. Admin memakai aplikasi Android berdasarkan role.

## 4. Cakupan rilis operasional awal

### 4.1 Web pelanggan meja

- Masuk melalui QR unik per meja dan mengonfirmasi meja di Home saat sesi meja dibuka.
- Menampilkan keadaan penerimaan pesanan, identitas meja, menu bergambar, pencarian, kategori, tersedia/habis, loading, kosong, dan gagal.
- Memilih variasi wajib/opsional, tambahan, catatan, dan jumlah melalui popup yang mengikuti mockup.
- Meninjau keranjang pada halaman terpisah, mengubah item, mengetik jumlah, memilih dine in atau takeaway, serta melihat biaya dan total.
- Membuat pesanan dengan identitas tetap dan jendela pembayaran QRIS 15 menit.
- Mengklaim pembayaran tanpa menganggapnya otomatis lunas.
- Menampilkan menunggu verifikasi, kedaluwarsa, tidak ditemukan, kurang bayar, lunas, refund, nomor antrean, dan selesai.
- Menampilkan Pesanan Saya berupa kartu ringkas. Status pengerjaan ditampilkan ringkas pada kartu, sedangkan detail pelanggan tetap mengikuti mockup tanpa panel dapur/bar.
- Menempatkan tindakan Bayar sekarang, Coba bayar lagi, Lihat nomor antrean, dan Pesan ulang di detail sesuai status.
- Mempertahankan akses pesanan pada browser yang sama sesuai kebijakan waktu akses.

### 4.2 Android kasir/admin

- Login akun pribadi tanpa otomatis membuka atau menutup sesi operasional.
- Opening manual sekali per sesi, kas awal boleh nol, selisih memerlukan alasan, dan opening bersamaan ditolak.
- Admin boleh melakukan opening dan closing sebagai pengganti kasir. Pelaku dan role wajib tercatat.
- Shell landscape mengikuti mockup kasir: header identitas dan user, sidebar POS, Antrean, Menu, Kas, Riwayat, Setting, tanpa footer global.
- POS menangani pencarian/kategori, menu, pilihan item, keranjang, dine in/takeaway, tunai/QRIS, total, pembulatan tunai, kembalian, dan hasil transaksi.
- Antrean memisahkan daftar, detail terpilih, pesanan masuk, kelompok pengerjaan, dibuat, diserahkan, cetak, dan jalur darurat printer.
- Menu memungkinkan kasir mengubah tersedia/habis. Admin dapat mengelola menu, harga, foto, kategori, grup pengerjaan, dan grup pilihan.
- Kas menampilkan tempat uang, saldo, arus masuk/keluar/transfer, pelaku, rekonsiliasi, serta ringkasan periode.
- Riwayat menampilkan transaksi, pembayaran, refund, cetak ulang, dan koreksi terkait tanpa mengubah catatan asal.
- Setting mengikuti hak role untuk user, kategori, grup, pembulatan, printer, dan sinkronisasi.
- Penghentian penerimaan pesanan berlaku lintas jalur. Closing menampilkan seluruh penghalang, hitung fisik, selisih, alasan, dan status final.
- Draf dan tindakan offline tersimpan lokal. Tersimpan lokal dibedakan dari diterima server, lunas, dibuat, diserahkan, dan tercetak.

### 4.3 Server dan operasi

- Satu sumber resmi untuk auth, role, sesi operasional, meja, katalog, harga snapshot, pesanan, pembayaran, antrean, pengerjaan, kas, refund, koreksi, dan sinkronisasi.
- Tindakan beridentitas unik dan idempoten agar retry tidak menggandakan efek.
- Sinyal perubahan untuk Android diikuti pengambilan data resmi.
- Persistensi, backup, restore, monitoring, dan ekspor operasional tidak boleh membuat transaksi utama bergantung pada layanan eksternal.
- Aturan akses, rate limit, validasi input, dan privasi ditegakkan server.

### 4.4 Ditunda

- Reserve sebelum datang. Data dan kebutuhan tetap dipertahankan untuk tahap berikutnya, tetapi UI reserve tidak dikerjakan sekarang.
- Payment gateway dan verifikasi QRIS otomatis FR61–FR62.
- Aplikasi dapur terpisah.
- Akses pesanan pelanggan lintas browser/perangkat yang belum diputuskan.
- Pelacakan stok numerik. Tersedia/habis bukan jumlah persediaan.

## 5. Acuan pengalaman dan design system

### 5.1 Sumber visual

- Web pelanggan: `mockup/kujie-table-flow.html`.
- Android kasir/admin: `mockup/kujie-cashier.html`.
- Kredit foto contoh: `mockup/kujie-photo-credits.md`.

Salinan pada `docs/references/` tetap referensi historis. Implementasi produksi tidak menyalin state simulasi, nominal contoh, credential, atau logika transaksi dari HTML.

### 5.2 Bahasa visual bersama

- Font membulat dan ramah, identitas The Kujie, bentuk lembut, ruang putih cukup, foto proporsional, angka penting menonjol.
- Hijau untuk aksi, aktif, dan berhasil. Biru untuk informasi dan input. Amber untuk perhatian. Merah untuk kesalahan, habis, dan destruktif.
- Warna selalu disertai teks, ikon, atau bentuk. Status tidak boleh bergantung pada warna saja.
- Loading, kosong, gagal, offline, tidak berhak, data panjang, dan hasil belum pasti memiliki tampilan serta tindakan yang jelas.
- Target sentuh mudah digunakan. Fokus keyboard, label aksesibel, kontras, dan urutan navigasi dijaga.

### 5.3 Web pelanggan

- Mobile first, dominan putih/krem, header nature, kategori, foto menu, popup variasi, footer aksi, dan maskot mengikuti mockup.
- Tidak ada gulir horizontal. Safe area, keyboard, popup panjang, gambar lambat/gagal, dan viewport kecil tidak menutup aksi utama.
- Konfirmasi meja ada di Home saat membuka sesi meja, lalu tidak diulang di keranjang.
- Pesanan Saya tetap ringkas. Detail status dan tindakan dibuka dari kartu.

### 5.4 Android kasir/admin

- Tablet landscape menjadi target utama. HP landscape tetap didukung untuk UAT dan tidak boleh kehilangan fungsi inti.
- Kerangka stabil pada viewport sama. Daftar dan panel panjang menggulir di dalam area masing-masing.
- Header hanya identitas kafe, koneksi, dan user. Navigasi utama memakai sidebar ikon beserta nama.
- Enam halaman, modal, state semantik, layout dua panel, kartu, tabel, dan hierarchy tindakan mengikuti mockup kasir.
- Portrait pada HP menampilkan arahan memutar perangkat, bukan versi UI operasional kedua.

## 6. Alur utama lintas platform

1. Kasir atau admin login lalu membuka sesi dengan kas fisik awal.
2. Server menandai sesi menerima pesanan. Web pelanggan dan Android menampilkan keadaan buka yang sama.
3. Pelanggan mengonfirmasi meja di Home, memilih menu, meninjau keranjang, dan membuat pesanan.
4. Pesanan muncul di Android. Pelanggan membayar lalu mengklaim pembayaran.
5. Kasir mencocokkan nominal, waktu, dan referensi penerimaan. Klaim bukan bukti lunas.
6. Pembayaran sah mengunci status lunas dan memberi nomor antrean tepat satu kali.
7. Android mencatat dibuat serta diserahkan per grup. Pelanggan melihat status ringkas, nomor antrean, dan hasil akhir.
8. Pesanan selesai setelah seluruh grup diserahkan.
9. Kasir/admin menghentikan penerimaan, menyelesaikan penghalang, menghitung kas fisik, mencatat alasan selisih bila ada, lalu closing.
10. Seluruh platform mempertahankan riwayat dan jejak pelaku. Integrasi eksternal berjalan setelah transaksi utama aman.

## 7. Aturan yang tidak boleh berubah karena mockup

- Satu pesanan memakai satu jenis layanan. Biaya takeaway dikenakan sekali per pesanan.
- Satu pesanan aktif yang belum lunas berlaku per sesi pelanggan sesuai aturan akses.
- Harga dan pilihan menjadi snapshot transaksi. Harga baru tidak mengubah tagihan yang sudah dikunci.
- Klaim bayar bukan lunas. Referensi penerimaan tidak boleh mengesahkan dua pesanan.
- Antrean hanya diberikan setelah pembayaran sah.
- Kurang bayar belum mendapat antrean. Lebih bayar dan pembayaran ganda menghasilkan tindak lanjut yang dapat ditelusuri.
- Riwayat, pembayaran, refund, opening, kas, dan closing yang sudah sah tidak ditimpa. Koreksi admin menjadi catatan baru terkait asal.
- Tersimpan lokal, diterima server, lunas, dibuat, diserahkan, dan tercetak adalah state berbeda.
- Pengerjaan darurat sebelum verifikasi tidak otomatis melunaskan pembayaran.
- Pemesanan hanya terbuka ketika sesi menerima pesanan. Tagihan yang sudah diterima mempertahankan sisa waktu sesuai aturan.
- Pelanggan tidak dapat membuka pesanan orang lain hanya dengan kode atau nomor antrean.
- Foto bukti pembayaran tidak disimpan.

## 8. Kondisi gagal dan pemulihan

| Kondisi | Hasil yang diharapkan |
|---|---|
| QR meja salah/tidak aktif | Jelaskan masalah dan arahkan ke staf; jangan memakai meja contoh |
| Menu kosong/habis/berubah | Cegah pilihan tidak sah dan minta tinjau ulang tanpa kehilangan item lain |
| Input jumlah/uang salah | Tunjukkan perbaikan dekat input; jangan menyimpan nilai tak sah |
| Respons checkout terputus | Status belum pasti; cari pesanan dengan identitas sama sebelum retry |
| Android offline | Simpan draf/tindakan lokal, tampilkan pending, retry memakai identitas sama |
| Konflik sync | Jangan menimpa diam-diam; tampilkan kebutuhan tinjauan |
| Printer gagal/tidak pasti | Bedakan gagal dan tidak pasti; jalur darurat dicatat tanpa pekerjaan ganda |
| Pembayaran kedaluwarsa | Tidak masuk antrean; pembayaran terlambat masuk penanganan kasir |
| Kasir terputus | Web memberi peringatan keterlambatan tanpa menganggap server tutup |
| Closing terhalang | Tampilkan daftar penyebab dan tindakan; tidak membatalkan otomatis |
| Integrasi eksternal gagal | Transaksi utama tetap tersimpan; retry/alert tidak menggandakan ekspor |

## 9. Kriteria sukses dan bukti penerimaan

| Area | Kriteria |
|---|---|
| Kesetaraan desain | Layar produksi mempertahankan hierarchy, navigasi, komponen, state, dan perilaku responsif mockup; penyimpangan ditinjau |
| Alur meja | QR sampai lunas, antrean, pengerjaan, selesai, dan Pesanan Saya berjalan dengan backend nyata |
| Alur kasir | Login, opening, POS, verifikasi, antrean, menu, kas, riwayat, setting, dan closing berjalan pada Android fisik |
| Konsistensi | Web, Android, dan server menampilkan makna status yang sama tanpa duplikasi transaksi |
| Ketahanan | Reload, restart, offline, retry, klik paralel, dan respons terputus tidak menghilangkan atau menggandakan efek |
| Akses | Role ditegakkan server; pesanan pelanggan privat; akun nonaktif kehilangan akses; pelaku tetap tercatat |
| Uang | Nominal, pembulatan, kembalian, pembayaran, transfer, refund, selisih, dan koreksi dapat direkonsiliasi |
| Web | LCP ≤2,5 detik, INP ≤200 ms, CLS ≤0,1 pada kondisi NFR07; Safari iPhone dan Chrome Android diuji |
| Android | Respons simpan aman ≤2 detik; layout stabil pada tablet landscape dan HP landscape UAT; restart serta offline diuji |
| Beban | 50 kiriman hampir bersamaan tersimpan dan terlihat ≤2 detik; sampai 100 tindakan tertunda sinkron ≤30 detik pada kondisi NFR |
| Operasi | Backup dan restore diuji; monitor serta integrasi gagal secara aman; printer ECO80BT diuji nyata sebelum rilis |

Target di atas belum menjadi klaim hasil. Bukti aktual dicatat pada laporan pengujian tiap aplikasi.

## 10. Keputusan produk yang dikunci pada review ini

1. Konfirmasi meja dilakukan di Home saat membuka sesi meja dan tidak diulang di keranjang.
2. Pelanggan melihat status pengerjaan ringkas pada Pesanan Saya. Detail tetap mengikuti mockup tanpa panel dapur/bar.
3. Android menargetkan tablet landscape. HP landscape tetap didukung untuk UAT.
4. Reserve ditunda. Fokus rilis ini adalah pelanggan meja dan kasir operasional.
5. Admin boleh menggantikan kasir untuk opening dan closing. Pelaku serta role wajib tercatat.
6. Tindakan status pada Pesanan Saya berada di halaman detail, sedangkan kartu daftar tetap ringkas.

## 11. Keputusan terbuka sebelum tahap fitur terkait

- Cara akses pesanan dari browser atau perangkat lain.
- Hak menambah tempat uang dan sumber saldo aktual QRIS.
- Nilai produksi: tarif takeaway, menu, harga, pilihan, foto, daftar meja, domain, QRIS penerima, serta kas awal pertama.
- Batas jumlah item, ukuran unggah foto, aturan deaktivasi master selain menu, dan format ekspor operasional.

Keputusan terbuka tidak menghalangi persetujuan tujuan dan cakupan product spec bila fitur terkait ditandai belum siap implementasi sampai keputusan dibuat.

## 12. Sumber dan tahap berikutnya

Sumber bisnis dan teknis utama berada di vault `Proyek/The Kujie/`: FR01–FR119, NFR01–NFR31, aturan lintas jalur, opening/kas/penutupan, pengecualian/refund, pedoman UI/UX/performa, dan keputusan system design. Detail kasir pada [cashier-product-brief](cashier-product-brief.md) menjadi penjelas product spec ini, bukan product spec kedua.

Urutan persetujuan tetap: product-spec → features → tech-spec → tasks → implementasi. Setelah dokumen ini disetujui, `features.md` disusun untuk skenario dan acceptance lintas platform. Kode baru untuk penyelarasan mockup belum dimulai sebelum seluruh gerbang disetujui.

## Riwayat perubahan

- 2 November 2026: product spec awal khusus pelanggan meja dibuat sebagai usulan.
- 6 November 2026: cakupan disatukan menjadi web pelanggan, Android kasir/admin, server, dan operasi; keputusan UI lintas platform serta batas reserve dicatat untuk review.

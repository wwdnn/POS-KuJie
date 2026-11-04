# Product Spec — The Kujie

Status: **Usulan untuk ditinjau Wildan**  
Tanggal: 2 November 2026  
Tahap: spesifikasi produk sebelum implementasi  
Fokus pengerjaan saat ini: pelanggan memesan dari meja

## 1. Masalah yang diselesaikan

Pelanggan kafe perlu mengenali menu, memilih pesanan, membayar QRIS, dan melihat hasil pemeriksaan pembayaran dari HP sendiri dengan langkah singkat. Kasir harus dapat mencocokkan penerimaan uang dan menghubungkan pesanan ke antrean tanpa transaksi ganda atau status lunas yang keliru.

Pengalaman pelanggan mengikuti mockup terakhir yang telah dibahas: dominan putih, aksen nature, bentuk membulat, foto makanan menonjol, informasi singkat, dan tindakan utama selalu mudah ditemukan. Rancangan ini tidak menggantikan aturan pembayaran, hak akses, dan keselamatan data yang tercatat di FR/NFR.

## 2. Pengguna dan batas peran

| Pengguna | Kebutuhan | Batas |
|---|---|---|
| Pelanggan di meja | Memilih menu, mengatur pesanan, membayar QRIS, membuka rincian dan nomor antrean | Tanpa akun; tidak mengesahkan pembayaran atau mengatur antrean |
| Kasir | Menerima pesanan, memeriksa penerimaan QRIS, mengesahkan pembayaran, meneruskan pengerjaan dan mencatat penyerahan | Menggunakan akun staf; kewenangan mengikuti FR |
| Admin/pemilik | Mengelola menu/harga, menangani koreksi transaksi dan pengawasan | Koreksi catatan sah tidak menimpa transaksi awal |

Pekerjaan pertama berfokus pada web pelanggan. Dukungan kasir dan server tetap diperlukan untuk membuktikan satu alur pemesanan lengkap; tombol simulasi pada mockup tidak menggantikan proses kasir.

## 3. Cakupan tahap pelanggan meja

### Termasuk

- Masuk melalui QR unik per meja, menampilkan identitas meja dan keadaan penerimaan pesanan.
- Menu bergambar, pencarian, kategori yang dapat digeser, ketersediaan menu, serta keadaan kosong/gagal/memuat.
- Popup variasi, tambahan, catatan per item, harga, dan jumlah.
- Keranjang sebagai halaman terpisah: foto menu, perubahan pilihan, jumlah melalui input manual dan +/−, serta konfirmasi penghapusan.
- Satu pilihan layanan per pesanan: makan di sini atau bawa pulang; biaya takeaway sekali per pesanan.
- Rincian biaya dan total yang jelas sebelum pembayaran QRIS manual.
- Klaim bayar, pemeriksaan kasir, kedaluwarsa, bantuan pembayaran terlambat, dan hasil verifikasi pembayaran.
- Nomor antrean setelah pembayaran sah serta rincian transaksi dengan penanda LUNAS.
- Pesanan Saya, akses kembali pada browser yang sama, pembelian tambahan sebagai pesanan baru, dan pesan ulang sesuai status.
- Gangguan koneksi, hasil pengiriman belum pasti, kasir tidak aktif/terputus, perubahan harga/ketersediaan, dan pemesanan ditutup.

### Ditunda dari tahap ini

- Reserve sebelum datang; bukan dihapus dari cakupan keseluruhan produk.
- Payment gateway dan verifikasi QRIS otomatis (FR61–FR62).
- Perancangan lengkap seluruh halaman kasir/admin, pengelolaan kas, pelaporan dan integrasi eksternal. Kebutuhan ini tetap berlaku pada produk lengkap.
- Akses lintas browser/perangkat yang belum disepakati.
- Pelacakan jumlah stok/porsi; tersedia/habis tidak berarti persediaan numerik.

Tahap pelanggan selesai secara fungsi bukan berarti aplikasi kafe siap operasional penuh. Ketergantungan kasir, keamanan, backup/pemulihan, dan prosedur operasional harus lulus sebelum pemakaian nyata.

## 4. Referensi desain yang dikunci

Acuan visual adalah [mockup pelanggan meja](references/customer-table/kujie-table-flow.html), disalin dari versi percakapan terakhir setelah permintaan background dominan putih. Asal, integritas salinan, kredit foto, dan batas pemakaiannya ada di [catatan referensi](references/customer-table/README.md).

| Bagian | Perilaku/tampilan yang dipertahankan |
|---|---|
| Identitas | Logo dan maskot The Kujie, font membulat, radius lembut, bahasa Indonesia |
| Latar | Dominan putih; daun halus pada header Home; warna tidak menutupi teks |
| Warna | Hijau: aksi/aktif/berhasil; biru: identitas/informasi/input; amber: perlu perhatian; merah: habis/kesalahan/destruktif; warna disertai label/ikon |
| Foto | Foto makanan sungguhan sebagai contoh; gambar menonjol tanpa distorsi; sediakan ruang sebelum gambar dimuat |
| Header | Tinggi proporsional dan konsisten pada viewport sama; maskot tidak meninggikan header |
| Meja | Tulisan Pesanan untuk / Meja Kamu di kiri; nomor dalam container sendiri di kanan; maskot bersandar tetap sejajar |
| Menu | Kategori dapat digeser; menu habis digelapkan dan memiliki badge merah Habis; kontrol +/− jelas |
| Home | Lihat keranjang tetap terjangkau ketika daftar digulir; Lihat pesanan saya tersedia bila ada akses pesanan |
| Popup menu | Menyatu dengan Home; pilihan wajib dan harga menonjol; isi panjang bergulir; jumlah/total/aksi tetap mudah dijangkau |
| Keranjang | Halaman baru, foto per item, jumlah dapat diketik, satu pilihan layanan, rincian total dan tombol Lanjut pembayaran di footer |
| Pembayaran | Total menonjol, hitung mundur, QRIS, simpan QRIS, petunjuk singkat dan rincian; informasi koneksi ringkas di atas Saya sudah bayar dengan popup detail |
| Verifikasi | Maskot sabar, status di bawahnya, pesan singkat; rincian langsung terlihat; total berada di rincian |
| Kedaluwarsa | Maskot jam pasir; rincian langsung terlihat; Sudah terlanjur bayar? berupa tombol yang jelas membuka bantuan |
| Antrean | Maskot tiket dan nomor antrean menonjol; rincian sekaligus bukti transaksi; LUNAS berada di rincian; tidak ada panel progres dapur/bar terpisah pada mockup |
| Pesanan Saya | Kartu padat yang terlihat bisa ditekan; hanya nomor pesanan, nomor antrean bila ada, serta status |

Foto contoh belum merepresentasikan sajian asli kafe. Penggantian foto produksi tidak mengubah proporsi dan hierarki kartu. Sediakan dimensi gambar, fallback saat gagal, dan fungsi menu yang tetap berjalan ketika foto belum tersedia.

Angka meja, kode pesanan, harga, biaya takeaway, selisih pembayaran, waktu verifikasi, nomor antrean, dan gambar QR pada mockup adalah data contoh. Tidak menetapkan harga produksi atau pembayaran sah.

## 5. Alur pelanggan yang dituju

1. Pelanggan memindai QR meja. Jika tidak valid atau tidak aktif, tampilkan masalah dan arahkan menghubungi staf; jangan memakai nomor meja contoh.
2. Home menampilkan meja, menu dan status penerimaan pesanan. Ketika pemesanan tutup, pelanggan dapat melihat menu/riwayat tetapi tidak mengirim pesanan baru.
3. Pelanggan memilih item. Popup menampilkan aturan pilihan wajib/opsional, harga, tambahan dan catatan; konfirmasi hanya dapat dilakukan ketika pilihan sah.
4. Keranjang berisi item yang benar-benar dipilih. Pilihan/catatan sama dapat digabung; pilihan atau catatan berbeda menjadi baris terpisah.
5. Pelanggan meninjau layanan, rincian harga, biaya takeaway bila berlaku, total akhir, dan konfirmasi meja sesuai penyelesaian D-01.
6. Pesanan diterima dengan identitas tetap dan jendela pembayaran 15 menit; harga dikunci sesuai FR27/FR71. Penerimaan ganda atau pengiriman belum pasti tidak membuat pesanan baru.
7. Pelanggan membayar melalui aplikasi pembayaran lalu menekan Saya sudah bayar. Klaim yang diterima tepat waktu masuk menunggu verifikasi; tidak otomatis lunas dan tidak mendapat antrean.
8. Kasir mencocokkan penerimaan uang dan referensi. Pembayaran sah menghasilkan LUNAS dan nomor antrean untuk jalur meja. Pembayaran kurang belum mendapat antrean.
9. Pelanggan melihat nomor antrean dan rincian/bukti transaksi. Perkembangan internal pengerjaan tetap dicatat kasir; tampilan pelanggan mengikuti penyelesaian D-02.
10. Pesanan selesai setelah seluruh grup diserahkan, bukan saat pelanggan menekan tombol atau saat pembayaran sah. Pembelian tambahan memiliki pesanan, pembayaran dan nomor antrean baru.

## 6. Aturan yang tidak boleh berubah karena mockup

| Aturan | Referensi |
|---|---|
| Pelanggan tanpa akun; bahasa Indonesia; satu pesanan belum lunas per sesi browser termasuk verifikasi | FR92, FR100; NFR01, NFR24 |
| Jenis layanan hanya satu; biaya takeaway sekali | FR08–FR09, FR87 |
| Kelompok pilihan mengikuti wajib/opsional dan batas min/max yang ditetapkan | FR04–FR07, FR109 |
| Klaim bayar bukan bukti uang masuk; satu referensi penerimaan tidak dipakai untuk pesanan lain | FR28–FR34, FR107 |
| Verifikasi tidak kedaluwarsa hanya karena kasir belum memeriksa | FR29 |
| Pembayaran kurang/lebih/ganda/terlambat dicatat sesuai aturan, bukan diasumsikan berhasil | FR35, FR66–FR70 |
| Harga saat checkout dikunci; pesan ulang memakai pemeriksaan harga/ketersediaan terbaru | FR71–FR72, FR114 |
| Antrean hanya setelah pembayaran sah; tambahan pembelian mendapat identitas sendiri | FR36, FR38 |
| Rincian sekaligus bukti transaksi tersedia setelah pembayaran sah; riwayat sah tidak dihapus/ditimpa | FR44, FR90–FR91 |
| Pemesanan baru hanya saat sesi menerima pesanan; tagihan lama mempertahankan sisa waktu ketika penerimaan dihentikan | FR79–FR83, FR115–FR119 |
| Kasir terputus bukan berarti server tutup; jelaskan keterlambatan; pengecualian pengerjaan tidak otomatis melunaskan | FR95; NFR18–NFR19 |
| Akses pesanan sulit ditebak, tidak cukup nomor antrean; berakhir lima jam setelah selesai/dibatalkan | FR100, FR113; NFR24 |
| Foto bukti pembayaran tidak disimpan | FR107; NFR25 |

## 7. Kondisi yang harus dapat dipahami pelanggan

| Kondisi | Hasil yang diharapkan |
|---|---|
| Menu kosong / pencarian tanpa hasil | Maskot dan pesan sesuai penyebab; jalan kembali ke kategori/menu tersedia |
| Menu habis | Tidak dapat ditambah; beda visual jelas, bukan mengandalkan warna saja |
| Pilihan wajib belum lengkap | Kelompok ditandai; tindakan konfirmasi belum aktif dan alasannya jelas |
| Jumlah kosong/tidak sah | Jelaskan perbaikannya; jangan menyimpan jumlah negatif, pecahan atau pesanan tak sengaja |
| Keranjang kosong | Ajakan kembali memilih menu; tidak dapat melanjutkan pembayaran |
| Harga/ketersediaan berubah sebelum pengesahan | Minta tinjau ulang rincian sesuai FR71–FR72; uang terlanjur masuk ditangani kasir |
| Pengiriman belum pasti | Jangan klaim gagal maupun berhasil; pertahankan data dan pastikan pesanan yang sama sebelum ulang |
| Kasir tidak terhubung/tidak aktif | Peringatan ringkas yang tetap terlihat di footer pembayaran; detail melalui popup; tidak mengubah pembayaran menjadi lunas |
| Pemesanan tutup | Tidak ada pesanan baru; pesanan yang sudah diterima tetap mengikuti aturan status/waktunya |
| Pembayaran kedaluwarsa | Tidak masuk antrean; pesan ulang menjadi draf baru bila pemesanan terbuka |
| Sudah membayar tagihan kedaluwarsa | Jangan bayar ulang; tampilkan langkah menunjukkan nominal/waktu/referensi kepada kasir |
| Pembayaran tidak ditemukan | Belum lunas; tindakan berikutnya mengikuti keputusan kasir dan sisa jendela pembayaran sesuai FR70/FR100/FR114 |
| Pembayaran kurang | Selisih jelas; pelunasan pada pesanan yang sama; belum mendapat antrean |
| Pembayaran lebih | Pesanan dapat lanjut setelah sah; kelebihan tercatat sebagai refund yang dapat ditelusuri |
| Akses pesanan berakhir | Tolak akses lama sesuai kebijakan; jangan menghapus riwayat transaksi staf |

Batas numerik jumlah item dan pesan kesalahannya harus dirinci di features/tech-spec; jangan mengambil batas tidak terdokumentasi dari mockup.

## 8. Kriteria sukses dan bukti penerimaan

| Area | Kriteria |
|---|---|
| Alur utama | Dari QR meja sampai LUNAS dan antrean dapat diselesaikan dengan pemeriksaan kasir nyata; kode/nominal tidak tertukar |
| Konsistensi desain | Seluruh halaman mengacu referensi yang dikunci; penyimpangan dicatat dan ditinjau, bukan redesign diam-diam |
| Kejelasan status | Pelanggan membedakan belum bayar, klaim menunggu verifikasi, kedaluwarsa, lunas dan refund melalui teks serta penanda |
| Stabilitas | Pada viewport sama, frame/header/footer tidak meloncat ketika popup/scrollbar/status berubah; foto proporsional dan tombol tetap terjangkau |
| Ketahanan | Reload, tab lain, klik berulang atau respons terputus tidak menggandakan pesanan, antrean, pembayaran atau timer |
| Performa web | LCP ≤ 2,5 detik, INP ≤ 200 ms, CLS ≤ 0,1, di kondisi/perangkat NFR07; bukti pengukuran wajib |
| Penerimaan transaksi | Konfirmasi penyimpanan aman ≤ 2 detik; uji 50 pengiriman hampir bersamaan terlihat pada kasir online ≤ 2 detik, tanpa data hilang/ganda (NFR04–NFR05) |
| Privasi | Pesanan orang lain tidak bisa dibuka hanya dengan kode/nomor antrean; tidak menyimpan foto bukti bayar |
| Cakupan uji | Keadaan kosong/padat/memuat/gagal, HP Android kelas rendah, Safari iPhone, koneksi putus, waktu habis dan pengesahan bersamaan diperiksa |

Target bukan klaim capaian. Metode dan hasil pengujian implementasi disimpan di repo pada tahap berikutnya. NFR lain tetap berlaku sesuai komponen, termasuk sinkronisasi kasir, backup/restore dan kompatibilitas pembaruan.

## 9. Perbedaan yang perlu diputuskan sebelum implementasi terkait

| ID | Temuan | Usulan untuk ditinjau, belum menjadi keputusan |
|---|---|---|
| D-01 | FR86/FR112 meminta konfirmasi meja sebelum pembayaran. Dalam iterasi mockup, nomor meja dihapus dari keranjang dan hanya ditonjolkan pada Home. | Pertahankan keranjang terakhir; letakkan konfirmasi pada highlight meja di Home. Bentuk interaksi dan waktu konfirmasinya perlu disetujui. Alternatif: konfirmasi ringkas saat lanjut pembayaran. Jangan menambahkan nomor meja kembali ke keranjang tanpa persetujuan. |
| D-02 | FR14/FR113 menyebut perkembangan/status pengerjaan. Instruksi desain meminta halaman antrean berisi nomor dan rincian tanpa progres dapur/bar. | Pertahankan halaman antrean tanpa panel progres; status singkat pada Pesanan Saya perlu disepakati apakah cukup pembayaran + selesai, atau memuat tahap pengerjaan. Pencatatan internal staf tetap mengikuti FR40–FR43. |
| D-03 | FR114 menjelaskan Bayar sekarang/Coba bayar lagi/Pesan ulang, tetapi kartu mockup terakhir dibatasi nomor pesanan, antrean dan status. | Pertahankan kartu ringkas; tempatkan tindakan sesuai status pada halaman rincian setelah kartu ditekan. |
| D-04 | Mockup masih memakai QRIS, harga, biaya dan identitas meja contoh. | Pemilik menyediakan QRIS penerima, menu/harga/aturan pilihan, tarif takeaway, daftar meja, domain dan foto produksi sebelum rilis. Tidak menetapkan nilai contoh sebagai konfigurasi asli. |

D-01 dan D-02 memerlukan keputusan pemilik. D-03 adalah usulan penempatan untuk menyatukan kebutuhan dan desain. Detail teknis yang belum dipilih dibahas di tech-spec, bukan diputuskan diam-diam melalui dokumen produk.

## 10. Tahap berikutnya dan batas persetujuan

Urutan mengikuti SOP Development: product-spec → features → tech-spec → tasks → implementasi.

Persetujuan product-spec menyepakati tujuan/cakupan/kriteria, bukan menganggap semua detail teknis atau keputusan terbuka telah disetujui. Setelah product-spec disetujui, susun features dengan skenario penerimaan dan pemetaan FR/NFR rinci. Jangan menulis kode aplikasi sebelum keempat dokumen disetujui.

Belum ada struktur kode/layer yang dibentuk pada tahap ini. Prinsip sederhana dan reuse proporsional diterapkan pada tech-spec; tidak menambahkan design pattern karena belum ada kebutuhan implementasi yang membenarkannya.

## 11. Sumber

Sumber bisnis dan pedoman berada di vault `/Users/wwdnn/Documents/Obsidian Vault/`:

- `Prosedur/SOP Development.md` dan `Prosedur/Standar Development.md`.
- `Proyek/The Kujie/Mulai di Sini.md`.
- `Proyek/The Kujie/Bisnis/Functional Requirement.md`.
- `Proyek/The Kujie/Bisnis/Tambahan Functional Requirement — Ketahanan operasional.md`.
- `Proyek/The Kujie/Bisnis/Pesanan dari meja.md`.
- `Proyek/The Kujie/Teknis/Non Functional Requirement.md`.
- `Proyek/The Kujie/Teknis/Pedoman UI, UX, dan Performa.md`.
- `Proyek/The Kujie/Teknis/System Design — Keputusan Awal.md`.
- `Proyek/The Kujie/Tata Kelola/SOP Dokumentasi Proyek.md`.

Dokumen ini merangkum kebutuhan untuk review dan menautkan ID asal; tidak mengubah FR di vault. Bila bertentangan, gunakan keputusan pemilik yang terverifikasi dan catat penyelesaiannya di dokumen terdampak.

## Metadata standar lintas platform

Status: Usulan untuk review Wildan. Revisi: 2 November 2026. Platform: WEB — tahap pelanggan meja; dependensi AND dan SRV. Pemilik persetujuan: Wildan.

Struktur, istilah, sumber utama dan cara pembuktian mengikuti [standar dokumentasi](documentation-standard.md). Cakupan dokumen ini tetap sesuai judul/subjek di atas, bukan spesifikasi lengkap seluruh produk. [Roadmap keseluruhan](implementation-roadmap-draft.md) menghubungkan web, Android, server dan operasi; statusnya usulan perencanaan. Keputusan terbuka pada dokumen ini tetap belum disetujui.

## Lampiran perencanaan — 2 November 2026

Atas permintaan pemilik, [phase](implementation-phases.md) dan [task](tasks.md) disusun sebagai draf lintas web pelanggan, Android kasir/admin dan server. Keduanya belum menandakan persetujuan dokumen pendahulu atau izin implementasi. Produk Android dirinci dalam [brief kasir](cashier-product-brief.md); penundaan reserve tetap berlaku.

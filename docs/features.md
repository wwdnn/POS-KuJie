# Features The Kujie

Status: **Disetujui Wildan, 6 November 2026**

Revisi: 6 November 2026

Acuan produk: [product-spec](product-spec.md), disetujui 6 November 2026

Acuan pengalaman:

- Web pelanggan: `mockup/kujie-table-flow.html`
- Android kasir/admin: `mockup/kujie-cashier.html`

Dokumen ini menetapkan perilaku pengguna dan acceptance criteria. Mockup mengatur hierarchy, navigasi, state, interaksi, dan design system. Server tetap mengesahkan identitas, role, harga, pembayaran, antrean, waktu, kas, serta status. Data dan simulasi hardcode dari mockup tidak menjadi kontrak produksi.

## F01. Identitas visual dan state bersama

### Perilaku

- Web dan Android memakai identitas The Kujie yang konsisten: tipografi membulat, hijau sebagai aksi/sukses, biru sebagai informasi/input, amber sebagai perhatian, merah sebagai error/destruktif, latar putih atau krem, kartu lembut, foto proporsional, dan angka penting yang menonjol.
- Status tidak hanya dibedakan dengan warna. Teks, ikon, bentuk, atau label selalu menyertai warna.
- Setiap area data memiliki keadaan loading, kosong, gagal, offline, tidak berhak, konflik, dan berhasil sesuai konteks.
- Aksi utama tetap terlihat dan mudah disentuh. Aksi berbahaya meminta konfirmasi.
- Bahasa pengguna tidak menampilkan enum, kode internal, stack trace, atau detail keamanan.

### Acceptance criteria

1. Seluruh layar produksi memakai token warna, tipografi, radius, spacing, elevation, ikon, dan ukuran sentuh bersama, bukan nilai ad hoc per layar.
2. Target sentuh utama minimal 44 dp/px CSS, fokus terlihat, label aksesibel tersedia, dan perubahan status penting diumumkan ke teknologi bantu.
3. Loading tidak menggeser layout utama secara berlebihan; error menyebut tindakan pemulihan; empty state membedakan belum ada data dari filter tanpa hasil.
4. Foto lambat atau gagal tidak menghalangi nama, harga, status tersedia, maupun tindakan utama.
5. Data panjang, nominal besar, label panjang, dan daftar padat tidak memotong informasi wajib atau menutup aksi.

## F02. Masuk staf dan identitas sesi

### Perilaku

- Kasir dan admin masuk dengan akun pribadi.
- Login hanya membentuk identitas staf. Login tidak membuka atau menutup sesi operasional.
- Akun nonaktif atau role tanpa izin ditolak server dengan pesan aman.
- Setelah masuk, Android menampilkan nama, role, status koneksi, status sinkronisasi, dan aksi keluar pada header tetap.
- Restart aplikasi tidak boleh mengubah sesi operasional atau menghidupkan sesi lokal yang sudah tidak ada di server.

### Acceptance criteria

1. Kolom wajib, loading, credential salah, akun nonaktif, jaringan gagal, dan retry memiliki state berbeda.
2. Password dapat ditampilkan atau disembunyikan tanpa menghapus input.
3. Token disimpan memakai mekanisme aman platform dan dihapus saat logout atau dicabut server.
4. Server menegakkan seluruh role. Menyembunyikan tombol di Android bukan satu-satunya kontrol akses.
5. Bila server menyatakan tidak ada sesi aktif, cache lokal lama tidak boleh menggantikan hasil tersebut.

## F03. Opening, status layanan, dan pergantian staf

### Perilaku

- Kasir atau admin dapat membuka sesi operasional secara manual.
- Opening menerima kas awal Rp0. Bila kas awal berbeda dari closing sebelumnya, alasan wajib diisi.
- Sebelum final, pengguna meninjau kas awal, closing sebelumnya bila tersedia, selisih, alasan, identitas pelaku, dan waktu.
- Hanya satu sesi aktif. Opening hampir bersamaan menghasilkan satu sesi sah dan satu penolakan konflik.
- Staf berikutnya melanjutkan sesi yang sama setelah login. Pergantian staf tidak membuat opening baru.
- Status menerima pesanan berlaku serentak pada Android dan web.

### Acceptance criteria

1. Kasir dan admin memiliki perilaku opening yang sama, tetapi actor dan role aktual dicatat serta terbaca kembali.
2. Opening tidak dapat final ketika alasan selisih diwajibkan tetapi kosong.
3. Hasil opening menampilkan identitas sesi resmi dari server, bukan ID lokal baru.
4. Web menolak pesanan baru ketika sesi belum dibuka atau penerimaan dihentikan.
5. Restart Android atau server tidak membuat sesi kedua dan tidak mengubah pelaku opening.

## F04. Home dan katalog pelanggan meja

### Perilaku

- Pelanggan membuka web melalui QR unik meja.
- Home menampilkan identitas meja, status penerimaan pesanan, identitas The Kujie, dan akses ke Pesanan Saya.
- Pelanggan mengonfirmasi meja sekali di Home sebelum melihat menu. Konfirmasi tidak diulang di keranjang.
- Menu menampilkan foto, fallback foto, nama, deskripsi, harga, kategori, status tersedia/habis, pencarian, loading, empty, error, serta retry.
- QR salah atau nonaktif tidak pernah memakai meja contoh atau fallback.

### Acceptance criteria

1. QR valid mengambil identitas meja dari server; QR salah, nonaktif, atau gagal dimuat menampilkan penyebab aman dan arahan staf.
2. Konfirmasi meja bertahan selama sesi pelanggan yang sah dan tidak diminta ulang saat berpindah Menu, Keranjang, Pembayaran, dan Pesanan Saya.
3. Pencarian dan kategori tidak menghapus keranjang.
4. Empty katalog dibedakan dari filter tanpa hasil. Filter dapat direset.
5. Item habis tetap dapat dikenali tetapi tidak dapat dimasukkan ke keranjang.
6. Web tidak memiliki overflow horizontal pada viewport 320 sampai 412 px.

## F05. Konfigurasi item dan keranjang pelanggan

### Perilaku

- Memilih kartu menu membuka popup atau bottom sheet item. Kartu hanya menampilkan foto 4:3, nama, harga, dan tombol +; detail ada di popup. Tanpa foto: huruf awal nama pada blok netral.
- Toast tampil top-center dengan warna per jenis: sukses hijau, error merah, peringatan amber.
- Dialog berinput menjaga field fokus dan tombol aksi terlihat di atas keyboard.
- Pelanggan memilih variasi tunggal, tambahan multi-pilih, jumlah, dan catatan maksimal 200 karakter sesuai min, max, dan required dari server.
- Harga item diperbarui saat pilihan atau jumlah berubah.
- Keranjang berada pada halaman terpisah dan menampilkan foto, pilihan, catatan, harga snapshot, jumlah, subtotal, biaya, dan total.
- Item dapat diedit, jumlah dapat diubah dengan tombol atau input, dan hapus meminta konfirmasi.
- Dine in dan takeaway saling eksklusif. Biaya takeaway diterapkan sekali per pesanan.

### Acceptance criteria

1. Submit item nonaktif sampai semua aturan pilihan sah.
2. Konfigurasi item identik digabung; konfigurasi berbeda tetap menjadi baris berbeda.
3. Popup panjang menggulir di area isi tanpa menutup judul dan aksi utama.
4. Input jumlah menolak nol, negatif, bukan angka, dan nilai di atas batas yang disetujui tanpa merusak keranjang.
5. Reload atau keyboard terbuka tidak menghilangkan keranjang yang sudah disimpan sesuai kebijakan sesi.
6. Nilai biaya dan total divalidasi server. Nilai produksi tidak hanya berasal dari konstanta web.
7. Perubahan harga atau ketersediaan menandai item terdampak, mempertahankan item lain, dan meminta tinjau ulang sebelum checkout.

## F06. Checkout, QRIS pelanggan, dan hasil belum pasti

### Perilaku

- Checkout memakai identitas pesanan tetap yang dibuat klien untuk retry aman.
- Server mengembalikan kode pesanan, nominal resmi, penerima QRIS, gambar atau data QRIS, deadline 15 menit, rincian biaya, dan status awal.
- Halaman pembayaran mengikuti mockup: nominal dominan, countdown, QRIS, simpan QR, petunjuk, rincian, dan aksi Saya sudah bayar.
- Klaim bayar memindahkan pesanan ke menunggu verifikasi, bukan langsung lunas.
- Respons terputus ditampilkan sebagai hasil belum pasti. Web mencari pesanan dengan identitas sama sebelum mengirim ulang.

### Acceptance criteria

1. Klik ganda, dua tab, reload, retry, atau respons terputus tidak membuat pesanan kedua.
2. Countdown memakai deadline resmi server dan pulih benar setelah reload.
3. QRIS, nama penerima, dan nominal tepat berasal dari konfigurasi server.
4. Menekan Saya sudah bayar tidak memberikan antrean atau label lunas sebelum verifikasi sah.
5. Hasil klaim yang terputus tidak disebut gagal atau sukses sampai status resmi ditemukan.
6. Pesanan kedaluwarsa tidak dapat dibayar ulang memakai tagihan lama.
7. Pelanggan yang merasa sudah membayar setelah kedaluwarsa mendapat kode dan arahan bantuan kasir.

## F07. Pesanan Saya, detail, dan status pelanggan

### Perilaku

- Pesanan Saya menampilkan kartu ringkas: kode, nomor antrean bila ada, status pembayaran, status pengerjaan ringkas, dan affordance membuka detail.
- Tindakan Bayar sekarang, Coba bayar lagi, Lihat nomor antrean, dan Pesan ulang hanya muncul pada detail sesuai status.
- Detail menampilkan receipt, layanan, item dan pilihan, subtotal, biaya, total, metode, waktu, pembayaran, refund, antrean, serta status ringkas.
- Pelanggan tidak melihat panel dapur/bar rinci.
- Akses berlaku pada browser yang sama selama kebijakan akses; browser lain tidak dapat membuka pesanan hanya dengan kode atau nomor antrean.

### Acceptance criteria

1. Enum backend tidak tampil mentah kepada pelanggan.
2. Unpaid, partial, not found, awaiting verification, expired, verified, queued, in progress, completed, cancelled, late arrival, dan refunded memiliki pesan serta tindakan yang tepat.
3. Pembayaran kurang tidak mendapat antrean. Pembayaran sah mendapat tepat satu nomor antrean dari server.
4. Status selesai hanya tampil setelah seluruh grup diserahkan menurut server.
5. Reload mempertahankan daftar dan detail yang masih sah tanpa membuka akses pesanan lain.
6. Pesan ulang membuat identitas baru, meninjau ulang harga dan ketersediaan, lalu meminta persetujuan total.
7. Kondisi pelanggan offline dibedakan dari kasir tidak terhubung.

## F08. Shell dan navigasi Android

### Perilaku

- Setelah login dan gate opening, Android memakai shell landscape tetap dengan header dan sidebar.
- Sidebar berisi POS, Antrean, Menu, Kas, Riwayat, dan Pengaturan. Halaman aktif terlihat jelas.
- Header berisi identitas The Kujie, status koneksi, status sync, user, role, dan popover akun.
- Tablet landscape menjadi target utama. HP landscape untuk UAT tetap menyediakan semua fungsi inti melalui panel responsif dan scroll internal.
- Portrait menampilkan arahan memutar perangkat, bukan versi operasional kedua.

### Acceptance criteria

1. Perpindahan halaman tidak membuka tumpukan Activity terpisah tanpa hierarchy atau kehilangan state halaman.
2. Header dan sidebar stabil; daftar dan panel panjang menggulir di areanya sendiri.
3. Kembali dari modal atau detail memulihkan halaman, pilihan, filter, dan fokus sebelumnya.
4. Resolusi tablet sasaran dan HP landscape tidak menutup total, tindakan final, atau status koneksi.
5. Setiap item sidebar memiliki ikon, label, state aktif, label aksesibel, dan hak akses yang sesuai.

## F09. POS Android tunai dan QRIS

### Perilaku

- POS memakai layout dua panel sesuai mockup: katalog di kiri, keranjang dan pembayaran di kanan.
- Katalog menampilkan pencarian, kategori, foto, harga, tersedia/habis, variasi, tambahan, catatan, dan jumlah.
- Keranjang mendukung edit, hapus, input jumlah, dine in/takeaway, subtotal, biaya, pembulatan sesuai metode, total, tender, dan kembalian.
- Kasir memilih Tunai atau QRIS pada alur yang sama.
- Tunai baru lunas setelah uang diterima. QRIS baru lunas setelah penerimaan resmi diverifikasi.
- Hasil transaksi menampilkan nomor antrean dan receipt; cetak adalah state terpisah.
- Pesanan kasir wajib mengisi satu field: nomor meja (dine in) atau nama pelanggan (takeaway) (FR122); tampil di antrean, struk, dan riwayat.

### Acceptance criteria

1. Tunai dan QRIS menghasilkan snapshot item, pembayaran, dan antrean secara atomik.
2. Pembulatan berlaku sekali pada total tunai; QRIS tidak dibulatkan.
3. Tender kurang tidak dapat menyelesaikan tunai. Kembalian dihitung dari total resmi.
4. POS QRIS dapat membuat transaksi kasir dari awal tanpa sesi pelanggan meja.
5. Retry memakai identitas transaksi sama. Respons online putus tidak boleh membuat fallback dengan ID baru.
6. Keranjang hanya dibersihkan setelah penyimpanan server atau antrean lokal benar-benar berhasil.
7. Offline menampilkan tersimpan lokal, bukan diterima server atau lunas.
8. Item habis atau harga berubah meminta tinjau ulang sebelum final.
9. Pesanan kasir tanpa nomor meja/nama ditolak validasi di klien dan server.

## F10. Verifikasi pembayaran dan pengecualian

### Perilaku

- Antrean verifikasi menampilkan klaim pelanggan dan transaksi QRIS kasir yang memerlukan pemeriksaan.
- Android menampilkan notifikasi lokal saat pesanan web masuk atau klaim bayar menunggu verifikasi (FR121), dari sinyal SSE lalu sync pull, tanpa FCM; satu pesanan satu notifikasi.
- Kasir mencocokkan kode, nominal, waktu, dan referensi penerimaan.
- Sistem menangani pembayaran kurang, lebih, tidak ditemukan, terlambat, dan ganda tanpa menghapus catatan asal.
- Kasir mencatat masalah. Admin membuat koreksi atau tindak lanjut sesuai hak.
- Referensi penerimaan yang sama tidak boleh melunasi dua pesanan.

### Acceptance criteria

1. Verifikasi sah memberi satu nomor antrean tepat satu kali.
2. Verifikasi paralel atas pesanan atau referensi sama menghasilkan satu hasil sah dan konflik yang jelas.
3. Pembayaran kurang tetap partial dan tidak masuk antrean.
4. Lebih, ganda, dan terlambat menghasilkan record tindak lanjut atau refund yang dapat dibaca kembali.
5. Koreksi admin menjadi record terkait baru; transaksi dan pembayaran asal tetap utuh.
6. Kasir tidak dapat menjalankan tindakan admin hanya dengan memodifikasi UI atau payload.

## F11. Antrean, pengerjaan, penyerahan, dan cetak

### Perilaku

- Halaman Antrean (Android): satu body yang menampilkan semua antrean langsung, tanpa panel detail di kanan dan tanpa kartu "Pesanan masuk" terpisah. Default tampilan kartu: order paling lama menunggu jadi kartu besar "SEKARANG" di atas, sisanya grid kartu. Tombol di header beralih ke tampilan daftar (satu baris per order); pilihan tersimpan di perangkat.
- Kartu dan baris menampilkan kode, meja/Takeaway, ringkasan item, lama menunggu, foto menu pertama, dan satu chip hanya untuk pengecualian (siap diserahkan). Pesanan yang menunggu cek pembayaran tampil sebagai kartu/baris biasa berpenanda kuning dengan tombol "Periksa". Chip header "Reserve (n)" dan "Pembayaran terlambat (n)" membuka daftarnya; "Segarkan" diganti tarik ke bawah.
- Menekan kartu/baris/tombol Detail membuka popup detail antrean. Semua aksi (Selesai dibuat, Sudah diantar, Cetak tiket/struk, Catat masalah) hanya ada di popup. Popup mengikuti perubahan order dan tutup sendiri bila order selesai.
- Menekan notifikasi pesanan langsung membuka detail order itu (popup detail untuk order di antrean, popup periksa bayar untuk order yang menunggu verifikasi).
- Pesanan baru muncul dengan menarik body Antrean ke bawah (pull to refresh) dan lewat polling 5 detik. Hanya body yang ikut tertarik, header dan sidebar tetap.
- Form menu tidak punya field urutan: menu baru otomatis ditaruh di akhir kategorinya (urutan terbesar + 1), menu lama mempertahankan urutan. Foto menu diganti dengan tombol "Ganti foto"/"Tambah foto" di dalam kotak foto.
- Detail menampilkan item per grup pengerjaan, jumlah harus dibuat, sudah dibuat, sudah diserahkan, serta tindakan Buat, Serahkan, dan Cetak.
- Dibuat berbeda dari diserahkan. Grup bergerak independen. Pesanan selesai setelah seluruh grup diserahkan.
- Print queue lokal bertahan setelah restart dan membedakan pending, berhasil, gagal, tidak pasti, cetak ulang, serta manual/darurat.
- Cetak ulang mempertahankan nomor antrean dan memberi label CETAK ULANG.

### Acceptance criteria

1. Progres yang ditampilkan berasal dari state resmi atau state lokal tertunda yang diberi label, bukan selalu di-reset ke nol.
2. Jumlah dibuat tidak dapat melebihi kebutuhan sah; jumlah diserahkan tidak dapat melebihi jumlah dibuat.
3. Retry aksi setelah respons terputus tidak menggandakan jumlah.
4. Printer gagal atau tidak pasti tidak otomatis dianggap berhasil dan tidak membuat pekerjaan kedua.
5. Catatan darurat menyimpan kode asal, waktu, pelaku, rincian, dan hasil pencocokan.
6. Pemulihan koneksi tidak membuat ulang order online, pembayaran, pengerjaan, atau cetak yang sudah ada.

## F12. Menu dan master

### Perilaku

- Halaman Menu mengikuti kartu, filter, detail, dan editor pada mockup.
- Kasir dapat mengubah tersedia/habis, termasuk saat offline melalui antrean sync.
- Admin dapat mengelola nama, harga, foto, kategori, grup pengerjaan, grup pilihan, opsi, status aktif, dan urutan.
- Nonaktif berbeda dari habis. Riwayat transaksi tetap memakai snapshot lama.

### Acceptance criteria

1. Web dan Android membaca katalog resmi yang sama, termasuk foto dan deskripsi.
2. Kasir tidak dapat mengubah harga, foto, kategori, grup, atau struktur pilihan.
3. Admin dapat melihat validasi sebelum menyimpan dan konflik versi tidak menimpa perubahan diam-diam.
4. Foto memiliki batas ukuran/format yang disetujui, fallback, progres unggah, retry, dan penghapusan aman.
5. Perubahan tersedia/habis terlihat di web setelah refresh/sinyal tanpa mengubah transaksi terkunci.
6. Pilihan bersama hanya dipakai bila aturan min, max, harga, dan maknanya identik.

## F13. Kas dan rekonsiliasi

### Perilaku

- Halaman Kas menampilkan tempat uang, saldo, arus masuk/keluar, transfer, pembayaran, refund, hitung fisik, pelaku, role, waktu, dan referensi.
- Transfer memiliki dua sisi atomik. Catatan kas tidak dipakai untuk menutupi selisih closing.
- QRIS tidak disebut saldo aktual tanpa sumber pencocokan yang disetujui.
- Filter, pencarian, dan ringkasan periode mengikuti mockup tanpa mengubah ledger.

### Acceptance criteria

1. Setiap mutasi memiliki ID, jenis, nominal positif, sumber/tujuan yang sah, waktu server, actor, role, serta referensi terkait.
2. Transfer gagal tidak meninggalkan hanya satu sisi.
3. Refund dan koreksi terlihat pada rekonsiliasi tanpa mengubah pembayaran asal.
4. Saldo dapat direkonsiliasi dari opening, transaksi, mutasi, transfer, refund, dan hitung fisik.
5. Role tanpa izin ditolak server untuk mutasi yang dibatasi.
6. Pagination dan filter tidak mengubah total resmi periode.

## F14. Riwayat dan audit

### Perilaku

- Halaman Riwayat tersedia bagi kasir dan admin sesuai batas role.
- Riwayat menampilkan sesi, transaksi, pembayaran, refund, koreksi, mutasi kas, opening, closing, actor, role, serta jejak cetak.
- Pengguna dapat mencari kode, memfilter periode/status/metode, membuka detail, dan mencetak ulang sesuai hak.
- Catatan sah tidak dapat diedit atau dihapus. Tindak lanjut menjadi record baru yang terkait.

### Acceptance criteria

1. Kasir dapat membaca riwayat operasional yang diizinkan tanpa memperoleh aksi admin.
2. Admin dapat menelusuri asal dan seluruh tindak lanjut suatu transaksi.
3. Daftar sesi historis tersedia dan tidak bergantung hanya pada current session.
4. Cetak ulang tercatat, memakai nomor transaksi/antrean sama, dan diberi label.
5. Pagination stabil saat data baru masuk dan tidak menduplikasi baris.
6. Opening dan closing menampilkan actor serta role aktual.

## F15. Pengaturan, user, printer, dan sinkronisasi

### Perilaku

- Pengaturan memiliki bagian User, Kategori, Grup pengerjaan, Pembulatan, QR meja, QRIS, Template struk, Printer, dan Sinkronisasi.
- QR meja (FR120): daftar meja dan QR aktif; admin nonaktif/aktifkan/regenerasi, kasir hanya lihat; QR dapat dicetak atau diunduh.
- QRIS (FR123): hanya admin mengunggah dan mengganti gambar QRIS; disimpan di media server, rujukan di setting berversi dan beraudit.
- Template struk (FR124): hanya admin; blok terstruktur (logo, nama kafe, alamat, footer, tampil meja/nama, antrean, kasir, lebar 58/80 mm) dengan pratinjau, bukan editor bebas.
- Admin mengelola user, role, status aktif, master, dan konfigurasi. Kasir melihat atau mengubah hanya bagian yang diizinkan.
- Printer memiliki pilih perangkat, status koneksi, test print, queue, retry, dan hasil terakhir.
- Sinkronisasi menampilkan cursor, pending, diterima, konflik, ditolak, dependency terhalang, retry, dan waktu terakhir.

### Acceptance criteria

1. Admin dapat membuat, mengubah, menonaktifkan user, dan mengatur ulang akses melalui kontrak server tanpa melihat password lama.
2. Menonaktifkan user mencabut akses aktif sesuai kebijakan keamanan.
3. Pengaturan pembulatan dan biaya tersimpan server serta dipakai konsisten oleh POS.
4. Test print tidak mengubah transaksi atau status produksi.
5. Konflik sync memerlukan tinjauan dan tidak diarsipkan otomatis sampai diselesaikan.
6. Status lokal, diterima server, lunas, dibuat, diserahkan, dan tercetak selalu dibedakan.
7. Kasir menerima 403 saat mengubah QR meja, gambar QRIS, atau template struk; admin berhasil dan tercatat di audit.
8. QR meja nonaktif ditolak web; regenerasi membuat QR baru dan menolak yang lama.

## F16. Stop orders dan closing

### Perilaku

- Kasir atau admin menghentikan penerimaan pesanan baru sebelum closing.
- Tagihan yang sudah diterima mempertahankan sisa waktunya. Klaim tepat waktu tetap diperiksa.
- Closing menampilkan penghalang dan tindakan: pesanan aktif, verifikasi, penyerahan, pending sync, konflik, print unknown, dan catatan darurat/kertas.
- Pengguna menghitung fisik, membandingkan expected dan actual, serta mengisi alasan wajib bila selisih.
- Closing offline disimpan sebagai draf. Final menunggu server dan rekonsiliasi.
- Admin boleh menggantikan kasir; actor dan role aktual tercatat.

### Acceptance criteria

1. Stop orders serentak mencegah pesanan web dan POS baru tanpa membatalkan tagihan berjalan.
2. Closing tidak membatalkan pesanan aktif otomatis untuk meloloskan penghalang.
3. Expected, actual, selisih, alasan, actor, role, dan waktu terbaca kembali.
4. Pernyataan catatan kertas lengkap tidak boleh selalu bernilai benar tanpa input atau bukti pengguna.
5. Klik ganda atau respons putus tidak menutup sesi dua kali.
6. Gangguan ekspor, Telegram, atau backup tidak menghalangi closing sah.
7. Setelah closing final, sesi berikutnya tetap memerlukan opening manual.

## F17. Offline, sinkronisasi, dan konflik Android

### Perilaku

- Draf dan tindakan tertunda disimpan lokal dengan identitas tetap sebelum UI menyatakan tersimpan.
- Push diproses berurutan menurut dependency. Pull memakai cursor/version dan tidak menjadikan sinyal SSE sebagai data resmi.
- Conflict, rejected, blocked dependency, duplicate, dan accepted memiliki state serta tindakan berbeda.
- State lokal yang sudah tersinkron dipertahankan minimal sesuai retensi produk; konflik tetap ada sampai diselesaikan.

### Acceptance criteria

1. Restart tidak menghapus draf, outbox, print queue, cursor, atau hasil konflik.
2. ACK hilang dan retry mengirim action ID sama serta menghasilkan satu efek.
3. Respons online putus tidak membuat objek baru dengan UUID berbeda pada fallback.
4. UI hanya membersihkan input setelah write lokal atau server terbukti berhasil.
5. Konflik harga, status, atau versi tidak menimpa server maupun lokal secara diam-diam.
6. Hingga 100 tindakan tertunda tersinkron sesuai urutan dan dependency dalam target NFR.

## F18. Operasi, backup, ekspor, dan monitoring

### Perilaku

- Server menyimpan state secara persisten dan aman terhadap restart.
- Backup terjadwal, restore, ekspor sesi, monitor eksternal, dan notifikasi tidak berada di jalur commit transaksi utama.
- Retry integrasi memakai identitas tetap dan tidak menggandakan ekspor atau notifikasi transisi.
- Operasi menyediakan readiness yang membedakan proses hidup dari layanan siap.

### Acceptance criteria

1. Restart server mempertahankan sesi, pesanan, pembayaran, antrean, kas, dan audit.
2. Backup harian dan retensi 30 hari dapat diverifikasi; restore diuji pada salinan terisolasi.
3. Data Android yang belum sync tidak diklaim sudah masuk backup server.
4. Ekspor parsial dapat dilanjutkan tanpa baris ganda.
5. Server mati terdeteksi dari luar dalam target NFR dan pemulihan dicatat tanpa spam.
6. Kegagalan integrasi tidak membatalkan transaksi atau closing yang sah.

## F19. Keamanan dan privasi

### Perilaku

- Server menjadi enforcement point untuk auth, role, kepemilikan order, validasi input, rate limit, dan perubahan state.
- Pesanan pelanggan privat terhadap sesi browser lain.
- Secret, token, password, credential, connection string, dan data pembayaran sensitif tidak berada di source, log, URL, atau crash report.
- Foto bukti pembayaran tidak disimpan.

### Acceptance criteria

1. Kode pesanan dan nomor antrean tidak cukup untuk membaca order pelanggan.
2. Token yang dicabut atau user nonaktif kehilangan akses.
3. Login dan endpoint sensitif memiliki pembatasan percobaan yang disetujui.
4. Seluruh input eksternal divalidasi server; error tidak membocorkan internal.
5. Cleartext hanya boleh pada konfigurasi development terisolasi; produksi memakai HTTPS dan konfigurasi URL di luar source.
6. Log audit menyimpan actor dan tindakan, bukan password, token, atau data rahasia.

## F20. Penerimaan lintas platform

### Skenario wajib

1. Kasir membuka sesi, web berubah menjadi menerima pesanan, pelanggan membuat pesanan, membayar, kasir memverifikasi, antrean diberikan, grup dibuat/diserahkan, pelanggan melihat selesai, lalu sesi ditutup.
2. Kasir membuat transaksi tunai dan QRIS dari POS Android sampai receipt dan antrean.
3. Admin menggantikan kasir untuk opening atau closing; role dan actor terbaca kembali.
4. Android offline saat membuat transaksi, aplikasi restart, koneksi pulih, tindakan tersinkron satu kali.
5. Respons putus setelah commit server pada checkout, verifikasi, POS, progres, mutasi kas, dan closing tidak menggandakan efek.
6. Dua perangkat atau dua tindakan paralel mencoba opening, verifikasi referensi, progres, refund, transfer, dan closing yang sama.
7. Printer menghasilkan berhasil, gagal, tidak pasti, cetak ulang, dan jalur manual tanpa menggandakan pekerjaan.
8. Harga, ketersediaan, dan master berubah saat web atau Android memegang draf lama.
9. Akun dinonaktifkan ketika sesi aplikasi masih terbuka.
10. Backup dipulihkan, ekspor diulang, monitor gagal/pulih, dan integrasi pendukung mati tanpa kehilangan transaksi utama.

### Bukti penerimaan

- Web: automated test, typecheck, build, browser nyata Safari iPhone dan Chrome Android, viewport 320–412 px, keyboard, jaringan lambat/offline, serta pengukuran LCP, INP, CLS.
- Android: unit test, build, install, dan UAT HP fisik landscape; tablet landscape nyata atau ukuran target yang disetujui; restart, offline, konflik, penyimpanan, serta printer ECO80BT nyata.
- Server: unit/integration/race/load/security test, persistensi restart, restore, retry/idempotensi, serta rekonsiliasi uang/status.
- Bukti aktual dicatat pada `apps/*/REPORT.md`. Kriteria yang belum diuji tidak boleh diberi status lulus.

## Gap kontrak yang wajib diselesaikan pada tech spec

1. Pembuatan order QRIS dari POS Android tanpa sesi pelanggan meja.
2. Foto/deskripsi menu dan kontrak media untuk web serta Android.
3. Status pengerjaan ringkas dan refund pada kontrak order pelanggan.
4. CRUD user, deaktivasi, role, dan reset akses.
5. Riwayat kasir, daftar sesi historis, audit opening/closing, cash counts, transfer, koreksi, serta cetak.
6. Nilai closing sebelumnya dan pembacaan cash counts.
7. Print job persisten beserta hasil gagal/tidak pasti/reprint/manual.
8. Refund umum untuk koreksi dan item gagal, bukan hanya pembayaran lebih/ganda.
9. Penyelarasan tipe state klien web dan struktur katalog Android dengan kontrak server aktual.
10. Identitas retry offline Android agar fallback tidak membuat transaksi baru.

## Ditunda

- Reserve sebelum datang dan seluruh UI reserve.
- Payment gateway serta verifikasi QRIS otomatis FR61–FR62.
- Aplikasi dapur terpisah.
- Akses order pelanggan lintas browser/perangkat sampai keputusan produk dibuat.
- Stok numerik.

## Gerbang berikutnya

Setelah dokumen ini disetujui, `tech-spec.md` menyelesaikan arsitektur, model state, kontrak API, data, keamanan, offline/idempotensi, media, printer, migrasi, performa, observability, pengujian, rollout, dan rollback. Implementasi penyelarasan mockup belum dimulai sebelum `tech-spec.md` dan `tasks.md` disetujui.

## Riwayat perubahan

- 6 November 2026: draf pertama disusun dari product spec yang disetujui, audit mockup web, audit mockup Android, dan audit kontrak backend aktual.

- Dialog POS Android: petunjuk scroll (bayangan 16dp di tepi bawah selama ada konten di bawah); tanpa keyboard area scroll berakhir di antara baris; mode padat (font>1.15 atau layar pendek) menaruh field pendek berdampingan. Keranjang POS pada font>1.15 memakai label "Ubah" agar stepper jumlah tak terpotong; judul seksi yang tak muat saat keyboard terbuka disembunyikan utuh.

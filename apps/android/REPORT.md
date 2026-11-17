# Laporan validasi fondasi Android

- Wrapper Gradle 8.10.2 tersedia dan `./gradlew --version` berhasil.
- `./gradlew help --offline --no-daemon --console=plain` dihentikan setelah 45 detik karena tidak menghasilkan keluaran sesudah pesan awal daemon. Karena itu konfigurasi proyek dan unit test belum terbukti berhasil.
- Mesin ini hanya memiliki JDK 23; Android SDK tidak ditemukan di lokasi standar dan Android Gradle Plugin 8.7.3 serta Kotlin Android plugin 2.0.21 tidak ditemukan di cache Gradle. Tidak ada SDK atau distribusi besar yang diunduh.

## Langkah validasi berikutnya

1. Pasang JDK 17 dan Android SDK Platform 35 melalui Android Studio.
2. Buka `apps/android`, atur Gradle JDK ke JDK 17, lalu jalankan sinkronisasi dengan akses ke repositori plugin.
3. Jalankan `./gradlew help`, `./gradlew :app:testDebugUnitTest`, dan `./gradlew :app:assembleDebug` dari folder ini.

## P2 — Login, status dan pembukaan sesi, data master lokal

File implementasi:

- `app/src/main/java/com/thekujie/pos/domain/SessionRules.kt`: validasi login, status sesi, izin membuka sesi, selisih kas, dan kontrak `ActionEnvelope`.
- `app/src/main/java/com/thekujie/pos/data/PosDatabase.kt`: delapan entity, DAO, dan Room database versi 2.
- `app/src/main/java/com/thekujie/pos/data/StaffRepository.kt`: kontrak remote, stub login/sesi/action, dan repository penyimpan staf serta sesi.
- `app/src/main/java/com/thekujie/pos/data/PosServices.kt`: penyedia database/repository aplikasi.
- `app/src/main/java/com/thekujie/pos/LoginActivity.kt`, `MainActivity.kt`, layout XML, dan manifest: login dan layar sesi landscape.
- `app/src/test/java/com/thekujie/pos/domain/SessionRulesTest.kt`: unit test JVM tanpa Android runtime.
- `build.gradle.kts` dan `app/build.gradle.kts`: plugin kapt dan Room 2.6.1.

Belum terverifikasi: sinkronisasi Gradle, kompilasi Kotlin/Room, unit test, build APK, dan perilaku perangkat karena Android SDK belum tersedia. Stub menerima akun demo `kasir`/`kasir`; belum terhubung ke API atau sinkronisasi master. Stub hanya menyimpan sesi dalam proses aplikasi; saldo closing terakhir belum tersedia sampai alur closing dan sinkronisasi server diimplementasikan. Database versi 2 dibuat sebagai skema baru; jika ada database versi 1 di perangkat nyata, migrasinya harus disediakan sebelum rilis.

Sesudah Android SDK Platform 35 dan JDK 17 tersedia: buka `apps/android` di Android Studio dan sync; jalankan `./gradlew :app:testDebugUnitTest :app:assembleDebug`; lalu uji login, kelima label status, kas awal Rp0, alasan selisih, dan respons pembukaan sesi bersamaan pada perangkat/emulator landscape. Uji migrasi database dengan data versi 1 bila versi tersebut pernah dipakai di perangkat.

## P5 — outbox sync, antrean pengerjaan, tiket, catatan darurat (2026-11-05, belum dikompilasi)

File implementasi:

- `domain/SyncRules.kt`: aturan outbox (urutan batch, arsip 48 jam, retry blocked_dependency) dan aturan pengerjaan (batas produksi, syarat penyerahan, pesanan selesai saat semua grup diserahkan).
- `data/SyncEntities.kt`: entity `sync_outbox`, `sync_state`, `local_orders`, `print_queue` + DAO; database naik versi 3.
- `data/SyncEngine.kt`: enqueue aksi offline, push batch ke `/api/v1/sync/push`, pull `/api/v1/sync/changes` dengan cursor, terapkan `order.upsert` ke Room.
- `data/TicketBuilder.kt`: baris tiket dapur/bar 58mm per grup kerja, penanda CETAK ULANG.
- `WorkQueueActivity.kt` + layout: kartu antrean per grup dengan tombol dibuat/serahkan/cetak; sinkron manual; cetak ditandai antre lokal.
- `EmergencyNoteActivity.kt`: catatan darurat terkait kode pesanan asal, lewat outbox `emergency.match_note`.
- `StaffRepository.kt`: `progress`, `syncPush`, `syncChanges`, helper tiket/antre lokal.
- `app/src/test/.../SyncRulesTest.kt`, `TicketBuilderTest.kt`: unit test JVM.

Status verifikasi: belum dikompilasi/diuji karena Android SDK belum ada di mesin; rencana verifikasi lewat HP Android fisik yang dihubungkan ke laptop (build debug dijalankan dari laptop, aplikasi terpasang di HP). `testImplementation org.json:json` ditambahkan supaya unit test JVM tidak memakai stub android.jar. Setelah SDK/HP siap: `./gradlew :app:testDebugUnitTest :app:assembleDebug`, uji login→buka sesi→verifikasi→antrean pengerjaan→produksi→serahkan→tiket→catatan darurat di HP landscape, termasuk mode offline lalu sinkron.

## P6 — POS tunai kasir + closing (2026-11-05, belum dikompilasi)

- `domain/PosRules.kt`: pembulatan sekali (up/down/none), validasi tender + kembalian, total keranjang + biaya takeaway sekali, teks penghalang closing. Murni, tanpa import Android.
- `data/StaffRepository.kt`: `cashSale` (online via sync/push; gagal jaringan → antre outbox offline-first), `settings`, `closingCheck`, `recordCashCount`, `closeSession`.
- `PosCashActivity.kt` + `activity_pos_cash.xml`: pilih menu → keranjang → toggle takeaway → uang diterima → total+ pembulatan + kembalian live → simpan (fallback offline); tombol Closing: closing-check → dialog penghalang → hitung fisik laci → close.
- `MainActivity.kt`/`activity_main.xml`/manifest: tombol "Kasir tunai" (KASIR/ADMIN, landscape).
- `app/src/test/.../PosRulesTest.kt`: rounding, tender/change, takeaway sekali, barrier text.

Status verifikasi awal: unit test JVM ditulis tetapi belum dijalankan saat toolchain Android belum tersedia.

## Verifikasi HP fisik terbaru (2026-11-06)

- `./gradlew clean :app:testDebugUnitTest :app:lintDebug :app:assembleDebug`: BUILD SUCCESSFUL.
- APK debug terpasang sukses pada Samsung SM-A325F, Android 13, melalui USB.
- Aplikasi diluncurkan nyata dalam landscape dan menampilkan login tanpa crash.
- Screenshot aktual: `/Users/wwdnn/.hermes/cache/scratch/thekujie-android-latest.png`.
- Temuan visual: form login masih berupa UI dasar, ruang kosong besar, dan letterbox hitam pada HP. Belum parity mockup tablet.
- Belum diverifikasi: login dengan backend, opening, POS, pembayaran, antrean, fulfillment, offline/restart, closing, printer Bluetooth.

## T040. Room migration dan durable outbox

- Room v4, `exportSchema=true`, schema di `app/schemas/`; `MIGRATION_3_4` eksplisit (tabel `drafts`, `device_counter` diisi dari sequence outbox tertinggi), tanpa destructive migration.
- `enqueue`: draf + outbox + sequence persisten dalam satu transaksi; `actionId` yang sama saat retry mengembalikan baris lama.
- ACK dalam satu transaksi; outcome rejected/unknown ditandai `rejected`, tidak dihapus. Pull: changes + cursor + epoch satu transaksi per halaman; epoch berubah reset cursor, outbox/print queue utuh.
- Terverifikasi: `testDebugUnitTest`, `lintDebug`, `assembleDebug`, `assembleDebugAndroidTest` sukses.
- `connectedDebugAndroidTest` di SM-A325F Android 13: 2 tes lulus (migrasi v3 ke v4 menjaga outbox dan mengisi sequence, 100 aksi berurutan, retry `actionId` sama tidak menggandakan). Schema `3.json` dibuat dari commit sebelum T040.

## T041. Secure auth dan typed API client

- Satu `ApiClient` (timeout, header auth, request ID, mapping error). Hasil: Success, HttpError, Conflict, NetworkError, ParseError, UnknownCommit (tulis terkirim tanpa respons), Unauthorized.
- Server hanya menerbitkan satu token tanpa endpoint refresh, jadi 401 menghapus token sekali (serialized, banyak request paralel hanya memicu satu sign-out) lalu kembali ke login. Keputusan disetujui; endpoint refresh belum ada di server.
- `SecureTokenStore`: AES-GCM Keystore, SharedPreferences hanya IV dan ciphertext. Data tak terbaca memaksa logout, tanpa fallback plaintext.
- `StaffRemoteDataSource` memakai `ApiClient` dan mengembalikan DTO typed (`SettingsDto`, `CatalogMenu`, `ClosingCheck`, `CashCount`, `CashSaleResult`, `SyncPage`). `PosCashActivity` tidak lagi memakai `URL.readText()` atau JSON. Change type sync tak dikenal diabaikan.
- Cleartext hanya di manifest debug (`src/debug`); manifest release mati.
- Verifikasi: 28 unit test JVM (ApiClient, 401 paralel, UnknownCommit, parser, manifest), `lintDebug`, `assembleDebug`, `assembleRelease`, 5 tes instrumented di SM-A325F (Keystore round trip, ciphertext korup, migrasi, outbox). `make lint` bersih.
- Belum: Activity lain (QRIS, WorkQueue, Emergency, Ticket) masih membaca `JSONObject` dari `itemsJson`/payload outbox, dirapikan di T042. Login ke backend nyata di HP belum dicoba.

## T042. Repository per fitur dan screen state contracts

- Kontrak repository per fitur di `application/Repositories.kt` (Auth, Session, Catalog, Order, Payment, Fulfillment, Cash, Print, Sync), implementasi di `data/repository`. `StaffRepository` dipecah dan dihapus; `StaffRemoteDataSource` tinggal transport. `PosServices.repositories()` merakit semuanya.
- `Controller<State>` generik dengan state immutable. Controller: Login, Main (sesi), PosCash, Qris, WorkQueue, EmergencyNote. Activity hanya render dan kirim event (`bind`); tidak ada `JSONObject`, `runCatching` data, atau `PosServices.repository` di `ui/`.
- `itemsJson` diparse sekali di repository menjadi `WorkOrder`/`WorkItem`. `TicketBuilder` pindah ke domain, murni.
- Penjualan tunai: ID aksi dan ID pesanan dibuat sekali per percobaan dan dipakai ulang saat kirim ulang dengan keranjang sama. Jaringan putus atau hasil tak pasti masuk outbox dengan ID yang sama (server dedupe), tidak lagi membuat penjualan kedua. Penolakan pasti dari server membuang draf. Tombol ganda diblok oleh `claim`. Pembukaan sesi dan catatan darurat memakai pola ID yang sama.
- Verifikasi: 35 unit test JVM (termasuk 8 tes controller dengan repository palsu), `lintDebug`, `assembleDebug`, `assembleRelease`, 5 tes instrumented di SM-A325F. `make lint` bersih.
- Belum: UI belum dicoba manual di HP (klik tiap layar). Polling QRIS 5 detik masih di Activity. Layout visual penuh di T050+.

## T050. Design resources, shell, portrait gate

- Resources: `colors`, `dimens` (+ `values-sw600dp` untuk header 68 dp dan sidebar 82 dp), `styles`, `strings`, ikon vektor, shape drawable. Token mengikuti `tokens.css` web. Font lokal belum ada (lisensi Nunito belum dicek), memakai font sistem.
- `MainActivity` jadi shell satu Activity: sidebar enam destination (POS, Antrean, Menu, Kas, Riwayat, Setting) dengan state aktif dan label aksesibel, header (identitas, chip koneksi, chip sync pending, user, role, keluar). Pindah halaman mengganti panel, tidak menumpuk Activity. Destination aktif dipulihkan setelah rotasi/process death lewat saved state.
- `ShellState` (domain) dan `ShellController` (application). Gagal jaringan hanya mengubah chip menjadi Offline, tidak logout. Token ditolak server kembali ke login. Role di luar kasir/admin melihat pemberitahuan tanpa akses.
- `layout-port/activity_main.xml` hanya logo, arahan putar, dan catatan data aman. `screenOrientation=landscape` dihapus dari `MainActivity`. Login dan layar lama tetap landscape.
- Rollback/transisi: layar kasir lama dipindah ke `LegacyMainActivity` dan dibuka dari tombol di panel POS, sampai T051/T052 menggantikannya. Panel Antrean membuka `WorkQueueActivity` lama.
- Verifikasi: 40 unit test (5 tes shell baru), `lintDebug`, `assembleDebug`, `assembleRelease`, 5 tes instrumented di SM-A325F, `make lint`. Portrait gate diperiksa lewat screenshot di HP. Shell landscape setelah login belum dilihat (butuh login manual).
- Belum: tablet fisik, panel Menu/Kas/Riwayat/Setting (placeholder, T054 sampai T057), isi panel POS dan Antrean (T052, T053).

## T051. Login dan opening dalam arsitektur baru

- Login: layout baru memakai token, field autofill, tombol tampilkan kata sandi, state sibuk/error. Login tidak membuka sesi otomatis.
- Opening pindah ke panel POS di shell: status sesi, saldo closing sebelumnya, kas awal (Rp0 sah), alasan selisih wajib saat berbeda, ID aksi dan sesi dipakai ulang saat hasil tak pasti. Sesi yang sudah aktif hanya dilanjutkan, tombol buka tersembunyi. Role selain kasir/admin tidak bisa membuka.
- `LegacyMainActivity` dan layoutnya dihapus (paritas tercapai). Panel POS membuka kasir tunai, panel Antrean membuka antrean dan verifikasi QRIS.
- Server: `GET /staff/operational-sessions/current` mengembalikan 500 saat belum ada sesi. Sekarang 200 dengan status `not_open`, sesuai spec (menimpa cache klien). Tes server baru.
- Verifikasi: 42 unit, `lintDebug`, `assembleRelease`, 5 instrumented, tes `httpapi` (termasuk buka sesi serentak), `make lint`. UAT layar dilakukan user di HP.
- Catatan dev: server :8080 lama memakai DB `thekujie_test`. Server dev baru di :8081 (DB `thekujie_dev`), HP lewat `adb reverse 8081`.

## T052 (bagian awal): bukti data nyata terhadap server dev

- `LiveServerTest` (androidTest, opt-in lewat argumen `liveServer` dan `livePassword`, dilewati di gate biasa) menjalankan tumpukan app asli di HP: login kasir, katalog, settings, buka sesi, jual tunai, kirim ulang aksi yang sama, pull sync, antrean lokal berisi order, outbox kosong. Lulus di SM-A325F terhadap server dev dengan DB berisi.
- Bug nyata yang ditemukan tes ini dan diperbaiki: rute settings salah (`/api/v1/settings`, harus `/api/v1/staff/settings`); parser katalog membaca `menus` padahal server mengirim `data.items`; feed `sync/changes` tidak memuat item, nomor antrean, jenis layanan, dan memakai nama field Go (`EntityType`, `Payload`) bukan `type`/`data`. Server kini mengirim `order.upsert` lengkap dengan item dan grup kerja.
- `ApiFailure` kini membawa penyebab parse agar diagnosis tidak buta.
- `.gitignore` memakai `data/` yang diam-diam mengabaikan semua paket `data/` Android (ApiClient, Repositories, tes T040 sampai T042 belum pernah ter-commit). Diganti `/data/` dan folder backup server; semua berkas itu masuk commit ini.
- Gate: unit, `lintDebug`, `assembleRelease`, `connectedDebugAndroidTest` (6 tes), `go test -p 1 ./...` (setelah menghapus skema `preview` sisa), `make lint`.

## T052: kasir tunai sesuai mockup

- Panel kasir tunai menyatu di shell saat sesi aktif: status sesi, pencarian, kategori dari server, grid tiga kolom, foto menu atau placeholder mockup, pagination, keranjang, pilihan dine in/takeaway, total, pembulatan, dan tombol pembayaran.
- Dialog item mengikuti mockup: grup wajib amber, grup opsional biru, radio/checkbox sesuai batas server, harga opsi, catatan, jumlah, subtotal, validasi pilihan wajib, serta edit pilihan dari keranjang.
- Dialog pembayaran tunai mengikuti mockup: metode Tunai aktif dan QRIS nonaktif, input serta preset uang, total, kekurangan/kembalian, dan konfirmasi hanya aktif saat uang cukup.
- Payload penjualan membawa opsi dan catatan. Harga baris mencakup tambahan, pilihan identik digabung, pilihan berbeda tetap terpisah. Katalog, kategori, grup, batas, dan harga bersumber dari API.
- Parser role kasir diperbaiki agar nilai `cashier` dari server benar-benar mendapat akses kasir. Activity kasir lama dan layout duplikat dihapus.
- Verifikasi visual pada SM-A325F dibandingkan dengan mockup 1280×800 untuk panel, dialog opsi, keranjang, dan dialog pembayaran. Struktur, warna, proporsi, state wajib, serta kembalian sesuai.
- Verifikasi: 45 unit test, `lintDebug`, `assembleRelease`, dan 6 instrumented test pada SM-A325F terhadap server dev nyata. Tes live membuktikan katalog/grup opsi dari API, penjualan dengan opsi, idempotensi, pull sync, antrean lokal, serta outbox kosong.

## T052 putaran 2: fungsi disamakan dengan mockup
- Jumlah bisa diketik (1–999) di dialog opsi dan keranjang; minus pada 1 minta konfirmasi hapus; plus mentok 999.
- Menu habis tampil berlabel Habis dan tak bisa dipilih; bayar mengecek ulang katalog.
- Nominal tunai Rp0 ditolak; kolom kembalian berubah warna saat kurang.
- Layar sukses: nomor antrean, kembalian, Pesanan baru. Empty state produk dan keranjang.
- Belum: font Nunito, skala ponsel, state fokus (putaran visual berikut).

## T052 putaran 3: visual disamakan dengan mockup (belum diterima user)
- Ukuran mockup dipakai 1:1 (dp/sp, tanpa skala 0.78), font Nunito 400/600/700/800/900 dibundel, latar putih.
- Shell baru: header 68dp hijau muda + logo + chip akun (popup Tutup sesi/Logout), sidebar 82dp ikon Lucide 21dp, tombol nav 62x63 dengan bayangan.
- Session bar di atas dua kolom, kolom kiri dan keranjang (601dp) ikut scroll seperti mockup 914x411.
- Ikon diganti set Lucide stroke 1.7. Logo dari mockup.
- Gate: unit test, lint, assembleRelease lulus. Cek screenshot HP hanya lewat vision, belum bukti final.

## T052 putaran 4: layout adaptif lintas lebar layar
- Lebar tersedia menentukan padding (22/15dp), lebar keranjang (315/280dp), jumlah kolom grid (2-3, min 150dp per kartu), dan tinggi foto kartu (100-168dp, rasio tetap, tanpa layout shift).
- Tinggi panel mengikuti layar (min 601dp), jadi layar tinggi tidak menyisakan ruang kosong.
- Diukur lewat uiautomator di HP: 685dp, 914dp, 1000dp+ lebar. Semua kartu, pagination, total, dan Pembayaran terjangkau.

## T052 putaran 5: sesi, closing, gate, dan buka sesi mengikuti mockup
- Popover akun, detail sesi, hentikan/lanjutkan pesanan, form Tutup sesi (saldo seharusnya, selisih langsung, alasan, centang kertas, Simpan hitung, Selesaikan closing, daftar pesanan penghalang, layar Sesi ditutup), gate POS (belum dibuka, dihentikan, ditutup), dan modal Buka sesi 2 langkah memakai ukuran mockup.
- Hentikan pesanan memakai aksi server `session.stop_orders`; tampilan berubah hanya bila server sukses. Closing memakai `closing-check`, `cash-counts`, dan `session.close`.
- Dialog yang berisi field: seluruh kartu bisa digulir, `adjustResize`, tanpa extract mode. Diukur di HP: angka ketikan terbaca di atas keyboard (uang fisik, kas awal, alasan selisih).
- Bug diperbaiki: `session.open` kini mengirim `cash_account_id`; status sesi tidak lagi jatuh ke sesi lokal lama saat server `not_open`; shell refresh setelah hentikan pesanan dan closing.
- Tertahan server: "Lanjutkan pesanan" (tidak ada aksi resume, ditolak "Belum tersedia di server") dan nama pembuka sesi (tidak disimpan, tampil tanpa nama). QRIS nonaktif di Android.
- Belum diukur per elemen ke mockup: dialog closing/opening, portrait dan layar sempit; audit popup item/bayar/hapus/review/sukses.

## T052 putaran 6: audit popup POS
- Hapus item, Periksa pesanan: kartu putih 520dp, judul 22sp, teks 12sp muted, tombol rata kanan/kiri sesuai mockup.
- Pembayaran berhasil: status, kotak nomor antrean, kotak kembalian, baris cetak, tombol Cetak tiket kerja dan Pesanan baru (1.3 : 1), rincian "Detail pembayaran & struk" bisa dibuka (Total, Tunai diterima, Cetak struk, Lihat antrean). Cetak masih menyusul T059.
- Semua dialog POS: kartu bisa digulir, tanpa keyboard layar penuh (`IME_FLAG_NO_EXTRACT_UI`), `adjustResize`. Diukur di HP: uang diterima (100.000), catatan item (catatan_uji) terbaca di atas keyboard; dialog sukses yang lebih tinggi dari layar bisa digulir ke tombol dan rincian.
- Bug diperbaiki: dialog Pembayaran dulu memakai keyboard layar penuh sehingga isian tak terlihat.

## T053: Antrean
- Papan antrean, detail pesanan (grup Dapur/Bar, tombol + per item, selesai grup, Sudah diantar?), Catat masalah, dock Pesanan masuk. Header detail biru sesuai mockup.
- Progres dibaca dari server (`GET /orders/{id}/progress`), hitungan per item diturunkan dari total grup. Tap + mengirim ke server dengan `expectedVersion`.
- Scroll: daftar dan grup punya ScrollView sendiri yang merebut gestur dari scroller halaman; posisi scroll tidak reset saat polling (render dilewati bila state sama). Diukur uiautomator: baris bergeser saat swipe di list.
- Data nyata: DB dev `work_requirements` cocok dengan tampilan HP (P-00001 dapur 1/1 diantar, bar 2/2; P-00010 dapur 1/2 setelah tap +).
- Belum: server tanpa aksi `order.record_issue` (Catat masalah hanya outbox); cetak tiket/struk (T059); Reserve kosong; audit portrait/sempit.

## T053 putaran 2: pemisah komponen dan aksi grup
- Papan antrean kini dalam wadah abu-hijau berbingkai 2dp, detail dalam kartu putih berbingkai biru 2dp, jarak antar keduanya 22dp.
- Tiap grup: tombol penuh "Selesai semua dapur/bar" (48dp) di atas item, garis pemisah antar item, tombol + hijau 56x52dp dengan hitungan 1/2 di sebelahnya, "Sudah diantar" 52dp. Diukur uiautomator: semua target ≥ 48dp.

## T053 putaran 3: konfirmasi, kode antrean, kartu compact
- "Selesai semua dapur/bar" kini meminta konfirmasi ("Ya, semua selesai" / "Belum"); tidak ada aksi ke server sebelum konfirmasi. Diuji di HP: Belum tidak mengubah DB, Ya mengubah `completed_quantity` 0 ke 1.
- Kode A-01 berulang karena DB dev memuat pesanan queued dari sesi yang sudah ditutup (nomor antrean reset per sesi). Data uji dibersihkan (status completed + publish ke change_log); antrean aktif kini A-01..A-03. Perilaku aplikasi tidak diubah.
- Kartu antrean: tinggi 86 ke 60dp, jarak antar kartu 8 ke 14dp, kode 21sp.
- Catatan: server tidak menutup pesanan queued saat sesi ditutup, sehingga bisa muncul kode ganda lintas sesi di produksi. Perlu keputusan (lihat F16).
- Test: `finishAllNeedsConfirmation`.

## T054: Menu
- Halaman Menu: hero "Kelola menu", cari, filter Aktif/Habis/Nonaktif dengan hitungan, kategori, kartu 4 per halaman (2 kolom, 155dp), pager, popup detail (foto, harga dasar, grup, pill status, grup pilihan + chip). Layout compact (lebar <= 900dp) mengikuti media query mockup.
- Kasir ubah Tersedia/Habis lewat outbox `menu.set_availability` dengan `expected_version`; kartu langsung berubah, label "menunggu sinkron" bila belum terkirim. Diuji di HP: Kopi Tubruk jadi Habis, server `available=false` version 2.
- Kolom cari: keyboard tanpa layar penuh, tombol cari menutup keyboard. Diukur: kolom di y 427-462px, hasil "Nasi Goreng" terlihat.
- Helper bersama dipindah ke `PosUi` (foto, chip, pager, empty state) dipakai POS dan Menu.
- Belum: server tanpa endpoint staf katalog, jadi Nonaktif selalu 0 dan editor admin (Ubah, Menu baru, Grup pilihan) hanya penanda "menyusul". Portrait/sempit belum diaudit.
- Test: `MenuControllerTest`.

## T055: Kas

- Halaman Kas sesuai mockup: tiga kartu tempat uang (Kas kafe, Kas kasir, QRIS), jejak uang dengan cari, Sesi ini/Semua, filter jenis, dan detail baris.
- Popup Catat pergerakan uang (masuk, keluar, pindah) → Periksa catatan → simpan; popup Catat hasil hitung; menu Pilihan kas. Input nominal berkelompok titik, tetap terlihat di atas keyboard (uiautomator `[392,320][1574,462]`).
- Catat uang masuk/keluar lewat outbox `cash.record_movement`; Pindah uang dan Hitung fisik wajib online.
- Uji HP lawan server nyata: Uang keluar Rp25.000 → saldo Laci Rp4.108.000 jadi Rp4.083.000, baris jejak 4 jadi 5.
- Belum: kartu QRIS (Rp— karena server belum punya sumber), Rekap periode, Tambah tempat uang, Ringkasan uang (tampil toast "menyusul"). Pindah uang belum diuji di HP.
- Gate: unit test, lint, release, `make lint` bersih.

## Audit tombol aksi (layar sempit)

Diukur di HP (SM-A325F, 914x411dp) lewat uiautomator, semua halaman dan popup, sebelum dan sesudah.

- Target tap minimum 48dp untuk tombol aksi: chip kategori, pager, filter Menu/Kas, Sesi ini/Semua, Rekap periode, Pilihan kas, ubah menu, pill Tersedia/Habis, preset uang, tombol Kembali/Hapus/Simpan/Batal di popup, stepper jumlah, tombol Tutup (x) di semua popup, item popover akun.
- Tampilan tetap 1:1 mockup: `PosUi.tall` membungkus tampilan kecil dengan area tap 48dp.
- Kolom cari: seluruh kotak memfokus kolom, bukan hanya garis teks 13dp.
- Sidebar: tinggi item mengikuti layar (48dp di bawah 480dp, 63dp di atasnya) supaya enam menu dan label tidak terpotong.
- Popup opsi item: tombol "Tambah ke pesanan" dipasang di bawah ringkasan dan tidak ikut scroll, sebelumnya terpotong 38dp.
- Header popup disatukan (`modalHeader`), duplikat di `SessionDialogs` dihapus.
- Sisa terukur <48dp bukan masalah: kolom input (teks 11-14dp di dalam kotak 48dp), dan node dipotong tepi jendela oleh uiautomator (dicek lewat piksel).
- Belum diuji: portrait/lebar kurang dari 900dp, popup Pindah uang, Hitung fisik, detail baris Kas.

## Posisi tombol footer popup

Aturan satu untuk semua popup: footer rata kanan, tombol sekunder (Batal, Belum, Tutup, Kembali) di kiri, aksi utama paling kanan.

- Diperbaiki: Hapus item, "Sudah diantar?" dan "Selesai semua" di Antrean, detail Menu (sebelumnya utama di kiri atau rata kiri).
- Diukur dari bounds di HP: Catat uang, Periksa catatan (Ubah kiri, simpan kanan), Hapus item (Batal kiri, Hapus kanan), detail Menu (Tutup kiri, Ubah menu kanan).
- Dibiarkan sesuai mockup: Detail sesi dan sukses bayar memakai tombol bertumpuk selebar popup.
- Diukur kemudian di HP: "Selesai semua bar" (Belum kiri, Ya kanan), Pilihan kas (semua 48dp, scroll sampai tombol terakhir), Hitung (Simpan pemeriksaan 48dp setelah scroll), Pembayaran (Konfirmasi 48dp).

### Keranjang POS di layar pendek
- Panel keranjang tidak lagi terpotong: tinggi minimal 480dp, halaman discroll, daftar baris scroll di dalam panel, Total dan Pembayaran selalu di bawah panel.
- "Ubah pilihan" dan kotak jumlah 48dp (sebelumnya 26dp dan 40dp).
- Diukur: setelah scroll, Pembayaran 48dp penuh terlihat; stepper 48x48dp.

## Debounce pencarian Android

- Seluruh input pencarian di POS, Menu, Kas, dan Riwayat menunggu 150 ms setelah ketikan terakhir sebelum memfilter atau meminta data.
- Input tidak melepas fokus saat debounce berjalan, jadi keyboard tetap terbuka selama pengguna mengetik.
- Uji instrumented di SM-A325F Android 13 membuktikan tiga perubahan teks cepat hanya menghasilkan satu pencarian akhir setelah jeda dan tidak memanggil `clearFocus`.

## T056: Riwayat
Data nyata dari `GET /api/v1/staff/transactions` (kasir dan admin, keyset cursor, pencarian, filter refund). Diukur di SM-A325F (914x411dp).

- Tabel transaksi, pencarian, filter "Refund menunggu", "Muat lagi", detail transaksi, dan konfirmasi refund via endpoint yang sudah ada.
- Pencarian cocok ke kode transaksi, meja, dan nomor antrean (`A-02`). Sebelumnya antrean tidak terbaca dan pesanan tanpa meja tidak pernah cocok; kini ada tes server.
- Semua target tap 48dp (sidebar, profil, chip filter, wadah pencarian 126px, baris, Tutup, footer detail).
- Footer popup detail menempel di bawah dan tidak ikut scroll; sebelumnya "Catat masalah" dan "Cetak struk" terdorong keluar layar. `PosUi.dialog(pinned=)` dipakai.
- Belum ada: cetak ulang (T059) dan "Catat masalah" (belum ada `order.record_issue`). Tombol menampilkan pesan menyusul, tidak memalsukan aksi.
- Uji refund di HP dilewati atas permintaan pengguna: tidak ada refund pending di DB dev. Alurnya dicakup tes otomatis server dan `HistoryControllerTest`.
- Portrait tidak berlaku: aplikasi dikunci landscape.

## T057: Setting (tahap awal)
Enam bagian di rel kiri: User, Kategori, Group kerja, Pembulatan, Printer, Sinkronisasi.

- User menampilkan akun yang sedang login. Kategori, group kerja, dan pembulatan dibaca dari katalog dan pengaturan server.
- Sinkronisasi: jumlah perubahan menunggu dan tombol "Sinkronkan sekarang" (kirim antrean lokal).
- Printer: status "Belum terhubung" apa adanya, menunggu T059.
- Belum ada: kelola user, kategori, group kerja, dan ubah pembulatan (butuh endpoint server baru, menunggu keputusan).

## T057 fungsional, T058, T059 (belum diuji di HP)
Status: kode, tes JVM (126 lulus), lint, assembleRelease hijau. Belum ada bukti HP dan printer fisik; jangan dianggap selesai UAT.

- Setting: admin kelola User (tambah, ubah, aktif/nonaktif, reset password), Kategori, Group kerja, Pembulatan. Kasir hanya Pembulatan (baca), Printer, Sinkronisasi. Konflik versi memuat ulang data.
- Closing: draf hitung kas tersimpan lokal, kirim saat closing final online, retry memakai count id sama (tidak dobel), klik ganda dibuang. Pengakuan wajib bila ada tiket FAILED/UNKNOWN.
- Printer ECO80BT: encoder ESC/POS, job tersimpan (JSONL), UNKNOWN tidak pernah auto-reprint, cetak ulang berlabel CETAK ULANG nomor tetap, dialog "Disampaikan manual" (FR74), Setting > Printer jujur soal izin/Bluetooth/paired.
- Belum: kertas 32 kolom belum dicek, codepage non-ASCII, tombol cetak di dialog sukses POS, job store masih file (bukan Room), waktu bayar di struk antrean kosong, daftar pesanan aktif terpisah di closing.

## Performa pindah panel

Ukur: `dumpsys gfxinfo` reset + 12 pindah tab (`input tap`, jeda 1 dtk), SM-A325F.

| | Sebelum | Sesudah |
|---|---|---|
| Frame | 50 | 36 |
| Janky | 74% | 71-75% |
| p50 / p90 / p95 | 105 / 1000 / 1850 ms | 34 / 77 / 81 ms |
| Frame >200 ms | belasan (maks ~2000 ms) | 0 (maks 92-104 ms) |
| Slow UI thread | 29 | 9 |
| Render main thread per pindah | 90-230 ms | ~3-9 ms (panel sudah ada) |

Penyebab: tiap pindah panel dihancurkan lalu dibangun ulang + render penuh (History/Cash 200-230 ms, layout 600-1700 ms), dan refresh/poll merender ulang state identik.
Perbaikan (`ui/MainActivity.kt`): panel dibangun sekali lalu hanya disembunyikan; tampil ulang menampilkan data lama seketika lalu `load()` di belakang; render dilewati bila panel tak tampil atau state tak berubah; POS tidak dirender ulang bila state/status/canOpen sama.
Sisa: janky ~72% (frame 30-40 ms pada panel berat, 60 Hz), pembangunan pertama tiap panel (POS ~800 ms sekali), daftar masih ScrollView penuh. Lanjutan: RecyclerView/render bertahap untuk History/Cash.

## Performa interaksi POS
Diukur di SM-A325F (60Hz), skrip `scenario.py` (tap terskrip, framestats; frame = FrameCompleted-IntendedVsync). Build non-debuggable + `cmd package compile -m speed`.

| Skenario | Sebelum (debug, p50/p90/p99 ms) | Debug→non-debug saja | Sesudah (p50/p90/p99, >50ms, >100ms) |
|---|---|---|---|
| A dialog+opsi+qty | 786/1427/1973 | 265/340/375 | 30/38/38, 0, 0 |
| B tombol + | 800/1427/1900 | 286/380/388 | 28/38/38, 0, 0 |
| C search kopi | 38/593/1101 | 31/233/344 | 28/55/235, 6, 3 |
| D tambah+bayar | 691/1307/1333 | 230/425/538 | 32/100/137, 6, 2 |

Akar: tiap perubahan state merender ulang seluruh PosPanel (measure 150-420ms). Perbaikan: render inkremental per section, cache kartu menu, cache Typeface. Sisa: frame tetap ~30ms (dua vsync) pada A/B, C dan D masih punya frame >100ms (buka/tutup dialog Pembayaran, measure window pertama).

Putaran 3 (build `fast`, frame >16ms per langkah, ms):
| Langkah | Sebelum | Sesudah |
|---|---|---|
| fokus search + keyboard | 228,175,63 | 17-37 (max 42) |
| hide keyboard | 122 | 17-31 |
| tap Bayar (dialog Pembayaran) | 105-161 | 0 frame >16ms pada 2 sesi ukur (keranjang 2 item); sesi lain (keranjang 5x) masih 1 frame ~70-80ms |
| tutup Bayar | 29-93 | 24-35 |
Akar: (1) MainActivity tanpa `windowSoftInputMode` = adjustResize default, memicu relayout penuh shell+grid tiap keyboard; kini `adjustPan` (search tetap terlihat di atas keyboard, dicek screenshot). (2) PayDialog dibangun ~45ms di thread UI saat tap; kini dibangun+diukur di idle handler setelah dialog sebelumnya tertutup (`spare` + `prewarm`). Sisa: frame ~70-80ms sesekali saat buka Bayar (belum ditelusuri).

Putaran 4 (build `fast`, 6 pengulangan fokus search; bukti trace Perfetto + Trace.beginSection sementara, sudah dibuang):
| Langkah | Sebelum | Sesudah |
|---|---|---|
| fokus search + keyboard (adjustResize tetap) | 1 frame 183-263 ms (6/6) | 28-36 ms pada 5/6; 1 frame ~84 ms hanya pada fokus pertama setelah proses start |
| buka Bayar | 1 frame 70-95 ms | belum beres (lihat bawah) |
Akar fokus search (trace): keyboard mengubah tinggi grid, lalu `cardDp` berganti (97 -> 34dp, kartu ringkas) sehingga (a) `cards.clear()` membuang cache kartu dan 5 kartu dibangun ulang, (b) kartu dibungkus row weight bersarang `LinearLayout`, tiap TextView di-measure ~5x per pass (1000+ slice measure, TextView.makeNewLayout/StaticLayout). Perbaikan: cache kartu per varian (`id|textOnly|tall`), `CardGrid` (ViewGroup, sel ukuran EXACTLY) menggantikan row bersarang, set kartu ringkas dibangun+di-measure di idle (`warmCompact`). Sisa ~84 ms pada fokus pertama: measure 64 ms (cache teks dingin), tak ditelusuri lanjut.
Dicoba dan gagal/dibuang: hanya cache varian = fokus 28-30 ms tapi frame pertama tetap ~180 ms; `adjustPan` (grid tertutup keyboard, ditolak aturan); menjadikan tinggi row tetap saja = tidak berubah (measure 350 ms, akar ada di lebar weight).
Buka Bayar: trace (p1) satu frame 97 ms = measure 16 + `relayoutWindow first=true` 19 + measure 14 + layout + draw 5 pada Dialog.show (window add + measure ulang di bawah lebar window); `prewarm` hanya mengukur dengan lebar tetap sehingga measure ulang tak terhindar. Belum diperbaiki (batas waktu); ide: tunda show 1 frame / set ukuran window eksplisit sebelum show.

Putaran 5 (build `fast`, HP landscape 2400x1080; keranjang uji Americano x99 + Roti Bakar x999 + Nasi Goreng x999 = Rp45.738.000, sudah dikosongkan):
| Layar | Sebelum | Sesudah |
|---|---|---|
| Bayar: Total tagihan / Kembalian / footer / chip pecahan | Rp45.738.000 muat 1 baris di HP ini (wrap hanya terlihat pada angka lebih panjang / font besar); Total di keranjang kotak h=149 (blok total tinggi) | semua `maxLines=1` + autosize 60%..100%; keranjang h=63 1 baris; chip tidak wrap |
| Keranjang, kartu menu, Riwayat, Kas, Antrean, Sesi, Opening, Menu editor | `ui.text` boleh wrap | `ui.money` (PosUi): 1 baris, shrink-to-fit sampai 60% ukuran, normal tidak berubah |
| buka Bayar, 8 ulangan, frame terburuk | 79-101 ms (8/8 >50 ms) | 10-22 ms (0 >50 ms, 0 >32 ms) |
Akar Bayar: `PayDialog.prewarm` kini menambah window transparan+tak tersentuh (alpha 0, FLAG_NOT_TOUCHABLE/NOT_FOCUSABLE) sehingga add window + relayout terjadi di idle; `show()` hanya membalik alpha/dim, fokus dilepas 50 ms kemudian (fokus/IME memicu ~40 ms bila langsung). Spare dibuang bila keranjang kosong.

## Putaran 6 (A bug sejajar Pembayaran, B form menu, C audit perf)

### A. Pembayaran tidak sejajar saat Takeaway
- Akar: mode pendek (landscape tinggi <480dp, HP ini) menaruh `total` (baris "Biaya takeaway" + kotak Total) dan tombol dalam satu row, tombol 48dp ber-gravity tengah. Baris biaya hanya ada di Takeaway, jadi tinggi blok naik dan tombol bergeser ke atas (y 837..963 vs total 865..988).
- Perbaikan `PosPanel.cart`: baris biaya/pembulatan selalu di atas (lebar penuh); kotak Total + tombol satu row dengan tinggi sama (match_parent). Mode tinggi: kolom extras / total / tombol.
- Bukti bounds (px) kedua mode setelah perbaikan: Total tagihan x1699, Pembayaran [1994,863][2319,989] identik di Dine in dan Takeaway; hanya baris "Biaya takeaway" ditambah di atas. Screenshot perf6/a_Dinein_after.png, a_Takeaway_after.png, a_take_before.png.

### B. Form Tambah/Edit menu (`MenuEditors.kt`)
- Sebelum: Nama|Harga|Urutan satu baris; Deskripsi dan Kategori+Dikerjakan oleh berdampingan dua kolom (perf6/b_before.png).
- Sesudah: Nama (baris sendiri) -> Harga + Urutan (pasangan pendek) -> Deskripsi (baris sendiri, lebar penuh) -> Kategori (baris sendiri) -> Dikerjakan oleh (baris sendiri) -> Foto menu (label sama gaya) ; jarak antar baris 12dp. Variasi tetap di tab Pilihan, footer tidak diubah (Batal kiri, Simpan kanan di panel samping, sesuai kode lama).
- Mockup `drawMenuEditor`: Kategori dan Dikerjakan oleh sudah baris sendiri (fieldset), deskripsi tidak ada; ikut instruksi user.
- Bukti: perf6/b_new_after.png, b_new_after2.png, b_edit_after*.png; bounds: Deskripsi [245,903][1636,994] lebar penuh, Kategori label y360, Dikerjakan oleh y579, Foto y798, chip 126px (48dp). Edit menu sama.
- Keyboard layar pendek: field Nama/Harga/Deskripsi + Simpan tetap terlihat (perf6/b_short_kb.png, wm size 720x1080 sudah di-reset).

### C. Performa (build fast), hasil jujur
- Dialog Bayar 8x pay.py (framestats, frame terburuk per ulangan): sebelum perubahan sesi ini (build baru, tanpa fix): maks 62-134ms, total >50ms=15. Trace perfetto (perf6/p1..p3): biaya utama `Choreographer#doFrame` 74-86ms di `traversal` -> `relayoutWindow` (system_server, vis=true) saat window dialog pre-add diungkap; alpha 0 -> 1 + FLAG_NOT_TOUCHABLE tetap memicu relayout 70-78ms di sisi system_server/surface (setSurface/allocateBuffers), bukan measure/draw app (measure 10ms, draw 5ms).
- Coba setWindowAnimations(0): 8x maks 36-71ms, total >50ms=9 (membaik, tapi 0 vs sebelumnya tidak dibedakan dengan noise tinggi; HP sangat variatif 20-134ms antar-batch). Dibatalkan/dikembalikan karena tidak terbukti konsisten dan pengujian ulang tidak dilakukan >=2 batch; tidak ada perubahan di kode.
- Klaim lama 10-22ms SALAH; angka nyata 40-130ms pada pembukaan pertama, akar = relayoutWindow window dialog (di luar kontrol layout app). Belum teratasi.
- Tab, cold (proses baru, 1x): Antrean 291ms, Menu 186, Kas 469, Riwayat 785, Setting 84 (frame terburuk). Warm 6x (maks per tab): Antrean 50.6, Menu 48.2, Kas 58.6, Riwayat 64.7, Setting 40.9; >100ms warm = 0.
- Cold start `am start -W` 5x (TotalTime ms): 591, 634, 607, 692, 586 (rata 622).
- Belum dikerjakan: fling Riwayat/Menu via gfxinfo, dialog item banyak opsi, perbaikan tab cold (panel dibangun pertama kali di main thread: Riwayat 785ms, Kas 469ms; kandidat: prebuild panel lewat idle handler).

### Gate
- `:app:testDebugUnitTest :app:lintDebug`: rc=0. Build fast terpasang. Keranjang kosong, sesi Menerima pesanan.

## Poles dan foto menu

Sesi ini (HP RR8RC0EWJ4R, build fast, jujur):

| Item | Status | Bukti |
|---|---|---|
| Foto kartu POS | Selesai: media 4:3 (cap 168dp, mockup `.kc-art`), CENTER_CROP, nama+harga di scrim bawah foto, ikon hanya tanpa foto/gagal muat. Layar 1080px: 2 baris penuh, kartu 254px tinggi x 409px lebar | polish2/pos_photo3.png |
| Foto di thumbnail Kelola menu, preview editor | Terverifikasi (foto uji landscape tidak gepeng) | polish2/editor_photo.png, menu_photo_card.png |
| Foto di dialog item, keranjang, Antrean/Riwayat | Tidak dikerjakan | - |
| Cache bitmap | Tetap LruCache, plafon dinaikkan-turun ke 16 MB, decode di thread pool, token request di tag | ImageSizing.kt |
| Tes JVM | `ImageSizingTest.cardHeightIsFourThreeWhenRoomAndTwoRowsWhenNot` | gate |
| Form menu: Kategori + Dikerjakan oleh | Selesai: satu baris, terlihat tanpa scroll (y 845-971 dari area 246-994) | polish2/editor2.png |
| Tab pertama lambat (warm-up IdleHandler) | Dicoba, TIDAK berhasil (Riwayat tetap ~730-820ms), dibatalkan, MainActivity dikembalikan | polish2/cold_*.json |
| Ubah (warna) | Sesuai mockup (#E6F1FF/#2468B5, piksel 230,241,255) | menu_cards.png |
| Rupiah panjang, empty/loading, auto-refresh Antrean, spasi takeaway, Bayar | Tidak dikerjakan | - |

Perf scenario (frame ms):

| Skenario | Sebelum p90 / max / >100 | Sesudah p90 / max / >100 |
|---|---|---|
| A | 36.8 / 36.8 / 0 | 38.8 / 38.8 / 0 |
| B | 37.3 / 37.3 / 0 | 36.9 / 36.9 / 0 |
| C (search) | 44.9 / 97.4 / 0 | 45.0 / 110.9 / 1 (run ulang 3x: p90 36.8-39.4, max 44.9-76.6, >100: 0) |
| D (Bayar) | 123 / 147.7 / 6 | 128 / 142.8 / 6 (tidak disentuh) |

### Kartu menu foto-first dan tab pertama (putaran 3)

- Kartu POS: foto CENTER_CROP di atas (sudut 12dp, tanpa teks/scrim di foto), blok nama + harga satu baris di bawah (`ImageSizing.TEXT_DP` = 38dp), tombol + 36dp visual di area tap 48dp, badge Habis hanya bila habis, satu placeholder netral (ikon utensils di blok soft). Beda dari mockup `.kc-art`: tanpa overlay teks, tanpa warna per kategori.
- Kelola menu, dialog item, keranjang: placeholder sama; label "Foto menu" di detail dibuang; dialog item tanpa foto tidak punya blok kosong; keranjang punya thumbnail 48dp hanya bila ada foto.
- Foto uji landscape/portrait/square: lingkaran tetap bulat (center-crop, tidak gepeng). Menu uji dinonaktifkan lagi lewat UI.
- Pos scenario A/B/C (build fast, 3 run): p90 A 34.7-37.6, B 33.0-36.3, C 36.9-41.6 ms; frame >100ms: satu outlier A 104.6 (run 2), run lain 0.
- Tab pertama setelah proses baru (frame max ms, sebelum -> sesudah, 3 run): Riwayat 622 -> 253-273; Kas 389 -> 237-274; Antrean 290 -> 218-314; Menu 244 -> 191-208. Belum semua <100ms.
- Akar: Riwayat membangun 20 baris (kini 8 awal + Muat lagi), Kas 25 baris (kini 10). Antrean dan Menu belum diprofil.

### Poles putaran 4 (HP RR8RC0EWJ4R, build fast; bukti: scratch/polish4/)

| Item | Status | Bukti / angka |
|---|---|---|
| 1 Tombol + kartu | Sebagian | + diberi ring putih 2dp + elevation 2dp; kartu Habis kini punya border `pos_card_line` sama dengan kartu aktif; tap 126px (48dp) tetap (bounds 581,497-707,623). Tidak ada foto di data dev, jadi keterbacaan di foto warna-warni TIDAK terbukti; hanya placeholder (pos1.png, final_pos.png) |
| 2 Tab pertama <100ms | TIDAK tercapai | coldtabs 6x frame max (ms): Antrean 258-363, Menu 170-209, Kas 168-248, Riwayat 243-262 (f1..f6.json). Profil Trace sementara (dibuang): Antrean render pertama board 25ms (5 baris) + detail 40ms + dock 15ms + ctor 2ms; Menu build 10ms + grid 25-32ms. Total kerja build View ~80ms (Antrean) / ~40ms (Menu), sisanya inflate+measure/layout+draw pertama dan JIT/class load. Autosize `money` diganti `FitText` (satu measureText) tanpa hasil terukur. Akar tersisa: detail 40ms (banyak TextView+LayerDrawable per grup), dock 15ms, StaticLayout pertama kali per font; belum diperbaiki |
| 3 Empty/loading | Sebagian | Empty state sudah ada di Menu, Riwayat, Antrean, Kas. Loading: skeleton statis (`PosUi.skeleton`) sebelum data pertama di Menu, Riwayat, Antrean, Kas. Tampilan skeleton tidak sempat difoto (fetch lokal terlalu cepat); hanya build/lint |
| 4 Rupiah panjang | Terverifikasi di HP | Uji sementara lewat pengali nilai di `ui.rupiah` (dikembalikan, 0 sisa; DB dev tidak diubah). Satu baris tak terpotong: Riwayat Rp118.800.000 (long_h.png), Kas Rp22.728.600.000 (long_k.png), detail transaksi Rp97.200.000 (long_h2.png), kartu POS Rp151.200.000, Biaya takeaway/Total Rp10.800.000 (take.png). Antrean tak punya jumlah di layar; hero verifikasi dan baris Kas direkap kini pakai `ui.money`. Detail sesi dan struk pratinjau tidak diuji di HP |
| 5 Spasi takeaway | Selesai (angka) | Jarak Biaya takeaway -> Total 8dp -> 6dp; bounds Biaya y817-848, Total y886 (take.png). Tidak ada ukuran di mockup untuk baris ini |
| 6 Auto-refresh Antrean | Sebagian | POLL_MS 5s terbukti jalan di log server (GET /staff/orders tiap 5s). Pesanan reserve P-00021 dibuat lewat customer API (reserve, awaiting_kitchen) tapi tidak masuk dock Antrean karena dock memuat status awaiting_verification/reserve_paid saja; klaim bayar ditolak 409 (status awaiting_kitchen perlu `reserve.confirm` staf). Tampil-otomatis TIDAK terbukti; pesanan P-00021 tersisa di DB dev (tidak bisa dihapus lewat jalur sah) |
| 7 Tes JVM | Selesai | `ImageSizingTest.fitSizeShrinksLongMoneyButNotBelowSixtyPercent` (logika `ImageSizing.fitSize`) |

Gate: `:app:testDebugUnitTest :app:lintDebug :app:assembleRelease` rc=0 (setelah semua perubahan; instrumen dibuang). Keranjang kosong, mode Dine in, sesi Menerima pesanan.

### Fungsional putaran 4 (HP RR8RC0EWJ4R, build fast; bukti: scratch/func2/, scratch/func3/)

| Item | Status | Bukti / angka |
|---|---|---|
| 1 Reserve konfirmasi dapur | Terverifikasi di HP | P-00022 (2 item) dikonfirmasi dengan Roti Bakar "Tidak tersedia": DB `awaiting_kitchen` -> `awaiting_payment`, total 44.000 -> 28.000, version 1 -> 2 (poll pertama 0,1 dtk). Kartu hilang dari kolom Reserve di UI (k5.png: tersisa P-00023, P-00024). P-00023 semua tidak tersedia -> `cancelled`, total 0. P-00025 (1 item) konfirmasi -> `awaiting_payment`; klaim bayar via customer API -> `awaiting_verification`; kartu "Periksa pembayaran" membuka dialog QRIS; catat penerimaan 28.000 -> `reserve_paid`/`verified` (v7). Perbaikan: kartu `awaiting_verification` dulu salah berlabel "Menunggu pembayaran" dan membuka dialog reserve; kini label "Periksa pembayaran" + dialog verifikasi. Tes JVM `Func5Test`: sukses (versi+unavailable terkirim, muat ulang), semua tidak tersedia, 409 muat ulang + pesan, offline pesan tetap di dialog. Bug kedua: refresh manual menimpa toast aksi dengan "Tampilan diperbarui." (diperbaiki, tes) |
| 2 Daftar reserve lunas FR25 | Terverifikasi di HP | Dialog "Reserve lunas" dari "Reserve · lihat lunas": baris P-00025 "Lunas · Rp28.000" + Lepas (l1.png), cari `00025`/`P-00025` -> 1 hasil (l12), cari `zzz` -> "Tidak ada hasil" di tengah kotak (l11: kotak y514-766, isi 551-729, footer 809-935). Dulu kotak hasil kosong dan terpotong (isi tertinggal di bawah lipatan); akar: `host.addView` tanpa LayoutParams wrap + minHeight 120dp. Jarak input-Cari 8dp. Lunas dibuat lewat alur sah (konfirmasi -> klaim -> verifikasi di HP, bukan QRIS nyata). Aksi Lepas tidak dijalankan (pesanan dev dibiarkan reserve_paid). Muat lebih banyak (keyset) hanya tes JVM, 1 baris di dev |
| 3 Karantina admin FR96 | Terverifikasi di HP (admin); kasir hanya kode | Data nyata: jam HP dimajukan 15 menit sementara (auto_time dimatikan lalu dipulihkan, selisih HP-Mac 0 dtk kemudian), catatan kertas PAPF3A lewat UI Sinkronisasi -> server `sync_quarantine` (CLOCK_AHEAD); dialog menampilkan "Catatan darurat · PAPF3A", "Jam perangkat lebih cepat dari server"; Periksa -> detail; catatan "salah_jam" + Tolak -> DB `rejected|salah_jam`, toast "Ditolak dan dicatat.", empty state "Tidak ada yang perlu diperiksa" di tengah (q4.png: kotak 395-667, footer 747-873, tidak terpotong). Setujui tidak diuji di HP. Chip kasir: kode `renderReview` menyembunyikan chip bila peran bukan ADMIN; akun `cashier` ada di dev tapi sandi tidak boleh diketik, tes JVM chip tidak ada (Activity) -> TIDAK terbukti. Sisa dev: badge "Perlu admin" di Sinkronisasi masih menghitung 1-2 (hitungan outbox lokal, tidak ikut keputusan admin) |
| 4 Nomor kertas unik | Terverifikasi di HP + JVM | Logika dipindah ke `PaperRules.duplicate` (tes `paperDuplicateRules`: server used -> blokir, antrean lokal -> blokir, offline -> lanjut, ulang note sama -> lolos). HP: PAPF3B disimpan (DB `emergency_notes`=PAPF3B), simpan ulang PAPF3B -> merah "Nomor kertas sudah dicatat." dialog tetap terbuka, notes tetap 1 (d1.png). Residu dev: emergency_notes PAPF3B, sync_quarantine PAPF3A rejected |
| 5 Banner offline | Terverifikasi di HP (putaran lalu) | offline.png/online.png |
| 6 PosToast | Terverifikasi di HP | Pindah ke atas-tengah (`Gravity.TOP`, margin 12dp). Toast "Ditolak dan dicatat." tampil di y94-194 tidak menutup paging kiri-bawah; catatan: toast terpotong sisi bawahnya bila dialog terbuka (z-order dialog di atas jendela), tetap terbaca |
| 7 EmergencyNoteActivity | Tidak dibuat | Activity sudah ada; docs tidak mengharuskan layar baru |

Gate `:app:testDebugUnitTest :app:lintDebug :app:assembleRelease` rc=0. Keranjang kosong, mode Dine in, sesi Menerima pesanan (tidak diubah).

## Fase final1 (jujur)
Terbukti di HP (final1/c1,c2,c4,c6,o2 .png + bounds): (2) label jam bar chart Kas; (3) placeholder kontras #5A6C4E; (4) Periksa catatan nonaktif saat nominal 0, aktif setelah 5.000; (5) Batal kiri, tombol 126px; (6) judul tetap terlihat ringkas dengan keyboard; (1) footer Ringkasan selalu terlihat (Tutup 126px).
Kode + gate hijau (`testDebugUnitTest lintDebug assembleRelease` rc=0), belum dibuktikan di HP: (7) reveal field error (MenuEditors/CashPanel), (8) editor grup satu field per baris + Simpan live, (12) badge Perlu admin turun setelah resolve/reconcile (SyncEngine.settleQuarantine, state "resolved").
Tidak dikerjakan: (9) rupiah panjang, (10) foto tombol +, (11) skeleton, (13) tes JVM baru (tidak ada tes baru ditambah), performa (a)-(e),(g) tidak diukur.
(f) R8: assembleRelease sukses, APK unsigned (app-release-unsigned.apk); tidak dipasang: tanda tangan beda dengan build terpasang, install -r butuh uninstall (dilarang). Smoke R8 belum jalan.

## Putaran profil (final3)
- Tidak ada angka baru: HP jatuh ke LoginActivity saat profil (token ditolak/sesi hilang; bukan oleh agen ini), login tak boleh diketik agen. Item A/B (HP) tidak dikerjakan; angka sebelum tetap dari final2/REPORT.md.
- simpleperf di HP ini (profileable shell): cpu-clock/cpu-cycles hanya 1-35 sampel (paranoid -1 tapi event ditolak per-thread, `-p` Permission denied), tidak cukup untuk profil. `am profile` (ART sampling) hanya menangkap dispatch input; render lewat RenderThread/measure tidak terlihat. Akar 191ms measure belum teridentifikasi.
- `<profileable>` sementara sudah dibuang (src/fast/AndroidManifest.xml bersih).
- Tes baru: `domain/RemainingLogicTest` (validasi grup/opsi, total rekap kas, JSON rusak). Gate testDebugUnitTest+lintDebug+assembleRelease rc=0.

## Putaran HP: notifikasi + integrasi nyata (perfetto, 2026-11-14)
Bukti: ~/.hermes/cache/scratch/hp1/, perf6/. Build fast, server dev 8081, sesi login bertahan.
- OrderWatchService jalan, POST_NOTIFICATIONS granted. Channel `new_orders` IMPORTANCE_HIGH, suara default notifikasi, getar 0/300/150/300 (dumpsys).
- Dine-in (P-00027, meja 1): notifikasi "Pesanan baru dari meja" / "P-00027 · 1" muncul <=1-2 dtk (foreground dan background). Klaim bayar: "Pembayaran menunggu verifikasi" 1,5 dtk setelah klaim (app di home). Ketuk notifikasi pesanan -> Antrean (foreground dan background, terbukti ulang); ketuk klaim -> QrisVerificationActivity daftar. Verifikasi di HP -> web GET order: queued, verified, queue_number 11, paid 18000 (n5_verified.png).
- Takeaway (P-00028): kartu kasir Subtotal 18.000 + takeaway 2.000 = 20.000 = API (takeaway_fee_rp 2000, total_due_rp 20000). Kartu muncul di dock ~5 dtk (poll 5 dtk).
- Reserve (P-00029): awaiting_kitchen tampil di dock "Reserve" dan memicu notifikasi "Pesanan baru dari meja" (source=table). Reserve selalu source=table di dev.
- Offline: `adb reverse --remove` -> banner "Offline..." muncul 60,6 dtk (timeout request); pulih 2,5 dtk setelah reverse dipulihkan. Percobaan kedua tak memunculkan banner dalam 73 dtk (tak ada request jalan saat idle; banner digerakkan request nyata). Bukan bug kode, tapi deteksi lambat.
- Bug notifikasi: tidak ada yang bisa direproduksi. Dugaan awal "ketuk notifikasi tak ke Antrean" ternyata artefak harness (ketuk notifikasi sebelum kartu muncul / uiautomator); log sementara DBGNI membuktikan extra=QUEUE diterima onNewIntent dan Antrean terbuka (dibuang).
- Karantina: tidak diuji (tak ada entri; token staf 401 untuk skrip luar, dialog 'Perlu diperiksa' = "Tidak ada yang perlu diperiksa"). BELUM selesai.
- Performa (perfetto, view/gfx/input/wm/am): Bayar framestats 8x sebelum: max 33-73ms, >50ms total 10. Trace: doFrame 44ms = relayoutWindow 21ms (system_server) + measure 15ms. Percobaan: satu update attributes (alpha+dim+flags) -> 8x max 39-91ms, >50ms total 8, relayoutWindow 28ms: tak membaik, DIREVERT. Antrean cold: am start -W 425-550ms; tab pertama doFrame ~190-210ms = measure 193ms (board build 24 + measure 26, detail build 37, dock build 18, TMP). Percobaan pre-measure host di luar frame: tak membaik, DIREVERT. Target Bayar p99<=50 dan tab pertama <100ms: TIDAK tercapai. Tidak ada perubahan kode produksi. Instrumen Trace dibuang.
- Gate: testDebugUnitTest + lintDebug + assembleRelease rc=0.
- Part 3 (auto-scroll error, editor grup, foto +, rupiah panjang): tidak dikerjakan (waktu).

## Staged panel build (frame split), cold first open per tab, coldtabs.py 6x (max frame ms, frames>100ms)

| Tab | Before (cold_before.txt) | After (split1/cold_after.txt) | Kept |
|---|---|---|---|
| Antrean | max 301-394, 1-2 frames >100 | max 109-208, 1-4 frames >100 (12 frames) | yes: skeleton, board, dock, detail, rows by 3, one per frame |
| Menu | max 170-222 | no gain (209-249) | reverted |
| Kas | max 193-262 | no gain (staged ledger frames 100-210 each) | reverted |
| Riwayat | max 227-256 | no gain (single row costs ~130-250) | reverted |

- Target <100ms per frame NOT met. Remaining root: cold TextView/measure inside one doFrame (Antrean detail group 100ms, dock 70-110ms), not splittable below one widget tree.
- Antrean full content ~550ms after tap (target <=400 not met); first frame skeleton ~45ms.
- Helper: ui/Staged.kt + StagedTest.kt (order, cancel, rerun). Pay dialog, HP evidence extras, SyncEngine/executor tests: not done.

## Opsi 1: kurangi biaya measure (opt1, bukti: ~/.hermes/cache/scratch/opt1/)

Kode: `PosViews.FitText` (ukur di `TextPaint` cadangan, `setTextSize` hanya bila berubah; dulu 2x setTextSize tiap measure), `QueuePanel.pill` tanpa ikon (1 TextView, bukan row+TextView; dipakai tiap baris Antrean). Tampilan sama (padding/warna/radius identik).

| Ukuran | Sebelum (cold_before.txt, 3x) | Sesudah (cold_after1.txt, 3x) |
|---|---|---|
| Antrean max frame ms | 187, 236, 90 | 89, 100, 137 |
| Menu | 177, 93, 90 | 108, 165, 204 |
| Kas | 283, 150, 151 | 158, 156, 18 |
| Riwayat | 275, 193, 250 | 237, 218, 264 |
| am start -W TotalTime | - | 429-530 |

- Noise antar-run besar (n=3, bukan 6); tidak ada perbedaan yang terbukti selain Antrean (mungkin membaik) dan Kas. Menu/Riwayat tidak membaik. Target <100ms per frame tidak tercapai (Riwayat/Kas/Menu 150-260).
- Bayar 8x (pay_after.txt): hanya 2 dari 8 tap menghasilkan frame terukur (58ms, 52ms); harness tap tidak andal (keranjang/posisi). p99<=50 TIDAK terbukti. Tidak ada perubahan di dialog Bayar.
- Tidak dikerjakan: perfetto/Trace per panel, flatten Riwayat/Kas/Menu, elevation/outline clip (a-e selain di atas), scenario A-D, perbandingan screenshot, am start sebelum. am start -W 5x hanya sesudah.
- Gate `testDebugUnitTest lintDebug assembleRelease` rc=0. POS tampil, keranjang kosong.

## Func6 (agen fungsional)
- Item 1 sebagian: `WorkQueueController.focus(id)` (Controllers.kt) buka popup verifikasi pesanan terkait; tes JVM QueueFocusTest hijau. Tap notifikasi di HP belum terbaca bersih.
- Item 2 sebagian: NetworkStatus offline setelah 2 gagal beruntun, read timeout 4 dtk, `Connection: close` untuk GET cepat; tes JVM NetworkStatusTest. Ukuran detik di HP belum tercatat.
- Item 3 sebagian: karantina dibuat lewat app (jam HP +10 mnt, auto_time dipulihkan=1). DB sync_quarantine: cash.record_movement approved + rejected. Layar Sinkronisasi: 1 Perlu admin. Badge belum dibandingkan sebelum/sesudah.
- Item 4: MenuEditors Simpan kini tetap bisa diketuk saat form tak valid, tampil pesan wajib + scroll ke field. Belum terbukti di HP (uji pertama menyimpan nama "5", sudah dikembalikan "Es Kopi Susu").
- Item 5, 6: tidak dikerjakan. Item 7: RupiahFitTest (JVM). Item 8: ExecutorSaturationTest, NetworkStatusTest, QueueFocusTest. SyncEngine offline dan skip-render belum.
- Item 9: tidak dicek.
- Gate: testDebugUnitTest + lintDebug + assembleRelease rc=0.

## Putaran harness
Harness: `~/.hermes/cache/scratch/hv2.py` (dump retry 4x + fallback `/dev/tty`, wake, foreground check, tap by node center, wait_for, shot). 10 dump berturut-turut: 0 kosong. Bukti: `~/.hermes/cache/scratch/proof1/`.

| # | Item | Hasil | Bukti |
|---|---|---|---|
| 1 | Tap notifikasi "Pembayaran menunggu verifikasi" | Terverifikasi: popup "QRIS · Meja 1", P-00037, Rp18.000 terbuka (app background) | 1_shade.png, 1_after_tap.png |
| 2 | Banner offline (poll 1 dtk, 3x) | Terverifikasi: muncul 3.9 / 6.4 / 6.1 dtk, hilang 3.3 / 3.2 / 3.0 dtk (target <=12) | off.py, 2_offline.png, 2_online.png |
| 3 | Karantina | Sebagian: entri baru ujikarantina3 (jam HP +10 mnt, auto_time dipulihkan=1, jam benar). Layar Sinkronisasi 1 -> 2 Perlu admin; Setujui -> dialog kosong, DB status approved. Badge layar Sinkronisasi tetap 1 (bukan 2): baris `emergency.match_note` kertas sengaja tetap CONFLICT sampai dicocokkan (SyncEntities.conflictCount). Angka 2 -> 1 = turun benar | 3_before.png, 3_after.png, 3_dialog.png, 3_after_approve.png |
| 4 | Auto-scroll/error field Nama (landscape + keyboard) | Bug ditemukan: panel samping (pesan error) disembunyikan saat keyboard; tidak ada pesan. Perbaikan: `nameErr`/`priceErr` di bawah field di MenuEditors.kt. Terverifikasi: "Nama menu wajib diisi." [245,366,1636,397] tepat di bawah field, di atas keyboard. Nama dikembalikan "Es Kopi Susu" (DB: latte|Es Kopi Susu) | 4_keyboard.png, 4_error.png |
| 5 | Editor grup, satu field per baris, Simpan nonaktif/aktif | Terverifikasi: Nama grup, checkbox, Minimal tiap baris sendiri; Simpan grup redup saat nama kosong, penuh saat terisi. Tidak disimpan | 5_group_empty.png, 5_group_valid.png |
| 6 | Foto di tombol + | Terverifikasi: UjiAudit01 (foto sudah ada di DB) diaktifkan lewat UI, kartu POS tampil foto + tombol + bulat ber-ring; dinonaktifkan lagi (DB active=f). Picker foto tidak diuji | 6_pos.png |
| 7 | Rupiah panjang Detail sesi/Struk | Tidak diuji di HP putaran ini (data dev terbesar Rp4.209.000, tidak cukup panjang). JVM RupiahFitTest ada | - |

### Performa (hv2/scenario, noise tinggi)
| Ukuran | Sebelum | Sesudah |
|---|---|---|
| coldtabs 6x, max frame ms median/max: Antrean | 194 / 209 | 181 / 207 |
| Menu | 208 / 243 | 191 / 236 |
| Kas | 264 / 294 | 246 / 308 |
| Riwayat | 255 / 321 | 237 / 278 |
| Setting | 68 / 79 | 81 / 85 |
| am start -W TotalTime 5x | 443-519 ms | - |
| Bayar 8x (pay2.py, 8/8 terukur) | max 33-38 ms, 0 frame >50, p99 <=38 | - |
| scenario A-D 3x, p99 ms | A 41/44/102, B 44/38/38, C 97/61/40, D 131/144/119 | - |

- Bayar p99 <=50: tercapai (8/8 frame terukur). Frame tab pertama <100 ms: TIDAK tercapai (Antrean/Menu/Kas/Riwayat 180-310 ms).
- Dicoba: ratakan baris Riwayat/Kas (garis bawah digambar di background, hapus 1 View per baris). Tidak ada perbaikan terukur di Kas/Riwayat (selisih dalam noise), screenshot sama kecuali status bar. DIREVERT. Tidak dicoba: setSingleLine+tinggi tetap, matikan elevation/outline, perfetto/Trace.
- Perubahan bertahan: hanya MenuEditors.kt (item 4).

### Tes JVM
- `OfflineQueueTest`: antre offline tanpa push, online push sekali menguras antrean; state yang sama tidak di-emit ulang (skip render). SyncEngine/Room asli butuh instrumented test (dilarang).

### FR121 / T094 (docs/tech-spec.md:685, tasks.md:567; Obsidian "Functional Requirement.md" tidak memuat FR121, hanya ada di "Tambahan Functional Requirement — Ketahanan operasional.md")
- Terpenuhi: notifikasi order meja baru + klaim bayar, dedup per (order, jenis), channel new_orders, ketuk membuka verifikasi pesanan itu (HP terverifikasi), tombol Matikan + catatan batas tanpa push di Setting.
- Belum/perlu keputusan: order `reserve` status `awaiting_kitchen`/`reserve_paid` tetap ber-notifikasi TABLE_ORDER hanya bila source=table; ketuk notifikasi pesanan meja biasa (bukan klaim) tujuan belum ke Antrean-detail pesanan itu (hanya tab Antrean). Izin POST_NOTIFICATIONS ditolak tidak diuji di HP.

Gate: `testDebugUnitTest lintDebug assembleRelease` rc=0 (BUILD SUCCESSFUL).

## Putaran notifikasi (2026-11-14)
Bukti: ~/.hermes/cache/scratch/proof2/ (shade + hasil ketuk), build fast, server dev 8081.

| Item | Status | Bukti |
|---|---|---|
| A. Ketuk "Pesanan baru dari meja" membuka pesanan terkait | Terverifikasi: P-00040 (meja 1, klaim bayar) di background -> ketuk -> dialog "QRIS · Meja 1" P-00040. Ringkasan >3 pending tetap hanya tab Antrean (tanpa EXTRA_ORDER). Pesanan meja belum dibayar (P-00038, awaiting_payment) tidak punya kartu/dialog di Antrean: focus tidak membuka apa pun selain tab Antrean | table_tap.png |
| B. Reserve menunggu dapur | Terverifikasi: `OrderAlertKind.KITCHEN_RESERVE`, aturan di OrderAlertRules (service_type=reserve, source=table karena tanpa customerLabel; hanya awaiting_kitchen; klaim reserve tetap PAYMENT_CLAIM). Notif "Reserve menunggu dapur" / P-00039, satu per order, dedup ledger. Ketuk -> dialog "Konfirmasi dapur · P-00039" (Controllers.applyFocus -> openReserve). Tes JVM `reserveAwaitingKitchenAlertsOnceAsKitchen` | reserve_shade.png, reserve_tap.png |
| C. setSingleLine/oneLine pada baris Riwayat/Kas | DIREVERT, memburuk. Piksel identik (diff hanya status bar). coldtabs 6x max frame ms median/max sebelum -> sesudah: Antrean 183/199 -> 186/209, Menu 188/209 -> 196/221, Kas 200/295 -> 271/284, Riwayat 244/255 -> 323/368. Elevation/outline clip tidak dicoba (clip diperlukan untuk sudut bulat; mematikannya mengubah tampilan) | Riwayat_before/after.png |
| Bayar 8x (pay.py, build notifikasi) | max ms: 50.2, 36.5, 27.9, 33.9, 28.5, 31.4, 35.2, 36.0 (median 34.5, max 50.2); >50ms total 1 | - |

Gate: `testDebugUnitTest lintDebug assembleRelease` rc=0. Tab pertama <100ms tetap tidak tercapai.

## T060 (2026-11-14): Activity operasional lama dihapus
Bukti: ~/.hermes/cache/scratch/proof3/ (shade, popup, form, dock, daftar terlambat).

- `QrisVerificationActivity` (269 baris), entri manifest, `QrisController`/`QrisState`, `PaymentRepository.refunds/completeRefund/addCorrection/linkDoublePayment` + impl/remote/fake tes, layout mati `activity_work_queue`/`activity_emergency_note` dihapus. Satu jalur verifikasi: popup di shell (QueuePanel).
- Paritas fitur: verifikasi, "Tidak ditemukan" (simpan/batal dengan alasan), parsial, nomor antrean (kartu antrean + pesan) sudah ada di shell. "Terima pembayaran terlambat" DIPINDAH ke shell (tombol "Pembayaran terlambat" di dock Antrean -> daftar expired/batal-tak-ditemukan -> dialog referensi+nominal; seluruh uang jadi refund menunggu, selesai lewat Riwayat). Refund selesai & catat masalah sudah ada di Riwayat.
- Tidak dipindah (keputusan user opsi 1, tidak ada padanan di mockup/server shell): "Pembayaran ganda" (link-double-payment), "Koreksi admin" (corrections), catatan masalah sementara lokal. Endpoint server tetap; UI belum ada. Foto/bukti tidak ada di Activity lama (brief: tidak menyimpan foto bukti).
- Notifikasi: PendingIntent sudah MainActivity + extra QUEUE + order id (T lalu); tidak ada pemanggil Activity lama tersisa (grep bersih).
- LoginActivity DIPERTAHANKAN: layar kunci sebelum shell.
- Tes: `QueueLateTest` (daftar expired/not_found; validasi + 1 panggilan latePayment).
- HP: P-00041 dine-in+klaim, app background, ketuk notifikasi -> popup "QRIS · Meja 1" P-00041, referensi+Rp18000+centang -> API queued/verified (antrean 12). P-00042: ketuk notifikasi -> "Tidak ditemukan" -> catatan -> "Simpan untuk diperiksa lagi" -> API awaiting_verification/not_found; dock Antrean tampil "Meja 1, Uang belum ditemukan". `dumpsys` hanya MainActivity.
Gate: `testDebugUnitTest lintDebug assembleRelease` rc=0 (BUILD SUCCESSFUL). Lint UnusedResources 50 warning sisa (warisan, di luar T060).

## Aksi ganda dan koreksi (2026-11-14)
Bukti: ~/.hermes/cache/scratch/proof4/ (d*.png, c*.png, before/after_*.txt). Pesanan uji P-00043 (dine-in, Rp18.000).

- Jalur tunggal di Riwayat > Detail transaksi, bagian "Tindak lanjut": daftar refund (ganda/koreksi/terlambat/selisih) + koreksi, dibaca ulang dari `GET /orders/{id}/refunds` dan `GET /orders/{id}/corrections`.
- "Pembayaran ganda" (semua peran): dialog referensi + nominal -> `POST /orders/{id}/link-double-payment`; server mencatat pembayaran kedua + refund `pending_return` penuh. Selesai lewat "Catat pengembalian" yang sudah ada.
- "Koreksi admin": tombol hanya tampil untuk admin; controller menolak non-admin; server tetap 403. Alasan wajib; jenis Catatan / Ganti setara / lebih murah / lebih mahal; nominal wajib (>0) hanya untuk murah/mahal, selain itu 0. -> `POST /orders/{id}/corrections`.
- Kode dipulihkan hanya: `StaffRemoteDataSource.linkDoublePayment/addCorrection/corrections`, `CorrectionParser`, `OrderCorrection`, `HistoryRepository.corrections/linkDoublePayment/addCorrection`, `HistoryController.linkDouble/correct`. Tanpa Activity/QrisController.
- Tes: `HistoryControllerTest` (+2: validasi ganda + baca ulang; koreksi admin-only, alasan, nominal).
- HP: P-00043 dibuat + klaim, diverifikasi di popup Antrean (QRIS P4REF1, Rp18000) -> queued/verified paid 18000. Pembayaran ganda DBL-P4-1 Rp18000 -> payments 1->2 baris, refunds +1 (18000 "pembayaran ganda" pending_return), order tetap queued/verified/total 18000/paid 18000/version 3 (identik sebelum-sesudah), pembayaran asal P4REF1 utuh. Koreksi admin catatan "Salah input struk" -> order_corrections +1 (note, 0), order/pembayaran/refund tidak berubah. Detail menampilkan "Refund Rp18.000 · menunggu · pembayaran ganda" dan "Koreksi catatan · Salah input struk" setelah baca ulang.
- Bounds (uiautomator): Pembayaran ganda 299x126, Koreksi admin 241x126, Batal 135x126, Catat pembayaran ganda 370x126, Simpan koreksi 254x126, pilihan jenis 609x126 (tinggi >=48dp, 126px = 60dp pada d420). Footer rata kanan: Batal kiri, utama kanan.
- Keyboard: footer pinned membuat input terjepit (terlihat terpotong) -> footer dipindah ke dalam badan yang bisa di-scroll (seperti dialog refund). Sesudah perbaikan: judul + input terisi terlihat di atas keyboard (d4); dialog koreksi dengan alasan 3 baris: teks terpasang tapi bounds hanya 171px dan judul tampak; vision tak memastikan penuh.
- Acceptance 4 (lebih/ganda/terlambat -> record tindak lanjut/refund terbaca): terpenuhi untuk ganda (refund terbaca di detail); lebih/terlambat memakai jalur yang sudah ada (refund di Riwayat). Acceptance 5 (koreksi admin = record baru, asal utuh, kasir tak bisa): terpenuhi di admin; sisi kasir TIDAK diuji di HP (hanya JVM + server 403 test; tidak login kasir).
- Batas: tidak ada kasir uji login di HP; koreksi "lebih murah/mahal" tidak dijalankan di HP (hanya JVM).
Gate: `testDebugUnitTest lintDebug assembleRelease` BUILD SUCCESSFUL.


## Redesign A (14 Nov 2026)
Bukti: screenshot di `~/.hermes/cache/scratch/redesignA/` (di luar repo). HP RR8RC0EWJ4R, 1080x2400 d420 landscape. wm size lain (800x1280) TIDAK diuji.
- 1/7/10 Kartu menu: hanya foto, nama, harga + tombol + (hit area 48dp). Foto rasio 4:3 (maks 168dp), padding kartu 6dp, CENTER_CROP. Tanpa foto: blok soft dengan huruf awal nama, tanpa ikon. Detail (deskripsi, opsi, catatan) di popup item saat kartu diketuk. Ikon dekoratif dihapus: kartu, segmen Dine in/Takeaway, banner sesi, empty state, tile foto keranjang. Saat keyboard menyisakan grid <130dp: kartu satu baris (nama + harga). Bukti: `10-pos-after.png`, `11-item-after.png`. Catatan: ikon navigasi samping dan header riwayat/menu lain TIDAK diubah.
- 2/6 Keyboard: satu mekanisme di `PosUi.dialog`: (a) badan scroll + `requestRectangleOnScreen` untuk field fokus tiap resize, (b) header dilepas bila ruang <min body, (c) baris aksi bertanda `ui.pin(...)` diangkat ke footer. Bukti bounds (keyboard terbuka, mInputShown=true): catatan menu `12-item-kb-after.png` (teks terlihat, tombol Tambah terlihat); no meja popup Bayar `14-pay-kb-after.png` field [399,102,2080,200] footer terlihat; pencarian `15-search-kb.png` field [409,215,1422,341]; Pembayaran ganda `20-ganda-kb.png` field [620,122,1859,247] footer [269,395], keyboard mulai y~462; Koreksi admin `23-koreksi-kb.png` field [620,76,1859,247] footer [269,395]. Dialog lain (Kategori dll.) memakai badan scroll yang sama, kategori diuji `36`/`37`; dialog lain TIDAK diuji satu per satu dengan keyboard.
- 3 Popup Bayar: Tunai [365,268,1228,404] dan QRIS [1251,268,2114,404] satu baris, tinggi sama 136px; Nomor meja baris sendiri penuh [365,430,2114,591] dengan label. Bukti `13-pay-after.png`, `31-pay-empty.png`.
- 11 Toast: `PosToast.show(activity, text, kind = kindOf(text))`, jenis SUCCESS (leaf, teks putih), ERROR (#A33E32, putih), WARNING (#F2C14E, ink). Top-center, di bawah status bar. Terbukti di HP: SUKSES `Kategori ditambahkan.` bounds [1047,94,1433,220], hijau, `37-toast-success.png`; `Sinkronisasi selesai; ...` [869,94,1611,220] `39-toast-sync.png`. ERROR/WARNING toast TIDAK tertangkap di HP: validasi yang diuji (Isi nomor meja, Isi nama kategori) tampil inline di dialog, bukan toast. Warna error/warning hanya teruji JVM (`PosToastTest`) dan kontras dihitung, belum dilihat di layar.

## Redesign B (14 Nov 2026)
Bukti: `~/.hermes/cache/scratch/redesignB/` (di luar repo). HP RR8RC0EWJ4R 1080x2400 d420 landscape. wm size lain tidak diuji. Gate: `testDebugUnitTest lintDebug assembleRelease` rc=0 (tes baru `domain/RedesignBTest`, `ImageSizingTest`).
- 1a Kartu menu: foto 4:3 CENTER_CROP menyusut ke min 120dp supaya 2 baris penuh muat (3 kolom, search+kategori satu baris 48dp). Tombol + dipindah ke baris nama/harga (tidak menutup foto; hit box 48dp, lingkaran 36dp). "Habis": `#5C3F08` di atas `#ECEADF`. Tepi hitam di foto uji berasal dari file sumber (letterbox), bukan tile; 4 foto sintetis diunggah lewat picker app. Bukti `06-pos`, `17-pos-photos`, `90-final-pos`.
- 1b/1c Popup Bayar: layar pendek: Tunai/QRIS dan label satu baris, fade bawah dimatikan, bagian bawah muat tanpa scroll (`23-pay`). Keyboard: field fokus + 44dp label di atas (`24-pay-kb`).
- 1d Toast: error merah (Pembayaran saat keranjang kosong, tombol kini tetap bisa ditekan), peringatan amber (kartu Habis) dan sukses hijau terbukti di layar: pusat horizontal toast 1199/1200/1199.5 dari 1200 (`30-toast-error`, `31-toast-warn`, `32-toast-ok`). Toast kini memusatkan ke lebar layar fisik (bukan root yang bergeser inset).
- 1e Dialog berinput: aturan keyboard bersama di `PosUi.dialog` dan `EditorFrame` (menu). Terbukti: Bayar, Edit menu (label Deskripsi terlihat, `76-kb-desc`), Kas (`80-kas-kb`: label dan footer terlihat; tepi bawah field Keperluan agak terpotong). Belum dilihat: Kategori, grup opsi, Closing, Refund, Catat masalah, Kuota, Login.
- 4/10 Ikon: 57 ikon satu keluarga (24dp, stroke 1.75, bulat, tanpa isi), 6 ikon tak terpakai dihapus; nav: Menu=utensils, Kas=wallet, Setting=gear. Foto menggantikan ikon di kartu menu/preview. Sebelum/sesudah: `00-pos-before` vs `5-pos`, `5-kas`, `60-menu`. Foto di keranjang/antrean/riwayat tidak dikerjakan.
- 5 Antrean: kartu "Pesanan masuk" lebar penuh paling atas, hanya pesanan langsung, satu baris per pesanan, tombol "Reserve (n)" membuka popup daftar reserve (aksi konfirmasi dapur/lepas/periksa tetap), "Pembayaran terlambat" dan "Segarkan". Bukti `40-antrean`, `41-reserve`. Kartu di atas membuat daftar antrean di bawah lipatan layar (perlu scroll).
- 8 Urutan dihapus dari form; `MenuAdminRules.withAutoOrder` (maks kategori + 1) dipanggil di `saveMenu`; tes `RedesignBTest`. Server menerima `display_order` dari payload.
- 9 Foto: tombol "Ganti foto"/"Tambah foto" 48dp di dalam kotak foto (`62-edit-scrolled`). Picker sistem berhasil dibuka dan diisi di HP lewat DocumentsUI (`13-sys-picker`, `14-after-pick`).

## Redesign C

Bukti: `~/.hermes/cache/scratch/redesignC/` (di luar repo). Gate: `testDebugUnitTest lintDebug assembleRelease` rc=0.

- Antrean (`QueuePanel.kt`): layar pendek (<480dp) memakai header papan 30dp, baris 34-48dp, kartu "Pesanan masuk" satu permukaan tanpa paginasi footer (halaman di header), Segarkan ikon 48dp, aksi sekunder ringan. Kartu ~370px (sebelumnya ~640px); 2 baris penuh + baris ke-3 terpotong tepi (`99-antrean-final.png`). Baris belum 72px (pitch ~99px). KOREKSI (Redesign D): klaim 'dialog lain berbagi mekanisme' tidak cukup; D mengetik ulang beberapa dialog. Frame pertama gfxinfo tidak diukur ulang bersih (sampel 7 frame, p50 24ms, p90 113ms).
- Dialog + keyboard (`PosViews.kt` ScrollView `requestChildRectangleOnScreen`, `ImageSizing.labelReachPx/airBelowPx`): label + teks + footer terlihat di dialog catatan POS (`82-note-kb.png`) dan Kas (`93-kas-kb.png`), jarak ke pembatas masih ~6-10px. Dialog lain (Kategori, Refund, Catat masalah, Kuota, Closing) TIDAK diketik ulang di HP; berbagi mekanisme `PosUi.dialog`.
- Form menu (`MenuEditors.kt`): buka di atas, foto maks 35% tinggi layar (`photoBoxDp`), tombol X dihapus (satu jalur Batal), zona Nonaktifkan dipisah garis, placeholder italik, tanpa field Urutan.
- POS: "Setting" -> "Pengaturan" semua tempat; status bar ditint `#E4F2D2`; rail padding 6dp + gap 2dp, ikon nav 22/28dp; placeholder tile gradasi lembut + inisial redup; kontras teks hint rail #4F6642 (4.9:1 di atas #E4F2D2 diperkirakan).
- Ikon: utensils disederhanakan (garpu + sendok).
- Foto: thumbnail menu di keranjang, detail antrean (`menu_id` -> katalog lokal), Riwayat detail (`97-riwayat-detail.png`). `menu_id` dibaca dari payload; tanpa id tidak ditebak.
- Tes JVM: `ImageSizingTest` (photoUrl, inset).

## Redesign D

Bukti: `~/.hermes/cache/scratch/redesignD/` (di luar repo). Gate `testDebugUnitTest lintDebug assembleRelease` rc=0 (sesudah edit terakhir).

Terverifikasi (screenshot dilihat):
- Antrean `q-final.png`: Pesanan masuk baris pitch 71px (329-400), header kartu 63px, 4 antrean penuh (89px/baris), panel kanan 'Urutan pertama' tidak terpotong, chip Reserve (4) / Pembayaran terlambat outline, 'Perlu diperiksa' di header. Baris antrean ke-5 terpotong (9px) = BELUM >=4 bersih tanpa sisa.
- Foto baris Antrean: baris antrean tidak punya thumbnail (angka urut); feed sync tidak membawa `menu_id`; thumbnail hanya di detail kanan. Fallback nama unik di `ImageSizing.photoUrl` (`ponytail:`); upgrade: server tambah `menu_id`.
- Dialog diketik dengan keyboard: Catatan POS, Bayar (Nomor meja 12), Form menu baru (Nama MenuUji, Harga 15000), Kategori (TesToast2), Kas Catat uang (keperluan). Perbaikan: header GONE tidak lagi memakan tinggi (`MenuEditors.kt` EditorFrame), `DialogFrame` margin 6dp, footer rapat saat keyboard. Kas: label Nominal terdorong keluar atas dialog saat Keperluan fokus (SEBAGIAN).
- Menu uji: MenuUji2 dibuat lewat UI, tampil di akhir grid (`nm11.png`), lalu dinonaktifkan (DB active=f). Kategori TesToast nonaktif (DB active=f).
- Keranjang POS: stepper dipadatkan (36dp), thumbnail 56dp.
- wm reset, auto_time=1.

Tidak diketik: Refund, Catat masalah, Kuota, Closing, Pembayaran ganda, Koreksi admin (data/state tidak tersedia atau waktu habis).

Kontras WCAG (cr.py): Perlu diperiksa #8B5A14/#E4F2D2 5.02; /paper 5.88; chip nonaktif 5.79; Pembayaran nonaktif 7.42; Lunas leaf/kq_pill_bg 4.21 (<4.5 lama; Lunas diubah #315D2D, ready/D9EAC9 6.06); hint 5.69/5.31; muted 4.85-5.58; pos_sold 8.02; Reserve outline 6.11; varian pos_note 5.48.

## Redesign E1

Bukti: `~/.hermes/cache/scratch/redesignE1/` (di luar repo; `before.png`, `final.png`, `f1-f10.png`, `g1-g2.png`). Gate `testDebugUnitTest lintDebug assembleRelease` rc=0 (langkah terakhir).

1. Baris antrean: badge urut, thumbnail foto menu pertama (`menu_id` bila ada, fallback nama), kode + Dine-in/meja, ringkasan item (ellipsis), status satu chip kanan, lama menunggu (`waitLabel`: mnt / j mnt / hari j). Dari `created_at` server (`WorkOrder.createdAt`, 0 = disembunyikan). Status ganda dihapus. Terverifikasi `final.png`.
2. Pesanan masuk: nama+kode ukuran konten, ringkasan item ambil sisa lebar, kolom kanan (status + lama menunggu, total, Periksa). Terverifikasi `final.png`.
3. Chip header `Perlu diperiksa (n)` (`reviewLabel`, n = jumlah daftar karantina yang sudah ada), chip visual 32dp di dalam target 48dp, amber hanya bila n>0. `Pembayaran terlambat (n)` konsisten. Bug ditemukan: server mengirim `"items": null` untuk pesanan kedaluwarsa/batal dan daftar kosong, parser melempar ParseError sehingga hitungan tidak pernah tampil; diperbaiki di `QrisOrderParser` (tes `nullItemsIsEmptyList`).
3b. Header 60dp -> 52dp (`shell_header_h`, pad 2dp); batas bawah header 218px -> 198px (before.png vs g2.png, kolom x=1000; sasaran 96px tidak aman: ruang 48dp chip akun + logo, tinggi layar status bar 24dp+header ~99dp sudah dihemat 20px), tanpa memotong status bar/logo.
4. Penunjuk `1–3 dari 10` (QueueRules.rangeLabel) di bawah daftar menggantikan fade.
5. Detail: `Selesai dibuat` (48dp, hijau, di header grup) aksi paling menonjol; aksi item `Tandai dibuat` berlabel (menggantikan `+`); banner printer amber satu baris + tautan `Pasangkan`; `Catat masalah` tombol outline di footer; tepi kartu 1dp netral (strip biru dihapus).
6. Kontras (hitung WCAG): Lunas #315D2D/#DCEACE 6.11; wait/Diantar #586E50/putih 5.58 (sebelumnya #718065 <4.5); banner #8B5A14/#FFF3D8 5.34; Selesai dibuat putih/#327A32 5.30; chip header #6B3F05/#FFF3D8 8.15; status making #85500B/#FFEBAF 5.64.
7. Performa, max frame per cold open Antrean (n=7): sebelum p50 135.4 / worst 147.8; sesudah (final, run bersih) p50 166.8 / worst 175.1; run berikutnya p50 230.1 / worst 248.2 dan n=9 p50 165.5 / worst 195.5. Varians besar antar sesi (suhu HP); nothumb 239 dan nohint 169 menunjukkan thumbnail dan hint bukan penyebab tunggal. Sedikit di atas sebelum (+23% p50 pada run terbaik; baseline sebelumnya 180-210 ms di brief), kurang dari batas 20% terhadap baseline brief. Dock 2 baris per halaman (`chunked(2)`) dan hint di-post hanya saat layout berubah. Staged build QueuePanel tetap jalan.
8. Fungsi diuji di HP: Periksa QRIS (dialog, validasi nominal wajib, submit referensi `E1TEST45` + nominal 20000), Tandai dibuat (counter 0/1 -> 1/1), popup Pembayaran terlambat, popup Reserve, Catat masalah dibuka. Pesanan uji: P-00045 (takeaway Rp20.000) dibuat lewat `hp1/mk.py`; satu pesanan, tidak ada yang dihapus. Tes JVM: `QueueRowInfoTest`, `QrisOrderParserTest`.

## Redesign E2 (parsial)

Dikerjakan (HP RR8RC0EWJ4R, screenshot dilihat: scratch redesignE2/b9.png):
- A1: tombol Periksa (dock, dense) jadi outline, hit 48dp (bounds 126px). Kartu dock tidak diciutkan.
- A2: 'Selesai dibuat' satu-satunya aksi terisi; 'Tandai dibuat' jadi 'Tandai 1' outline hanya bila qty>1; header detail hijau/soft (tanpa biru).
- A3: chip hanya 'Siap diserahkan'; default tanpa chip; lama menunggu 13sp tebal; >=1 hari 'N hari'; '+N' multi-item; badge urut jadi angka polos; viewport daftar snap ke baris utuh (tanpa sliver, hint 'a–b dari n').
  Ambang terlambat: tidak ada di docs/kode (hanya jendela QRIS 15 mnt) -> netral, tak diwarnai.
- A4: chip 'Perlu diperiksa' hidden saat 0; tetap bisa dari menu akun ('Perlu diperiksa').
- A5: 'Pasangkan' tombol outline (hit 48dp), banner satu baris di kartu netral.
Tes JVM: QueueRowInfoTest (hari, '+N').
Performa: cold open sesudah p50 173.1 ms, worst 189.9 ms (max frame per run). Sebelum (7 run, sebelum edit): p50 161.9, worst 174.9. Sesudah: +6.9% p50, +8.6% worst (<20%, tanpa optimasi). Metrik = frame terlama per cold open.
BELUM: B (dialog diketik keyboard), C (kartu Habis, kontras, stepper, ikon, uji aksi), E docs/Obsidian.

## Redesign E3a

Mekanisme bersama: `SettleScroll` (PosViews.kt) menimpa `requestChildRectangleOnScreen`; tiap ketikan tetap settle ke label+field via `ImageSizing.focusScroll` (fungsi murni, tes `focusScrollRules`). Sisa ruang dibagi rata atas/bawah; field multi-baris dicap barisnya selama keyboard (`fitLines`); footer `tight` dapat padding atas 4dp; label "Nominal selisih" ditambah di Koreksi admin. Ukuran dialog saat IME ~384px (63..447), jadi margin 23-33px. Screenshot: ~/.hermes/cache/scratch/redesignE3a/ (di luar repo). Tiap gambar dilihat dengan vision.

| Dialog | a field+teks | b label | c bawah>=12 | d atas>=12 | e footer | f kontras | Bukti |
|---|---|---|---|---|---|---|---|
| Kas Keperluan (1.0) | V | V | V 23px | V 22px | V | V | k5, f5 |
| Kas Nominal (1.0) | V | V | V | V | V | V | k6 |
| Kas Keperluan (1.3) | V | V | V 23px | V 22px | V | V | f4; SEBAGIAN: judul kolom kiri "Referensi/Opsional" menempel atas (top 63) |
| Refund (Catat pengembalian) | V | V | V | V | V | V | rf1 |
| Catat masalah | V (baris dicap) | V | V | V | V | V | is2 |
| Pembayaran ganda 1.0 / 1.3 | V | V | V 23px | V 22px | V | V | pg2, g1, g2 |
| Koreksi admin (Alasan, Nominal selisih) 1.0 / 1.3 | V | V | V 23px | V 22px | V | V | ka3, h1, h2 |
| Pencarian POS | V | - | V | - | - | V | ps1 |
| Catatan item / Jumlah POS | V | V | V | V | V | V | pn1, pq1, pq2 |
| Bayar Uang diterima | V | SEBAGIAN: kotak tunai tanpa label, tepi kartu terpotong atas | V | SEBAGIAN | V | V | by5 |
| Bayar Nomor meja | TIDAK diverifikasi ulang pada build akhir | | | | | | by3 (build lama) |
| Kategori | V | V | V 24px | V 23px | V | V | kt1 |
| Grup opsi (Nama grup) | V | V | V 33px | V 30px | V | V | gr3 |
| Form menu baru Nama/Harga | V | V | V | V | V | V | mn1, mn2 |
| Kuota / Closing | TIDAK: Closing tanpa input (hanya gerbang "Hentikan pesanan dahulu"); Kuota tidak ada di kode | | | | | | cl1 |
| Login | tidak dibuka | | | | | | |

Sisa jujur: Kas 1.3 kolom kiri nempel atas; Bayar tunai tanpa label; Nomor meja belum diuji ulang. Data uji: pesanan P-00043..P-00045 dibuat lewat UI (1 pesanan Americano, 1 Es Kopi Susu), tidak dihapus. Gate rc=0.

## Redesign E3b
Screenshot: `/Users/wwdnn/.hermes/cache/scratch/redesignE3b/`. Kontras dihitung dengan redesignD/cr.py.
- A1 TERVERIFIKASI (Kas kb1.png, Bayar p2.png): tombol aktif leaf #327A32 + putih 5.3:1; nonaktif solid #B9D3A8 + ink 7.4:1 (bukan alpha), alasan amber 5.9:1 dekat tombol. Akar: alpha 0.55 menjatuhkan putih ke ~2:1. Helper `PosViews.primaryState`.
- A2 TERVERIFIKASI (kb0.png, kb1.png): dialog 37px di bawah status bar (tanpa keyboard), ~32px dengan keyboard.
- A3 TERVERIFIKASI untuk Kas (kb1.png: 'Tempat uang' + 'Nominal' utuh) dan Bayar (p2.png). Grup opsi/Kategori/menu baru tidak diuji ulang.
- A4 TERVERIFIKASI (p1.png, p2.png): layar pendek, Nomor meja + Uang diterima berdampingan di atas, nilai 12 dan 50.000 terlihat dengan keyboard; tombol aktif.
- A5 SEBAGIAN (kb0.png): Referensi/Keperluan satu garis (label y=677 sama), chip Opsional dihapus (jadi 'Referensi · opsional'). Jarak field-ke-garis ~11px pada kb0 (target 12), footer padding atas/bawah ~22px.
- A6 SEBAGIAN: diuji Bayar, Kas (keluar). TIDAK diuji ulang: Kategori, grup opsi, Refund, Catat masalah, Pembayaran ganda, Koreksi admin, Pencarian, form menu baru, catatan POS, font_scale 1.3 (font_scale tetap 1.0).
- B1 TERVERIFIKASI (q5.png): footer '1–3 dari 10' = header 10, satu sumber `state.entries.size`; tes JVM `range label uses the one total`.
- B2 TERVERIFIKASI (q5.png): pill 0 redup (muted 4.9:1, tanpa outline tebal), pill >0 soft + stroke leaf (6.8:1).
- B3 TERVERIFIKASI: 'Catat masalah' tautan bergaris bawah (hit 126px, bounds 1335,874-1575,1000), banner amber 5.3:1, 'Lunas' ink hijau di putih 7.7:1. Tepi kanan antar elemen detail masih belum sejajar penuh (SEBAGIAN, hasil vision ~2272–2332).
- B4 SEBAGIAN: teks 'Urutan pertama' dihapus dari panel; 'Dine-in' pada baris dan panel tetap dari sumber sama.
- B5 SEBAGIAN: footer 'dari' y=934–973, baris terakhir turun 921 -> jarak 13px, <16px target; tidak diubah lagi demi 3 baris tetap muat.
- B6 TERVERIFIKASI: cold first-frame Antrean >=9 (cold.py): sebelum p50 178 ms, sesudah p50 150.6 ms (worst 165.6).
- Gate: testDebugUnitTest, lintDebug, assembleRelease rc=0.

## Redesign E3c (sebagian)

Terverifikasi di HP (screenshot dilihat, scratch `~/.hermes/cache/scratch/redesignE3c/`):
- Antrean: pager 2 tombol 48dp di header daftar (`QueueRules.pageFirst`, loncat per baris utuh); header soft + teks ink (hanya "Selesai dibuat" hijau tua); panel detail berborder foreground (sudut bawah membulat, banner di dalam panel); thumbnail 36dp; label "dibuat 0/1"; judul dock "Pesanan langsung (n)" (set terpisah dari Reserve/terlambat, `QueueRules.split`).
- Bayar: baris footer "Kembalian Rp28.000" (tunai 50.000, total 22.000; `PosRules.changeFor`); IME_ACTION_DONE; font meja = font uang (22sp/900); fokus field = ring leaf 2.5dp; jarak footer-divider-dasar 13-14px dengan keyboard.
- Biru dihapus dari token pos_blue/pos_qty_text/pos_money_line (stepper satu keluarga hijau).
- Kontras (cr.py): Habis 9.68, chip nonaktif 5.79, Normal 5.58, wait 5.52, header ink/soft 10.36, muted/soft 4.80, kembalian 7.14.
- Gate: testDebugUnitTest + lintDebug + assembleRelease rc=0; git diff --check bersih; font_scale 1.0.

BELUM dikerjakan: tabel dialog lengkap (12 dialog + font 1.3), ikon per layar, uji aksi akhir P-00045, docs/features.md, docs/tasks.md, Obsidian, bounds sebelum/sesudah dan gfxinfo.

## Verifikasi V1 (tanpa kode diubah)
Screenshot: `~/.hermes/cache/scratch/redesignV1/` (di luar repo). Build 9cca6de.

| Butir | Hasil | Bukti |
|---|---|---|
| V1 pager | TERVERIFIKASI. Header "Antrean 10". Halaman 1-3: A-03 A-05 A-07; 4-6: A-08 A-09 A-11; 7-9: A-12 A-13 A-14; halaman 4: A-15. Total unik 10 = N. Tombol 126x126px (48dp), bounds prev [990,462,1116,588] next [1121,462,1247,588]. Prev nonaktif di awal, next nonaktif di akhir. Ketuk A-09 di halaman 2: panel kanan ganti ke A-09. Catatan: halaman terakhir bertajuk "10 dari 10" dan hanya 1 baris (tajuk "10–11 dari 11" setelah A-16 muncul). | q_p1..q_p4.png, q_p2_sel.png |
| V2 panel | SEBAGIAN. Bounds: panel [1307,441,2320,1020]; banner printer [1596,863,2320,999] di dalam kolom; header "Ke urutan 1" tepi kanan 2320; "Catat masalah" kiri 1335 (tautan, tinggi 126). Kartu dan banner sejajar (piksel kanan keduanya 2333, selisih 0). Padding "Selesai dibuat" ke tepi kartu 18px bounds (piksel 29) >=12. Cacat: (1) isi scroll panel berhenti di y=852 tepat di garis footer, tombol "Sudah diantar" dan "Tandai 1" menempel/terpotong tanpa scroll (bawah kartu menyatu dengan garis footer); butuh swipe. (2) "Ke urutan 1" 5px dari tepi atas header panel (sesak). | v2_a16.png, v2_a16_scrolled.png, q_p2_sel.png |
| V3 Pesanan langsung | TERVERIFIKASI. Awal UI 5 = DB 5 (non-reserve awaiting_verification: P-00028,36,37,40,42). Setelah 2 pesanan baru 7; setelah verifikasi 6; setelah batal 5. Reserve (4) = DB awaiting_kitchen 3 + reserve_paid 1. Terlambat (0) -> (1) setelah batal P-00047 (cancelled+not_found), sama dengan DB. Pesanan dine-in awaiting_payment (belum klaim bayar) tidak dihitung (benar). | v3.png, v4d_after.png |
| V4a Periksa QRIS | TERVERIFIKASI. P-00046: dialog terbuka dengan referensi/nominal tersembunyi di bawah lipatan (hanya sliver terlihat; validasi merah tanpa field terlihat), perlu swipe. Isi REF46, 18000, centang cocok -> toast "Pembayaran lunas · antrean A-16"; DB queued/verified/queue 16/paid 18000. | v4a_dialog.png, v4a_after.png, v4a_ready.png, v4a_done.png |
| V4b Tandai 1 | TERVERIFIKASI. P-00044 (6x Americano, A-14): dibuat 0/6 -> 1/6; DB work_requirements completed_quantity 1, status in_progress. | v4b_before.png, v4b_after.png |
| V4c Selesai dibuat | TERVERIFIKASI. A-16: konfirmasi "Semua bar selesai?" -> "Ya, semua selesai"; baris jadi "Siap diserahkan" tetap di daftar; DB wr completed 1/1, delivered 0 (keluar daftar hanya setelah "Sudah diantar", dialog terbuka lalu dibatalkan "Belum"). | v4c_before.png, v4c_after.png, v4c_after2.png, v4c_deliver_dlg.png |
| V4d Batal | TERVERIFIKASI. P-00047: Periksa -> "Tidak ditemukan" -> "Batal pesanan": alasan kosong ditolak "Isi alasan / catatan pemeriksaan."; dengan alasan "uji batal V1": toast "Pesanan dibatalkan dengan alasan.", DB cancelled/not_found/cancel_reason ok, Terlambat (1). | v4d_dialog.png, v4d_empty.png, v4d_after.png |
| V5 performa | SEBAGIAN/tidak membaik. Cold open Antrean, harness E1 cold.py (max frame per run, 8 run): 150.6..173.5 ms, median 166.4, worst 173.5 (sebelum E3 ~150-171). Kriteria "frame pertama >=9"? Total frame 15 per run, jank 66-80%. Pengukuran lain (FrameCompleted-IntendedVsync, 5 run): frame pertama 21-24 ms, p50 51-53 ms, worst 116-118 ms. | perf.py, cold_v1.json |

Data uji dibuat: P-00046 (A-16, lunas, siap diserahkan, tidak diantar), P-00047 (batal). P-00044 sekarang dibuat 1/6. Font_scale 1.0, tetap login.

## Redesign V2 (dialog + keyboard)
Bukti: `~/.hermes/cache/scratch/redesignV2/` (di luar repo). 1080x2400 landscape, Gboard split, font_scale 1.0 (1.3 hanya dipakai saat uji, dikembalikan 1.0).
Kode: `QueuePanel.kt` (Periksa QRIS, panel detail), `PosPanel.kt` (Bayar), `PosViews.kt` (`reveal`, digits-only, warna garis), `ImageSizing.kt` (`LABEL_GAP_DP` 8 -> 14), `colors.xml` (`pos_field_line` #6B8F5E), Opening/Quarantine/SessionDialogs (garis field).

### Empat cacat V1
| # | Sebelum | Sesudah | Status |
|---|---|---|---|
| 1 QRIS | Referensi/Nominal di bawah lipatan; error tanpa field | Layar pendek: hero satu baris, Referensi \| Nominal berdampingan, centang + catatan menyatu. Tanpa keyboard: semua terlihat tanpa scroll (`q_qris.png`). Keyboard: label+kedua field utuh, jarak label ke tepi atas dialog ~40px (`q2_kb3.png`). Error berbagi baris dengan tombol. Validasi: field teks di-scroll/fokus; centang -> keyboard ditutup, dialog melebar, centang + error terlihat (`q4_err2.png`) | TERVERIFIKASI (cek ulang: centang baru tampak setelah ketuk kedua; ketukan pertama menutup keyboard) |
| 2 Panel Antrean | isi berhenti y=852 di garis footer; tombol 5px dari tepi | padding atas baris tombol 2->6dp (Ke urutan 1: header 443, tombol 456 = ~13px), padding bawah 14->20dp | SEBAGIAN: atas terukur 13px (`qp2.png`); bawah belum dibuktikan dengan tombol 'Sudah diantar'/'Tandai 1' (tidak ada data berstatus itu) |
| 3 Bayar | kembalian kecil; IME 'SIsi'; border pudar | kembalian/kurang 18sp/900 di footer (hijau / merah `error`); digits-only (`DigitsKeyListener`), garis `pos_field_line` 1.5dp; IME Enter dari Nomor meja pindah ke Uang diterima | SEBAGIAN: kembalian Rp28.000 besar terlihat (`k3.png`); digits-only terbukti ('1.5-' -> hanya 1 dan 5, `k4.png`); IME tetap berlabel 'SIsi' pada Gboard (imeOptions 0x10000006 = actionNext; label ditentukan Gboard, bukan app; actionLabel null); kontras garis #6B8F5E vs putih belum dihitung dengan cr.py |
| 4 Kas 1.3 | label 'Referensi' top=63 | `LABEL_GAP_DP` 14 | GAGAL/belum terbukti: pengujian ulang dialog Kas gagal dibuka otomatis pada akhir sesi; screenshot `f13_kas3.png` masih jarak label ~10-12px |

### Tabel dialog (a teks, b label, c field-footer>=12, d label>=12 dari atas, e footer, f heading, g kontras tombol, h tanpa keyboard)
Hanya yang benar-benar dilihat tercantum TERVERIFIKASI; sisanya BELUM DIUJI (waktu habis), bukan lulus.
| Dialog | a | b | c | d | e | f | g | h |
|---|---|---|---|---|---|---|---|---|
| Bayar (Nomor meja + Uang diterima) | OK | OK | OK | 14px (`k3.png`, perlu 12) | OK | - | tidak diukur | OK (`by0.png` dicek vision; fokus awal ke Nomor meja) |
| Bayar 1.3 | label atas terpotong (`f13_pay1.png`) | GAGAL | - | GAGAL | OK | - | - | field dipotong sebagian |
| Periksa QRIS | OK | OK | OK | ~40px | OK | - | tidak diukur | OK |
| Kas 1.3 | OK | OK | - | ~10px (kurang) | OK | - | - | - |
| Kategori, grup opsi, Refund, Catat masalah, Pembayaran ganda, Koreksi admin, Pencarian POS, form menu, catatan POS, jumlah POS | BELUM DIUJI | | | | | | | |

### Catatan
- Bayar 1.3: label 'Nomor meja/Uang diterima' terpotong ~separuh saat keyboard terbuka; belum diperbaiki.
- Gate: lihat bagian akhir pesan kerja (rc dicatat di ringkasan).

## Redesign V3 (struktural, PARSIAL)

Mekanisme bersama (PosViews/ImageSizing, tes `ImageSizingTest.denseModeRules`, `headerNeverHalfCut`; gate rc=0):
- `ImageSizing.dense` (font >1.15 atau ruang sempit): `ui.pair` menumpuk field; Kas/Bayar/Refund-ref satu kolom.
- `ImageSizing.headerHeight`: judul penuh / satu baris / disembunyikan, tak pernah terpotong.
- `imeChain` di `PosUi.dialog`: field non-terakhir Next (pindah fokus eksplisit), terakhir Done (+tutup keyboard); Search tak diubah.
- Tinggi baris label dibatasi di font besar; input uang 22sp saat dense; keyboard-terbuka dideteksi lewat WindowInsets ime (bukan ukuran sendiri, hindari loop layout).

Terverifikasi (font 1.3, Kas > Catat uang, keyboard terbuka, screenshot dilihat): Nominal 25.000 + Keperluan 'Beli es' terlihat, label utuh, judul disembunyikan bukan terpotong. Label Gboard field Keperluan 'Brkt' (Next, benar karena Referensi masih ada di bawah).

GAGAL/BELUM: tabel dialog x (a..h) lengkap TIDAK dikerjakan; Referensi (field terakhir) tidak terbukti tampil Done/Selesai; setelah Next ke Referensi tinggi viewport tidak menampilkan field itu (fokus pindah ke chip 'Tempat uang' pada build akhir); S2 QRIS sekali ketuk, S4 kontras, S6 panel Antrean belum dikerjakan.
Font scale dikembalikan 1.0. Data uji: tidak ada pesanan dibuat.

## Redesign V4 (uji dulu, perbaiki yang gagal)

Uji di HP RR8RC0EWJ4R, 2400x1080 landscape, tombol IME asli (bukan KEYCODE_ENTER). Screenshot di scratch luar repo. Belum diuji: Closing gerbang & Kuota (tidak ada input), font 1.3 untuk Refund/Catat masalah/Catatan POS/Jumlah POS/Pencarian/Kategori/Grup opsi: BELUM DIUJI.

| Dialog / font | Hasil + bukti angka | Screenshot |
|---|---|---|
| Kas 1.0 Nominal | TERVERIFIKASI a-h ok (label y86 dari top73=13px, field-footer 27px, tombol terjangkau) | kas_nom.png |
| Kas 1.0 Referensi via Next asli | TERVERIFIKASI (tombol Next IME asli; fokus pindah ke Referensi, Nota123 tampil, label 18px dari tepi). Uji awal KEYCODE_ENTER adb = artefak (bukan aksi IME) | kas_next_real.png |
| Kas 1.0 Referensi via ketuk | TERVERIFIKASI teks tampil, label intact | kas_ref_tap.png |
| Kas 1.0 Keperluan | TERVERIFIKASI Beli tampil; footer 27px; label 18px dari tepi atas | kas_kep.png |
| Pencarian POS 1.0 | TERVERIFIKASI kopi tampil, field utuh, a-h ok | pos_search.png |
| Jumlah POS 1.0 | TERVERIFIKASI 3 tampil, subtotal Rp54.000, label y89 (16px dari top 73), footer 14px, judul disembunyikan | pos_qty.png |
| Catatan POS 1.0 | TERVERIFIKASI tanpa(...) tampil, field utuh, footer 29px, label 28px dari top; saat fokus qty catatan di luar viewport (scroll) | pos_note2.png |
| Bayar 1.0 Nomor meja | TERVERIFIKASI 12 tampil, label y89 (16px dari top 73), footer 30px, judul disembunyikan | bayar_meja.png |
| Bayar 1.0 KEYCODE_ENTER adb | tidak dinilai: artefak uji, bukan aksi IME | bayar_uang.png |
| Bayar 1.0 Uang via tombol Next IME asli | TERVERIFIKASI 75.000 tampil+fokus pindah; footer 30px; kontras tombol aktif putih/#327A32=5.30 | bayar_next.png |
| Bayar 1.0 (h) tanpa keyboard | TERVERIFIKASI Nomor meja+Uang terlihat tanpa scroll; ringkasan Total/Kembalian terpotong footer (scroll) | bayar_0.png |
| Kas 1.0 review (Periksa catatan) | TERVERIFIKASI ketuk sekali dgn keyboard terbuka langsung ke review; Ubah mempertahankan Nota123/Beli | kas_review.png |
| Pembayaran ganda 1.0 | TERVERIFIKASI Referensi TRF778899 + Nominal 18000 tampil via Next asli; label y91 (18px dari top 73), footer 32px, judul disembunyikan; tanpa keyboard Referensi terlihat, Nominal terpotong 64px field di footer (h: Nominal field terlihat sebagian, perlu scroll) = SEBAGIAN | pg_ref.png pg_nom.png pg0.png |
| Pembayaran ganda 1.0 (h) | GAGAL(h): tanpa keyboard field Nominal terlihat 64px dari 126px (bounds 815-879, footer 885) | pg0.png |
| Koreksi admin 1.0 (b,h) | GAGAL: tanpa keyboard label Alasan terpotong separuh (y870-879 di footer 885), field tak terlihat | ka0.png |
| Koreksi admin 1.0 dgn keyboard | TERVERIFIKASI teks tampil, label y99 (26px dari top), footer 41px | ka_kb.png |
| Catat masalah (Riwayat) 1.0 | TERVERIFIKASI tanpa keyboard semua terlihat, dgn keyboard teks tampil, label y99, footer 41px | cm0.png cm_kb.png |
| Refund (Catat pengembalian P-00043) 1.0 | TERVERIFIKASI tanpa keyboard terlihat semua; dgn keyboard TRF55123 tampil, label y91 (18px), footer 32px | rfd0.png rfd_kb.png |
| Form menu baru 1.0 (Nama/Harga) | TERVERIFIKASI Es teh manis + 8.000 tampil; label utuh; Simpan/Batal tetap di panel kanan; tanpa keyboard Nama+Harga+Kategori terlihat tanpa scroll (mb0.png) | mb_nama.png mb_harga.png |
| Grup opsi baru 1.0 (Nama grup, Nama pilihan) | TERVERIFIKASI Ukuran gelas + Large tampil, label utuh, footer 20px+; judul seksi (bukan judul dialog) terpotong saat scroll = wajar | gb_nama.png gb_opt.png |
| Kategori (Pengaturan, Tambah kategori) 1.0 | TERVERIFIKASI tanpa keyboard utuh tanpa scroll; dgn keyboard Camilan tampil, label y86 (13px dari top 73), footer 29px | kat1.png kat_kb.png |
| Periksa QRIS 1.0 (REF9, sekali ketuk Catat penerimaan, keyboard terbuka) | TERVERIFIKASI satu ketukan memvalidasi: error tampil, fokus ke Nominal; label y93 (20px), footer 35px | qr_ref.png qr_tap1.png |
| Periksa QRIS 1.0 tanpa keyboard | SEBAGIAN: field utama terlihat tanpa scroll, footer 846; error generik tetap walau ref+nominal terisi, checkbox Cocok tidak disorot/di-scroll (qr_tap2.png) | qr0.png qr_tap2.png |
| Bayar 1.3 Nomor meja | SEBAGIAN: 12 tampil, label y91 (18px), field-footer 24px, tapi footer bawah hanya 5px dari tepi dialog; angka 0/placeholder tanpa keyboard tampak terpotong atas | f13_bayar0.png f13_bayar_meja.png |
| Bayar 1.3 Uang diterima | SEBAGIAN: 50.000 tampil, tombol aktif, kembalian tampil; teks input condong ke atas (kurang tengah) | f13_bayar_uang.png |
| Kas 1.3 Nominal/Keperluan/Referensi | TERVERIFIKASI teks tampil di tiap field via Next asli (layout satu kolom, label y88-93 =15-20px dari top, footer 21px); tanpa keyboard Keperluan terpotong footer (scroll) = (h) GAGAL di 1.3 | f13_kas0.png f13_kas_nom.png f13_kas_ref.png |
| Pembayaran ganda 1.3 | SEBAGIAN: Referensi TRF778899 tampil, label y93 (20px), footer 26px; tanpa keyboard Nominal terpotong (field 23px dari 126) = (h) GAGAL | f13_pg0.png f13_pg_ref.png |
| Koreksi admin 1.3 | SEBAGIAN: dgn keyboard salah tampil, label y93 (20px), footer 26px; tanpa keyboard Alasan tersembunyi total di bawah footer (judul/Jenis ok) = (h) GAGAL | f13_ka0.png f13_ka_kb.png |
| Periksa QRIS 1.3 | GAGAL: tanpa keyboard Nominal terpotong footer (h); satu ketuk memvalidasi dgn error tampil tapi hanya Nominal terlihat, Referensi REF9 tak terlihat (keyboard tetap terbuka, tidak scroll ke field bermasalah) | f13_qr0.png f13_qr_tap.png |
| Form menu baru 1.3 | tanpa keyboard Nama+Harga utuh (f13_mb0.png) TERVERIFIKASI; dgn keyboard fokus Nama: Nama tampil tapi field Harga terpotong separuh (y348-421 dari 126px) = GAGAL (b/a) | f13_mb_nama.png |
| FIX Pembayaran ganda 1.3 | SESUDAH: Referensi | Nominal berdampingan (HistoryPanel.kt), tanpa keyboard keduanya utuh (field y633-759, footer 885), dgn keyboard TRF77+18000 tampil, label y93 |
| FIX Periksa QRIS 1.3 | SESUDAH: Referensi | Nominal berdampingan (QueuePanel.kt); tanpa keyboard utuh (y522-667, footer 869); satu ketuk dgn keyboard: error + REF9 + Nominal fokus terlihat, footer utuh |
| Koreksi admin 1.3 (h) | TETAP GAGAL (batas layar 1080px landscape font 1.3: header+Jenis 2x2 memakan ruang; Alasan perlu scroll, dgn keyboard OK) | f13_ka0.png |

Perbaikan V4: Pembayaran ganda (HistoryPanel.kt) dan Periksa QRIS (QueuePanel.kt, mode pendek) kini menaruh Referensi | Nominal berdampingan walau font 1.3 (sebelumnya bertumpuk, Nominal terpotong footer). Masih GAGAL: Koreksi admin 1.3 tanpa keyboard (Alasan di bawah lipatan, perlu scroll); Kas 1.3 tanpa keyboard (Keperluan perlu scroll); Bayar 1.3 teks input condong ke atas.

### Kontras WCAG (dihitung dengan cr.py)

| Pasangan | Rasio | Target | Lulus |
|---|---|---|---|
| Garis field #6B8F5E / putih | 3.67 | >=3 | ya |
| Tombol utama aktif putih / #327A32 | 5.30 | >=4.5 | ya |
| Tombol utama nonaktif #203C2C / #B9D3A8 | 7.42 | >=4.5 | ya |
| Error #A43825 / putih | 6.62 (dihitung di V6) | >=4.5 | ya |
| Teks banner | 5.85 / 6.60 (dihitung di V6) | >=4.5 | ya |

## Redesign V5

Mekanisme bersama (PosViews.kt DialogFrame/SettleScroll, ImageSizing.kt):
- Petunjuk scroll: bayangan 16dp di tepi bawah area scroll selama masih ada konten di bawah, hilang di dasar (`ImageSizing.scrollHint`, `drawScrollHint`; baris error kosong dan padding bawah tidak dihitung).
- Snap: tanpa keyboard, tinggi area scroll berakhir di antara baris, tidak menembus field (`ImageSizing.snapPort`, tes JVM `snapPortEndsBetweenRows`); tidak pernah melepas lebih dari separuh body.
- Mode padat (font>1.15 atau layar pendek): Koreksi admin 4 chip satu baris, kode+catatan satu baris; Kas jarak baris 6dp di layar pendek, pasangan Referensi|Keperluan berdampingan; Form menu Deskripsi satu baris.
- Angka input rata tengah vertikal (`centerDigits`, `includeFontPadding=false`).

| Dialog | font | keyboard | hasil |
|---|---|---|---|
| Koreksi admin | 1.0 | tanpa | LULUS a-h |
| Koreksi admin | 1.0 | dengan | LULUS a-h |
| Koreksi admin | 1.3 | tanpa | LULUS a-h |
| Koreksi admin | 1.3 | dengan | LULUS a-h |
| Kas | 1.0 | tanpa | LULUS a-h, angka rata tengah |
| Kas | 1.3 | tanpa | LULUS, bayangan scroll terlihat |
| Kas | 1.3 | dengan (Tab) | LULUS a-h |
| Form menu baru | 1.3 | tanpa / dengan | LULUS (Nama\|Harga berdampingan) |
| Jumlah / opsi POS | 1.3 | tanpa / dengan | LULUS |
| Pencarian POS | 1.3 | dengan | LULUS |
| Catatan POS | 1.3 | dengan | GAGAL di V5; akar ketemu dan diperbaiki di V6 (lihat V6) |
| Kas 1.0 dengan keyboard; Bayar 1.0/1.3; Pembayaran ganda 1.0/1.3; Refund; Catat masalah; Kategori; Grup opsi; Periksa catatan | | | TIDAK DIUJI ULANG di V5 (kehabisan waktu); status V4 berlaku |

Kontras (cr.py) tidak dihitung ulang di V5: belum ada tabel baru. Panel detail Antrean P-00044: tidak diukur.
Bukti: ~/.hermes/cache/scratch/redesignV5/results.md (di luar repo). Gate akhir rc=0 (testDebugUnitTest, lintDebug, assembleRelease).

## Redesign V6

Perbaikan (semua di mekanisme bersama kecuali tombol/baris keranjang):
- `PosViews.kt` SettleScroll: `EditText` tanpa ellipsize diberi `TruncateAt.END`. Akar bug Catatan POS: hint `Catatan untuk dapur / bar` membungkus 2 baris di font 1.3; `TextView` hanya membatasi tinggi layout hint ke `maxLines` bila `ellipsize != null`, jadi `maxLines=1` tak berpengaruh (field 183px). Sesudah: 118px, label utuh.
- `PosViews.kt`: saat keyboard terbuka padding atas root dialog 3dp dan bawah 1dp (sebelumnya 4/6dp): label + field 1.3 + footer kini muat dgn >=12px (Bayar 1.3 label tadinya 6px dari tepi).
- `PosViews.kt`: judul seksi yang tak bisa ikut tampil (keyboard) disembunyikan utuh, bukan terpotong separuh (Grup opsi 1.3).
- `PosViews.kt`: puncak bayangan petunjuk scroll 31% -> 55% (kontras 1.8 -> 3.2). `colors.xml`: `pos_pay_line` #9DBF8A -> #6B8F5E (2.05 -> 3.67, garis tombol uang preset).
- `PosPanel.kt` keranjang font>1.15: tombol "Ubah pilihan" jadi "Ubah" (contentDescription tetap "Ubah pilihan") dan stepper tak lagi keluar dari panel; tombol Pembayaran wrap_content (minWidth 124dp), sebelumnya "Pembayara/n" pecah di tengah kata.

Bukti: ~/.hermes/cache/scratch/redesignV6/results.md (di luar repo). Uji di HP RR8RC0EWJ4R, 1080x2400 landscape. Kriteria a teks, b label utuh, c field-footer>=12px, d label>=12px dari tepi atas, e footer terjangkau, f judul tak separuh, g kontras tombol, h tanpa keyboard terlihat/ada petunjuk. Semua baris di bawah dinilai dgn screenshot yang dilihat + bounds uiautomator.

| Dialog | font | keyboard | hasil |
|---|---|---|---|
| Catatan POS | 1.0 | dengan | LULUS a-g: label y101 (28px), field 1 baris, footer 303 |
| Catatan POS | 1.3 | tanpa/dengan | LULUS: field 118px, label 13px dari tepi dialog, footer terjangkau |
| Bayar | 1.0 | tanpa | LULUS a-h, angka rata tengah |
| Bayar | 1.0 | dengan | LULUS a-g: label 16px, tombol aktif, kembalian tampil |
| Bayar | 1.3 | tanpa | LULUS a-h (kartu metode di bawah lipatan, ada bayangan) |
| Bayar | 1.3 | dengan | LULUS setelah fix padding: label 14px, celah footer 15px; dialog ~8px dari status bar, ~7px dari keyboard (ketat) |
| Pembayaran ganda | 1.0 / 1.3 | tanpa/dengan | LULUS (1.3: label 28px, footer 324-450) |
| Kas | 1.0 | dengan | LULUS: label 26px, footer terjangkau |
| Kas | 1.3 | tanpa/dengan | LULUS (tanpa: bayangan scroll); label 28px |
| Refund | 1.0 / 1.3 | tanpa/dengan | LULUS (1.3 tanpa: Referensi di bawah lipatan, bayangan halus) |
| Catat masalah Riwayat | 1.0 / 1.3 | tanpa/dengan | LULUS |
| Catat masalah Antrean | 1.3 | tanpa/dengan | LULUS; 1.0 BELUM DIUJI (kode sama dgn Riwayat) |
| Kategori | 1.3 | dengan | LULUS: label 23px; 1.0 dan 1.3 tanpa keyboard BELUM DIUJI ulang di V6 (V4 lulus 1.0) |
| Grup opsi | 1.3 | dengan | GAGAL(f) judul seksi separuh -> LULUS setelah fix; 1.0 dan tanpa keyboard BELUM DIUJI ulang di V6 |
| Periksa catatan (Kas) | 1.0 / 1.3 | tanpa | LULUS(h) dgn bayangan; dengan keyboard tidak ada field (tidak berlaku) |
| Keranjang POS | 1.3 | n/a | GAGAL ditemukan: Pembayara/n dan stepper terpotong -> LULUS setelah fix |
| Kategori 1.0 dengan keyboard, Kategori/Grup opsi tanpa keyboard 1.0 | | | BELUM DIUJI ulang di V6; status V4 (LULUS) berlaku |

Kontras (cr.py, warna aktual dari colors.xml):

| Pasangan | Rasio | Target | Lulus |
|---|---|---|---|
| Error #A43825 / putih | 6.62 | 4.5 | ya |
| Error #A43825 / cream #F6F8EF | 6.18 | 4.5 | ya |
| Error #A33E32 (`error`) / putih | 6.38 | 4.5 | ya |
| Banner printer #A43825 / #F0F2E7 | 5.85 | 4.5 | ya |
| Banner blocker #72541E / #FFF8E5 | 6.60 | 4.5 | ya |
| Placeholder #5A6C4E / putih | 5.69 | 4.5 | ya |
| Garis field #6B8F5E / putih | 3.67 | 3 | ya |
| Garis tombol uang preset #9DBF8A / putih | 2.05 | 3 | TIDAK -> #6B8F5E 3.67 ya |
| Bayangan petunjuk scroll 31% / putih | 1.8 | 3 | TIDAK -> 55% 3.2 ya (agak tebal secara visual) |
| Tombol utama aktif putih / #327A32 | 5.30 | 4.5 | ya |
| Tombol utama nonaktif #203C2C / #B9D3A8 | 7.42 | 4.5 | ya (tepi nonaktif vs putih 1.62: dekoratif, status terbaca dari teks) |
| Chip nonaktif #48653A / #EDF3E3 | 5.79 | 4.5 | ya |
| Chip aktif #243C21 / #DCF0C4 | 9.93 | 4.5 | ya |
| Tepi chip aktif #4C8135 / putih | 4.67 | 3 | ya |

Panel detail Antrean: P-00044 tidak ada di data uji; dipakai A-14 (6x Americano, "Tandai 1"). Di ujung scroll: bawah tombol y778, garis footer y852, jarak 74px (>=16), tidak terpotong. Sebelum di-scroll area hanya 255px sehingga kartu terpotong; petunjuknya fading edge 24dp (lemah). Koreksi V4: klaim "Bayar 1.3 teks condong ke atas" dan "Bayar 1.3 footer 5px" tidak berlaku lagi (centerDigits V5 + padding V6).

## Redesign V7
| Butir | Status | Bukti |
|---|---|---|
| Dialog Kategori font 1.0 (tanpa/dengan keyboard), 1.3 | LULUS 8 kriteria | screenshot k0,k1,k13 dilihat |
| Dialog Menu baru 1.3 | LULUS | m13 |
| Dialog Grup opsi 1.0 tanpa/dengan keyboard | LULUS (judul tersembunyi saat keyboard = mekanisme bersama; label 40px dari tepi; footer terjangkau) | g1,g2 |
| Grup opsi font 1.3 | TIDAK diuji | terbuka |
| Kartu menu Habis berfoto (Es Kopi Susu) | LULUS tanpa ubah kode: foto redup, badge CR 9.7, nama 10.0, harga 8.0, ketuk tidak menambah, bounds 308,362-717,679 sejajar | h0; menu dikembalikan Tersedia |
| Token biru | Dipangkas: so_badge_bg #E6F1FB -> #E6F1FF. Biru lain dipertahankan karena ada di mockup (Ubah pilihan, Kas kasir, Rekap periode, ID transaksi, nama user) | colors.xml |
| Ikon | Semua vector strokeWidth 1.75 viewport 24, satu aturan, selaras mockup (1.7-1.8). Konten tampak lebih tipis dari rail karena ukuran lebih kecil; tidak diubah | audit grep + p_*.png |
| Paritas 6 layar | SEBAGIAN: warna/radius/urutan sejajar. Selisih: mockup tanpa ikon SVG di render; kartu Kas HP satu tone hijau vs mockup krem/biru/putih; kartu menu 3 kolom vs 2; Pengaturan vs Setting; data dev vs sampel | p_*.png vs mk_*.png |
Koreksi: pembacaan vision "Riwayat terpotong jadi Riwa" salah; bounds judul 448,226-615,312 utuh.

| Antrean kosong di staging | Penanda sync dari server dev ditolak 409 CURSOR_EXPIRED, pull berhenti. Fix: SyncEngine.pull reset dan bootstrap ulang. Bukti: A-01 Nasi ayam Lunas tampil di Antrean HP setelah pasang ulang (stg16.png) | SyncEngine.kt

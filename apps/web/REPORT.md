# Laporan T022 web pelanggan

Dijalankan pada 4 November 2026 dari direktori `apps/web/`.

| Perintah | Hasil |
| --- | --- |
| `pnpm typecheck` | Lulus, tanpa diagnostik TypeScript. |
| `pnpm test` | Lulus, 4 berkas dan 7 tes. |
| `pnpm build` | Lulus, 11 modul dibangun. |

Alur `#/t/{qr_token}` memvalidasi konteks meja sebelum menampilkan menu; `#/` dan token tidak valid menampilkan arahan untuk menghubungi staf. Katalog memiliki kategori, pencarian, status habis, harga Rupiah, skeleton, retry, dan banner pemesanan tutup. Keranjang dasar menggabungkan item dengan pilihan dan catatan yang sama serta menghitung total dan kuantitas.

Mode pengembangan: jalankan dengan `VITE_USE_MOCKS=1 pnpm dev`, lalu buka `#/t/demo`. Token `invalid` dan `inactive` menghasilkan galat mock. Mock menampilkan status pemesanan tutup. URL API baku adalah `http://localhost:8080/api/v1`, dapat diubah melalui `VITE_API_URL`.

Kontrak endpoint pelanggan belum tersedia di `apps/server` saat pengerjaan. Klien mengasumsikan respons `{ table }`, `{ categories, items }`, dan `{ ordering_open, message? }` sesuai tipe di `src/lib/api.ts`; integrasi perlu dicocokkan ketika endpoint server selesai. Item dengan grup opsi belum dapat ditambahkan karena pemilih opsi adalah lingkup T030. Vite memberi peringatan bahwa Node 22.11.0 lebih lama dari versi yang didukung; build tetap lulus.

## QA integrasi web↔server nyata (5 Nov 2026)

Lingkungan: server `go run` (DEV_SEED=1, STATE_FILE) di :8080; web `pnpm dev` :5173
(proxy /api → 8080). QA browser otomatis: desktop 1280px + mobile 390x844.

Ditemukan & diperbaiki:
1. vite proxy default menunjuk 8069 (salah) → kini `VITE_PROXY_TARGET` default 8080.
2. `GET /customer/orders` 401 (belum ada sesi pelanggan) ditampilkan sebagai
   "Koneksi terganggu" → kini 401 = list kosong tanpa banner koneksi.
3. Menu tanpa grup opsi: server kirim `option_group_ids: null` → crash
   `Cannot read properties of null (reading 'map')`. Fix dua sisi: server selalu
   kirim array kosong; klien null-safe.
4. Item dengan grup opsi tidak bisa dipesan (tombol disabled, sisa T030) →
   pemilih opsi (bottom sheet mobile / dialog desktop): radio per grup, default
   opsi pertama untuk grup wajib, harga opsi masuk unit price, opsi terkirim
   sebagai option_ids di pesanan.
5. `POST /staff/orders/{id}/verify-qris` hanya terima UUID → kasir ketik kode
   P-0000x kini diterima (fallback by code); test regression ditambah.

Alur terverifikasi live (bukti: log server + state.json):
QR meja → konfirmasi meja → menu → tambah item polos + item ber-opsi (Gula) →
keranjang (qty, makan di tempat/bawa pulang + biaya) → kirim → P-00002 dengan
countdown 15 menit → "Saya sudah bayar" → verifikasi kasir by code → status
pelanggan otomatis jadi "Pembayaran berhasil, Nomor antrean: 2" via poll 3 dtk.
Layout mobile: tanpa overflow-x; sheet opsi usable; halaman error QR salah dan
root tanpa token menampilkan pesan hubungi staf. Persistensi STATE_FILE terbukti
lintas restart server (pesanan P-00001 selamat).

```
$ pnpm typecheck && pnpm test && pnpm build
Tests 15 passed (15); build ok
$ go test -count=1 ./... ; go test -race ./internal/httpapi ./internal/store
ok (semua)
```

Sisa: UI kasir Android (verifikasi menunggu HP fisik); halaman riwayat pelanggan
5 jam sudah via Pesanan Saya.

## T030 fondasi klien web

- `lib/` dipecah: `routes.ts`, `persistence.ts`, `polling.ts`, `money.ts`, `parse.ts`. `api.ts` hanya klien HTTP.
- Mutasi mengirim `X-CSRF-Token` (diambil dari `/customer/csrf-token`, di-cache, 403 diulang sekali dengan token baru). Pembuatan order mengirim `Idempotency-Key` sama dengan `order_id`, wajib sejak T021.
- Respons divalidasi manual tanpa dependensi: field wajib salah tipe jadi `ParseError`, status asing jadi `unknown`, daftar `null` jadi kosong.
- Polling tidak tumpang tindih. Storage rusak atau diblokir tidak menjatuhkan halaman.
- `MenuPage` dan `app.tsx` disambung ke fondasi. Pemecahan halaman dan UI menyusul di T031 sampai T035.
- Tes: `foundation.test.ts` (6) + tes lama, total 21 hijau, `tsc --noEmit` bersih.

## T031 design token dan shell responsif

- `tokens.css`: token warna, spasi, radius, touch 44 px, safe area sesuai tech-spec 9.3. Nunito latin WOFF2 self-hosted di `public/fonts` (lisensi OFL disertakan), fallback `ui-rounded, system-ui`.
- `app.css`: shell maksimum 412 px, `100dvh`, safe area, `focus-visible`, reduced motion, target sentuh 44 px, breakpoint tinggi pendek. Halaman lama ikut ter-restyle lewat token.
- `components/State.tsx`: `Loading`, `ErrorState`, `EmptyState`, dipakai `MenuPage`.
- Tes: kontras 13 pasangan token ≥ 4.5 (WCAG AA), cek CSS dasar, primitive. Total 36 tes hijau, `tsc` dan build bersih.
- Browser nyata (Chrome for Testing, `scripts/viewport-check.mjs`, API dimock): 320, 360, 390, 412 px tanpa overflow horizontal, semua tombol dan input ≥ 44 px, fokus keyboard terlihat.
- Belum: Safari iPhone dan Chrome Android fisik, serta LCP/INP/CLS (T036). Hanya font latin, aksara lain jatuh ke fallback.

## T032 home, meja, katalog

- QR tidak valid atau meja nonaktif menampilkan error aman dengan arahan staf, tanpa meja contoh dan tanpa menu. Gangguan koneksi dibedakan dari QR salah.
- Konfirmasi meja disimpan per token di sesi tab, jadi tidak diulang saat pindah halaman atau reload. Home memuat status penerimaan pesanan dan tautan Pesanan Saya bila ada pesanan.
- Katalog: foto dari `image_url` dengan fallback bila kosong atau gagal dimuat, deskripsi, item habis ditandai dan tombolnya nonaktif, kategori memakai `aria-pressed`.
- Katalog kosong dibedakan dari filter tanpa hasil. Filter punya tombol Reset. Pencarian dan kategori tidak menyentuh keranjang.
- Tes: `Catalog.test.tsx` (6) + tes lama disesuaikan (konfirmasi kini bertahan, fixture membawa deskripsi dan foto). Total 42 hijau, `tsc` dan build bersih. Matriks browser 320 sampai 412 px tetap lolos.
- Belum: tampilan foto asli dari server (tes memakai URL palsu), Safari/Android fisik (T036).

## T033 option sheet dan keranjang

- Option sheet: radio untuk max 1, checkbox untuk multi dengan batas max, wajib sesuai min, catatan dan jumlah. Memakai `<dialog>` native (focus trap, Escape, fokus kembali ke pemicu). Konfirmasi hapus item memakai dialog yang sama.
- Keranjang: ubah jumlah, catatan per baris, hapus dengan konfirmasi, kurangi di jumlah 1 meminta konfirmasi. Draf disimpan di sessionStorage berenvelope versi, versi asing atau rusak dibuang dengan pemberitahuan.
- Batas jumlah 99 dan catatan 200 karakter kini ditegakkan server (`INVALID_INPUT`) dan klien. Sebelumnya server tanpa batas jumlah dan catatan 500.
- Biaya bawa pulang: sebelumnya server pelanggan memakai konstanta 2000 sedangkan kasir memakai `cash_settings`. Kini keduanya membaca `cash_settings`, dan `GET /customer/service-status` mengirim `takeaway_fee_rp` yang dipakai web. Status dibaca tanpa kunci baris (`ReadSettings`) karena dipoll.
- Tes: server (fee dinamis, batas atas dan tepat di batas), web 47 hijau (`Cart.test.tsx`). Matriks viewport lolos.
- Android: baca `takeaway_fee_rp` dari service-status, jangan hardcode 2000.
- Belum: uji dialog di Safari iOS, server nyata.

## T034 checkout dan QRIS pelanggan

- Server: QRIS resmi dari env `QRIS_MERCHANT_NAME` + `QRIS_IMAGE_FILE` (dibaca sekali saat start). Respons order, detail, dan submission memuat `payment_instructions {merchant_name, qr_url}`; gambar di `GET /api/v1/customer/qris-image`. Tanpa konfigurasi atau file hilang: instruksi `null`, gambar 404, web mengarahkan ke kasir dengan kode order. Env baru ada di `ops/ubuntu/thekujie.env.example` dan `ops/DEPLOY.md`.
- Halaman bayar: nominal dominan, QR dan nama penerima dari server, Simpan QRIS (link download), countdown, akordeon cara bayar, rincian pesanan dan biaya takeaway, Saya sudah bayar.
- Countdown memakai jam server (`meta.server_time` tiap respons, selisih disimpan), jadi tidak meleset oleh jam perangkat dan benar setelah reload.
- Satu pesanan: klik ganda dijaga ref sinkron, ID pending disimpan di sessionStorage (reload lanjut ID sama), hasil belum pasti memanggil `GET /submissions/{id}` dulu (ada = pakai, `not_found` = kirim ulang ID sama), tab kedua yang kena `ACTIVE_UNPAID_ORDER` melanjutkan pesanan yang ada. Keranjang dikosongkan setelah order terbentuk.
- Klaim terputus tidak disebut gagal atau sukses, status resmi dicek. Menunggu verifikasi tanpa antrean atau label lunas. Kedaluwarsa tanpa QR dan tombol bayar, dengan "Sudah terlanjur bayar?" plus kode untuk kasir.
- Tes: server 2 (instruksi di tiga endpoint, tanpa konfigurasi), web 58 hijau (`Payment.test.tsx` 10). Tes retry lama di `Orders.test.tsx` disesuaikan: kini ada cek submission.
- Android: pakai `payment_instructions` dan `/submissions/{id}` yang sama.
- Belum: simpan QR di Safari iOS (atribut download bisa membuka gambar, bukan menyimpan), server dan QR asli, aksesibilitas dengan pembaca layar.

## T035 Pesanan Saya dan detail

- Satu tempat penerjemah status (`lib/orderView.ts`): enum server jadi kalimat pelanggan, enum asing jadi "Status belum dikenali". Tidak ada panel dapur/bar.
- Kartu: kode, antrean bila ada, status bayar, status pesanan, aksi sesuai status. Selesai hanya bila semua grup sudah diserahkan menurut server.
- Detail: antrean, status, refund sebagai kalimat (diproses / sudah dikembalikan), struk (metode, waktu, nominal) dari `GET /orders/{id}/receipt`, hanya diminta setelah pembayaran sah.
- Parser menerima `completed` dan `late_arrival`, ditambah `fulfillment`, `refund`, `receipt`.
- Akses browser lain ditolak sudah dijaga server (detail dan struk 404, tes lama T021). Reload memakai daftar dari server.
- Tes: `OrderView.test.tsx` 17 (matriks status, selesai parsial, tanpa enum mentah, aksi, struk, refund). Total web 75.
- Perbaikan tes: `tokens.test.ts` gagal sebelumnya (`readFileSync` tidak ada di jsdom, terlewat saat T031 karena output terfilter), kini `@vitest-environment node`.
- Belum: pesan beda "pelanggan offline" vs "kasir tidak terhubung" di daftar (hanya banner koneksi yang ada), uji perangkat fisik.

## T036 QA nyata dan performance gate

- Klien web dijalankan lawan server Go dan PostgreSQL asli (60 menu, `scripts/perf-seed.sql`), bukan fetch palsu. Skrip `scripts/perf-check.mjs` mengukur LCP, CLS, INP di Chromium 390px dengan Slow 4G + CPU 4x (5 kali), lalu alur penuh: pilih opsi, keranjang, kirim saat offline, kirim ulang, halaman bayar, reload, Pesanan Saya, Escape menutup sheet, fokus keyboard, tanpa galat konsol.
- Hasil terburuk dari 5 kali throttled: LCP 1,1 dtk, CLS 0, INP 136 ms (batas 2,5 dtk, 0,1, 200 ms). Bundle awal gzip: JS 16 KB, CSS 2 KB.
- Bug nyata yang hanya muncul lawan server asli (lolos dari semua tes fetch palsu):
  1. Server: jalur baca pesanan tidak memuat `checkout_*`, jadi daftar dan detail selalu berbatas nol dan web menganggap semua pesanan belum bayar sudah kedaluwarsa ("Pesan ulang"). Diperbaiki di `postgres/query.go`, tes regresi `TestCustomerReadsCarryCheckoutDeadline`.
  2. Web: `createSession` meminta CSRF dulu padahal belum ada cookie sesi (401), jadi kirim pesanan pertama selalu gagal. Sesi kini dibuat langsung, dan cek `submission` yang 401 dianggap belum ada pesanan. Tes regresi di `foundation.test.ts`.
- Catatan: tes server menghapus isi DB test, jalankan ulang `perf-seed.sql` sebelum `perf-check.mjs`.
- Belum: Safari iPhone dan Chrome Android fisik, foto katalog asli, QR asli (QRIS belum dikonfigurasi di uji ini, jalur "hubungi kasir" yang teruji), pembaca layar.

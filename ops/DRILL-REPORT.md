# Laporan drill ops dan E2E lokal (14 Nov 2026)

Mesin dev macOS. Semua rahasia palsu atau sementara, di `~/.hermes/cache/scratch/ops1/` (bukan repo). Tidak menyentuh server dev 8081 atau DB `thekujie_dev` (hanya dibaca lewat `pg_dump`).

## Batas bukti (baca dulu)
BUKAN bukti nyata: GDrive asli (rclone backend `local` sebagai pengganti), bot Telegram asli, Apps Script/Sheets asli, host Ubuntu, systemd timer, Caddy/TLS (`caddy` dan `systemd-analyze` tidak ada di mesin ini), data produksi, HP, printer. RTO 30 menit tidak terbukti: dataset 150 KB.

## Lingkungan
`pg_dump`/`psql` 16 (`/Library/PostgreSQL/16/bin`), `age` dan `rclone` (`/opt/homebrew/bin`). Postgres scratch terpisah: `initdb -D drill/../pg`, port 55432, DB `thekujie_drill` (diisi dari `pg_dump -Fc` dev: 0,53 dtk) dan `thekujie_restore` (kosong). Kunci age dibuat `age-keygen` di scratch. Remote rclone `drilllocal` (type local).

## 1. Backup nyata (T072)
`ops backup` dengan `DATABASE_URL=...thekujie_drill BACKUP_DIR MEDIA_DIR AGE_RECIPIENTS=<pub> OFFSITE_REMOTE=drilllocal:<dir>`: 1,17 dtk. Hasil: `.dump` 150.824 B, `.dump.age` 151.056 B, `.media.tar.gz` 8.231 B + `.age`, manifest JSON, kedua `.age` tersalin ke remote dan checksum SHA-256 remote cocok (kode `Offsite` menolak bila beda). Schema version 16, 44 tabel.

## 2. Restore drill (T072)
- Ambil `.age` dari remote, `age -d`, `shasum -a 256` cocok manifest (dump `33b9f105...`, media `46ffe5ee...`).
- `ops restore` ke `thekujie_restore` + `RESTORE_MEDIA_DIR`: **0,229 dtk**, sync epoch baru dibuat.
- `ops reconcile`: exit 0, `differences` kosong, source == restored.
- Hitungan dan md5 isi baris (drill vs restore): orders 43/43, payments 25/25, order_items 45/45, menu_items 6/6, md5 sama semua. Uang: payments_rp 584000, ledger_in 4238000, ledger_out 27000, refunds 18000 sama. `diff -r` media identik.
- Negatif: dump diubah 1 byte, `ops verify` gagal `checksum mismatch`, exit 1.
- RTO: 0,23 dtk restore + 0,5 dtk dump untuk 150 KB. Tidak ekstrapolasi ke produksi.

## 3. Integrasi tiruan (T071)
Server python lokal (`drill/mock.py`, 127.0.0.1:55999) menggantikan Telegram dan Sheets. `bin/worker` dengan `TELEGRAM_CHAT_ID=FAKE_CHAT`.
- Job `sheets.export` (id `sheets:S1`): sekali POST, header `Idempotency-Key: S1`, JSON `{"session_id":"S1","report":{...}}`, status `done`.
- Job `telegram.alert`: tiruan membalas 500 -> job `retry` attempts 1, 2 (backoff nyata) -> setelah tiruan sehat dan `available_at` dimajukan: attempts 3, 200, status `done`. Payload `{"chat_id":"FAKE_CHAT","text":"The Kujie GANGGUAN: drill — uji lokal"}`. Backoff tidak menggandakan efek (satu sukses).
- `ops/ubuntu/monitor.sh`: satu GANGGUAN saat mati (dua run berturut = satu pesan), satu PULIH saat hidup, run kedua hidup diam. **Bug ditemukan dan diperbaiki**: `|| echo 000` menghasilkan kode `000000` di teks alert; sekarang `000`.

## 4. E2E web+server (T081), `apps/web/e2e/run.sh`
Server uji port 18086, web 15186, metrics 19096, DB `thekujie_test`.
- Run asli sebelum perubahan: 2x berurutan, keduanya `SEMUA LULUS` exit 0 (`ops1/e2e_run1.txt`, `e2e_run2.txt`).
- Skenario baru di `e2e.mjs`: (7) ACK hilang (aksi staf `action_id` sama dikirim 2x: efek sekali, versi naik 1); restart server uji di tengah sesi (server naik lagi 2033 ms, token staf lama masih berlaku, pesanan tetap, kirim ulang pesanan idempoten kode sama, klaim + verifikasi pasca-restart 200, tidak ada pesanan ganda, ACK lama dikirim ulang pasca-restart tanpa efek ganda); (8) backup -> verify -> restore ke DB lain (opsional, `RESTORE_DATABASE_URL`) -> reconcile nol selisih, hitungan order/payment dan uang sama.
- `run.sh` kini memberi PID server uji ke e2e (`SERVER_PID`, `SERVER_BIN`); hanya mematikan server uji sendiri.
- Run akhir 2x berurutan dengan restore: `SEMUA LULUS`, 47 PASS, 0 FAIL (`ops1/e2e_new7.txt`, `e2e_new8.txt`). Dua kegagalan awal murni bug skrip uji (endpoint daftar salah, pesanan belum dibayar); diperbaiki di skrip.
- Offline web: tidak ada skenario baru (offline PWA bukan bagian kontrak web; offline adalah jalur Android). Belum diuji.
- BLOCKER: UAT fisik browser/HP/printer; skenario Android (revoked user, changed master di perangkat, offline outbox).

## 5. T095 (FR120..FR124)
- Jalur admin unggah QRIS ada: `POST /staff/settings/qris` (admin saja, kasir 403), `GET` pratinjau; checkout web membaca gambar aktif; audit `settings.set_qris`.
- Acceptance: `TestM8AcceptanceQRISImage`, `TestQRISSettingAdminUploadCheckoutAndFallback`, `TestQRISEnvIsFallbackOnlyWhileTableEmpty` dan seluruh `TestM8Acceptance*` lulus pada `thekujie_test` (`go test -p 1 -run 'M8Acceptance|QRIS'`, ok 3,65 dtk). Celah tes: tidak ada.
- Dev `qris_settings`: 0 baris, jadi data produksi tidak bisa disimpulkan dari sini.
- Opsi fallback env `QRIS_IMAGE_FILE`/`QRIS_MERCHANT_NAME` (`server.go:60`, `loadQRIS`):
  A. Pertahankan (saat ini; tanpa risiko, satu cabang kode ekstra).
  B. Hapus setelah admin produksi unggah QRIS dan `select count(*) from qris_settings` = 1. Sebelum itu menghapus membuat halaman bayar mengarah ke kasir.
  Rekomendasi: A sampai Wildan konfirmasi unggahan produksi, lalu B (ikut rollback di T095). Tidak dihapus.

## 6. T082, T083, T073
- T082: `ops/CANARY.md` diberi status nyata; tidak ada butir `[x]`. Usulan canary satu toko (satu perangkat, satu jam observasi, tanpa persentase) menunggu keputusan Wildan.
- T083: Belum. Syarat: T082 selesai, satu siklus kompatibilitas Android bersih, sign-off Wildan, lalu gate penuh + E2E + restore drill ulang.
- T073: kode ada; blocker host Ubuntu bersih, `caddy validate`, `systemd-analyze verify`, TLS, timer.

## Yang Wildan harus sediakan
Staging/host Ubuntu; remote rclone GDrive + kunci age produksi (hanya public key di env); bot Telegram dan Apps Script untuk uji asli; HP + printer ECO80BT untuk UAT; keputusan canary; konfirmasi unggahan QRIS produksi.

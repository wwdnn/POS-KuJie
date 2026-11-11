# Deployment The Kujie (Ubuntu, systemd, Caddy)

Target: Ubuntu 2 vCPU / 2 GB, PostgreSQL lokal, tanpa container. Build di mesin dev/CI, host hanya menerima tarball.

## 1. Build rilis (mesin dev/CI)
```sh
VERSION=v1.0.0 GOARCH=amd64 ops/ubuntu/build-release.sh
```
Hasil `dist/thekujie-<versi>-linux-<arch>.tar.gz` + `.sha256`. Isi: `bin/{server,worker,ops,monitor.sh,sbom.json}`, `web/`, `caddy/Caddyfile`, `systemd/*`, `VERSION`, `SHA256SUMS`. SBOM = daftar modul Go dari `go list -m -json all`. `/version` melaporkan `build` sesuai `VERSION`.

## 2. Instal pertama (host, root)
1. Pasang PostgreSQL, Caddy, `age`, `rclone`. Buat database dan role `thekujie`.
2. `ops/ubuntu/install.sh install <tarball>` membuat user `thekujie`, folder, unit, Caddyfile (divalidasi dulu), symlink `current`.
3. Salin `ops/ubuntu/thekujie.env.example` ke `/etc/thekujie/thekujie.env` (root:thekujie, 0640), isi rahasia (`DATABASE_URL`, `CURSOR_SECRET` wajib; tanpa itu cursor lama jadi 400 setelah restart). Set `THEKUJIE_DOMAIN` untuk Caddy. `QRIS_IMAGE_FILE`/`QRIS_MERCHANT_NAME` hanya cadangan: dipakai selama tabel `qris_settings` kosong. Admin mengganti QRIS dari aplikasi (tanpa restart); unggahan itu mengalahkan env. `PUBLIC_BASE_URL` WAJIB (origin http(s) tanpa path; server gagal start bila kosong di production) agar QR meja yang dicetak memakai domain publik.
4. `install.sh` lagi atau `systemctl enable --now thekujie-api thekujie-worker thekujie-backup.timer thekujie-monitor.timer`.

## 3. Update dan rollback
- `install.sh update <tarball>`: cek checksum tarball dan isi, validasi Caddyfile, ganti symlink `current` atomik, restart, smoke (`/readyz` 200 dan `/version` = versi baru). Smoke gagal: otomatis kembali ke rilis sebelumnya.
- `install.sh rollback`: pindah ke rilis `previous`.
- Migrasi hanya maju dan aditif, jadi biner lama tetap jalan. Bila migrasi tidak kompatibel, perbaiki ke depan, jangan rollback.
- Simpan N dan N-1 minimal satu siklus Android.

## 4. Backup 00:00 WIB
`thekujie-backup.timer` menjalankan `ops backup`: dump PostgreSQL, arsip `MEDIA_DIR` (`.media.tar.gz`), keduanya di manifest dengan SHA-256, dienkripsi `age` (`AGE_RECIPIENTS`), disalin offsite `rclone` (`OFFSITE_REMOTE`) dan diverifikasi checksum remote. Retensi lokal 30 hari, yang terbaru tidak pernah dihapus.
Restore: `RESTORE_DATABASE_URL` (database kosong) dan `RESTORE_MEDIA_DIR` (folder kosong/belum ada), `ops restore <berkas.dump>`; sync epoch diganti. Latihan: `ops reconcile`.

## 5. Pemantauan
`thekujie-monitor.timer` tiap 5 menit menjalankan `monitor.sh`; alert Telegram hanya saat transisi mati/pulih.

## 6. Uji
`ops/ubuntu/test-install.sh a.tar.gz b.tar.gz` melatih update, rollback otomatis saat smoke gagal, tolak rilis ganda dan tarball rusak, tanpa root. Uji TLS, `caddy validate`, `systemd-analyze verify` dan host bersih dijalankan di staging Ubuntu.

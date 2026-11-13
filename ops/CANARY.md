# Checklist rollout canary (T082)

Acuan: `docs/tech-spec.md` 17.1 sampai 17.3. Cara deploy/rollback: `ops/DEPLOY.md`. Centang tiap butir dengan bukti (perintah, tangkapan, atau tautan log), tulis waktu dan penanggung jawab. Satu butir gagal = berhenti, lihat bagian Berhenti dan rollback.

## 0. Prasyarat (blokir bila belum)
- [ ] T081 lulus: `apps/web/e2e/run.sh` hijau dan skenario HP (browser/perangkat/printer) UAT fisik tercatat.
- [ ] Gate hijau: `make lint`, `make test`, web `vitest`, `tsc`, `build`, `perf-check` (LCP/CLS/INP dalam budget).
- [ ] Drill backup + restore lulus: `ops backup`, `ops restore`, `ops reconcile` tanpa selisih.
- [ ] Disk cukup, `HTTPS`, secret (`DATABASE_URL`, `CURSOR_SECRET`, `PUBLIC_BASE_URL`) terisi, tanpa `DEV_SEED`.
- [ ] Artefak N dan N-1 ada: web+server tarball (`ops/ubuntu/build-release.sh`, `.sha256` cocok), APK N-1 tersimpan.

## 1. Staging (menyerupai production)
- [ ] `install.sh update <tarball>` di staging: smoke `/readyz` 200, `/version` = versi baru.
- [ ] E2E dan soak delapan jam lulus; `ops/ubuntu/test-install.sh` (update, rollback otomatis, tarball rusak) lulus.
- [ ] Alert monitor (`thekujie-monitor.timer`) diuji: transisi mati dan pulih sampai Telegram.

## 2. Maintenance production
- [ ] Umumkan jendela; stop orders (`session.stop_orders`), selesaikan transaksi aktif, tutup/serahkan sesi.
- [ ] Backup terverifikasi (checksum lokal + offsite), catat nama berkas dan hitungan baris order/payment/kas sebagai baseline.
- [ ] Migrasi PostgreSQL lewat `install.sh update`; fitur baru default off.
- [ ] Smoke read-only: `/healthz`, `/readyz`, `/version`, katalog, daftar order; hitungan baris sama dengan baseline.

## 3. Admin internal lalu satu kasir
- [ ] Admin internal: login, buka sesi, satu penjualan tunai dan satu QRIS, cetak, tutup. Rekonsiliasi kas nol selisih.
- [ ] Satu kasir satu sesi penuh dengan pengawasan. Sign-off kasir: ____

## 4. Web UI v2 (assignment sticky per sesi)
- [ ] 10% sesi baru, observasi 30 menit; dashboard dan log bersih.
- [ ] 50%, observasi dua jam.
- [ ] 100%.
- Catatan audit: repo belum punya mekanisme persentase/sticky (tidak ada flag di `apps/web/src` atau server). Putuskan sebelum rollout: split di Caddy (cookie sticky) atau tambah flag baca-saja. Flag hanya mematikan UI/baca baru, bukan jalur mutasi ganda.

## 5. Android
- [ ] Satu perangkat satu sesi (printer ECO80BT nyata, notifikasi pesanan, offline/restart).
- [ ] 25% perangkat satu hari.
- [ ] Seluruh perangkat.

## 6. Observasi 24 jam
- [ ] Jangan hapus flag atau artefak N-1 sebelum 24 jam bersih (T083 menunggu siklus kompatibilitas).
- [ ] Rekonsiliasi akhir order/payment/kas: nol selisih tak terjelaskan.
- [ ] Sign-off staf (kasir + admin): ____

## Pantau selama rollout
| Sinyal | Sumber | Batas berhenti |
|---|---|---|
| Readiness | `/readyz`, monitor.sh | gagal lebih dari 2 menit |
| 5xx | `thekujie_http_requests_total` (loopback `METRICS_PORT`) | lebih dari 1% selama 5 menit |
| Latensi mutasi | metrics | p99 lebih dari 1 detik selama 10 menit |
| Sync | metrics sync | oldest lebih dari 5 menit; conflict/rejected tak terduga lebih dari 1% |
| Rekonsiliasi | `ops reconcile` | selisih tak terjelaskan |
| Crash/ANR, print unknown | Android log, riwayat cetak | crash/ANR canary, unknown tanpa recovery |
| Web vitals | `apps/web/scripts/perf-check.mjs` | melampaui budget lebih dari 20% |
| Data | hitungan order/payment/antrean/kas/refund/print | kehilangan atau duplikasi apa pun |
| Keamanan | log, audit | auth bypass, kebocoran order, CSRF, secret terbuka, cleartext |

## Berhenti dan rollback (tech-spec 17.3)
1. Stop orders. Jangan ubah atau hapus transaksi.
2. Schema kompatibel: `install.sh rollback` (symlink ke rilis sebelumnya), verifikasi `/readyz`, `/version`, hitungan, login, baca order, total kas.
3. Binary lama tak bisa baca schema baru: jangan downgrade, forward fix.
4. Restore backup hanya keputusan bencana (membuang transaksi setelah RPO).
5. Android: hentikan distribusi, matikan fitur dari server; downgrade APK hanya bila DB dan outbox aman.
6. Setelah itu: rekonsiliasi order/payment/kas, simpan audit, timeline, akar masalah, bukti tidak ada data hilang.

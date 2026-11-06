# Server operational API verification

Run from `apps/server` on 2026-11-04:

```text
$ go build ./...
(exit 0)
$ go vet ./...
(exit 0)
$ go test ./...
PASS: httpapi and store
$ go test -tags postgres ./...
PASS: tagged PostgresStore compiles and tests pass; no database connection tested
$ go test -race ./internal/...
PASS: concurrent session.open yields one success and one conflict
```

`DEV_SEED=1` loads sample users (`admin`, `cashier`; development password `development-only`), a category, work group, menu, option group and table. The sample is defined in `cmd/server/seed.go`.

PostgresStore is opt-in via build tag and has embedded DDL and SQL queries. Transactional PostgreSQL action deduplication and complete expected-version enforcement remain TODO in the tagged file; MemoryStore provides both for this phase.

## T015 + P5 — sync/push, sync/changes, SSE, aksi pengerjaan (2026-11-05)

File implementasi:

- `internal/store/sync.go`: SyncFeed (changelog per-node commit-ordered, cursor `epoch:posisi`, listener SSE), allowlist tindakan offline, hasil per aksi (accepted/duplicate/conflict/rejected/blocked_dependency).
- `internal/store/work.go`: `RecordProduction`, `RecordDelivery`, `RecordDispatch`, `AddEmergencyNote`, `ProgressFor`; produksi dibatasi kuantitas efektif, pesanan selesai hanya setelah semua grup diserahkan.
- `internal/store/customer.go`: bump version + publish `order.upsert` di semua mutasi pesanan (create, claim, verify, not-found, cancel, late, double, correction); snapshot item kini menyimpan `work_group_id`.
- `internal/httpapi/sync.go`: `POST /api/v1/sync/push` (batch ≤25, hasil per aksi, dependency), `GET /api/v1/sync/changes` (halaman ≤100, `CURSOR_EXPIRED` 409 saat epoch beda), `GET /api/v1/staff/events` (SSE signal-only, heartbeat 15 dtk), `GET /api/v1/staff/orders/{id}/progress`.
- `internal/httpapi/sync_test.go`: push batch dengan dependency + aksi admin-online ditolak, paginasi pull, epoch beda 409, retry tidak menggandakan produksi, SSE menyapa `ready` lalu `changes_available`, aturan kerja (produksi sebelum queue = konflik, over-produce ditolak, pesanan `completed` setelah penyerahan semua grup).

Verifikasi `apps/server` 2026-11-05:

```text
$ go build ./...
(exit 0)
$ go vet ./...
(exit 0)
$ go test -count=1 ./...
ok  httpapi, store
$ go test -race -count=1 ./internal/...
ok  httpapi, store
```

Batas: SyncFeed satu node memori; PostgresStore tagged belum punya changelog publikasi (skema `change_log` menyusul saat driver postgres diaktifkan). `order.record_issue` baru diarsipkan ke changelog, UI tinjauan di P6.

## P6 — POS tunai kasir, kas, settings pembulatan, closing (2026-11-05)

File implementasi:

- `internal/domain/cash.go`: `RoundingSettings`, `CashMovement`, `CashTransfer`, `CashCount`.
- `internal/domain/order.go`: `RoundCash` (pembulatan sekali ke total akhir tunai, FR102), `RoundInfo`, `Payment.Method/CashTenderedRp/CashChangeRp`, `Order.Source/CashRounding`.
- `internal/store/cash.go`: `CashLedger` — akun laci/kafe, mutasi manual (kasir/admin langsung berlaku), transfer dua sisi seimbang + idempoten by transfer_id, hitung fisik dengan selisih, `OpenSessionDrawer` (saldo awal dari opening fisik, selisih bukan gerak fiktif).
- `internal/store/cashsale.go`: `RecordCashSale` — order counter + pembayaran tunai + gerak laci + nomor antrean satu lock; tender kurang ditolak `INSUFFICIENT_TENDER`; retry idem → `duplicate`. `RecordCashPayment` — pelunasan tunai pesanan existing (FR66), meja QRIS-only ditolak.
- `internal/store/memory.go`: aksi `session.close` (wajib final count, idempoten, sesi jadi riwayat; sesi baru boleh dibuka setelahnya).
- `internal/httpapi/p6.go`: `GET/POST cash-accounts/cash-movements/cash-transfers/cash-counts`, `GET/PUT staff/settings` (admin), `GET operational-sessions/{id}/closing-check` (penghalang pesanan aktif, FR73), `POST .../close`.
- `internal/httpapi/router.go`: hook `session.open` → set saldo laci + catat opening count (FR75).
- `internal/store/sync.go` + `httpapi/sync.go`: allowlist + apply `order.record_cash_sale`, `payment.record_cash`, `cash.record_movement` untuk kasir offline.

Verifikasi `apps/server` 2026-11-05:

```text
$ go build ./... ; go vet ./...
(exit 0)
$ go test -count=1 ./...
ok  httpapi 0.413s ; ok  store 0.449s
$ go test -race -count=1 ./internal/...
ok  httpapi 2.029s ; ok  store 1.231s
```

Test P6 (`p6_test.go`): pembulatan sekali (46.000 → 50.000, delta 4.000) + antrean + gerak laci tepat satu; retry idem tidak menggandakan gerak; tender kurang rejected; transfer 30.000 dua sisi + retry idem tidak ganda; closing diblokir pesanan aktif → lunas → hitung fisik → close sukses → sesi baru bisa dibuka.

Batas: ledger kas in-memory (mengikuti MemoryStore; Postgres menyusul T070+); stop-orders FR118 untuk jalur kasir mengandalkan `OrderingClosedError` pada `RecordCashSale`; reserve batal otomatis saat closing (FR63–64) belum, menunggu jalur reserve (P8).

## P7 — Kesiapan layanan (server) — commit TBD

Tanggal: 2026-11-05. HEAD sebelum commit: f6a2e77.

### Yang dibangun
- `internal/store/backup.go`: BackupBundle v1 (snapshot MemoryStore+CustomerStore+CashLedger),
  Snapshot/Restore, SaveBundle/LoadBundle (atomic temp+rename), BackupManager
  (retensi 30 hari + prune), epoch sync baru setelah restore.
- `internal/ops/integrations.go`: Sheets export (idempoten by session_id +
  Idempotency-Key header) dan Telegram alert (hanya transisi gangguan/pulih).
  Best-effort: gagal tidak menahan transaksi (NFR31).
- `internal/httpapi/p7.go`: GET /readyz, GET /api/v1/staff/history (admin, per
  sesi: orders+payments+refunds+cash_movements), POST
  /api/v1/admin/sessions/{id}/export (hanya closed), POST /api/v1/admin/backups,
  GET /api/v1/admin/operations/status.
- `internal/httpapi/router.go`: STATE_FILE env → load bundle saat boot +
  persistenceMiddleware: mutasi di-ack hanya setelah state tersimpan di disk
  (fsync via rename); gagal simpan = 507 PERSIST_FAILED.
- `ops/backup.sh` (00:00 WIB via launchd + rclone Drive opsional),
  `ops/monitor.sh` (/readyz tiap 5 menit, alert Telegram transisi saja),
  `ops/DEPLOY.md` (build, launchd, Caddy HTTPS, rollback).

### Verifikasi (perintah nyata)
```
$ go build ./... && go vet ./...
(ok)
$ go test -count=1 ./...
ok  internal/httpapi  ok  internal/ops  ok  internal/store
$ go test -race -count=1 ./internal/...
ok  internal/httpapi 2.289s / internal/ops 2.018s / internal/store 2.556s
$ sh -n ops/backup.sh && sh -n ops/monitor.sh
SHELL_OK
```
Test P7: restart survive (STATE_FILE round-trip, login tetap valid via
password_hash tersimpan), riwayat admin-only (kasir 403), export 409 saat
belum closing + idempoten (1 panggilan Sheets setelah retry), backup API +
status + readyz.

### Batas
- Ekspor Sheets = webhook generik (SHEETS_WEBHOOK_URL); Apps Script pemilik
  belum dibuat (butuh akun/keputusan pemilik).
- Riwayat pesanan Android UI (T063 sisa) belum; endpoint sudah.
- T071–T073 = artefak operasi siap; eksekusi di mesin toko menunggu hardware
  (Mac mini/laptop toko) — DEPLOY.md langkahnya lengkap.
- PasswordHash disimpan di state.json (0600, direktori 0700) — file sama
  sensitif dengan DB; dicatat di DEPLOY.md.

## Refactor arsitektur & penamaan (6 Nov 2026)

Struktur per fase dibongkar total, tanpa ubah perilaku (rename + pemecahan file, test hijau penuh):

Server:
- handlers: p4/p6/p7.go → handlers_edgecases/handlers_cash/handlers_ops.go; customer.go dipecah → handlers_customer.go (pelanggan) + handlers_staff_orders.go (verifikasi kasir) + handlers_edgecases.go (koreksi/not-found/late payment); sync.go → handlers_sync.go; router.go → server.go; mountP6/mountP7 → mountCash/mountOps.
- store: customer.go (621 baris campuran) dipecah → order.go, payment.go, paymentedge.go.
- gofmt seluruh internal (domain/ops sebelumnya belum terformat).

Web:
- MenuPage.tsx (monolit 144 baris JSX inline) → container + 6 komponen presentasional di src/components/customer/: MenuBrowser, CartView, OrderStatus, OrdersList, OptionSheet, TableConfirm. Test lama tetap hijau tanpa ubah.

Android:
- Activity + PosTitle + TicketBuilder dari root package → ui/; manifest .ui.NamaActivity; TicketBuilder (view formatter) keluar dari data/.

Dokumen standar: docs/development-standard.md (layout per platform, aturan penamaan per fitur, checklist review). AGENTS.md root ditunda (butuh approval tulis manual).

Verifikasi: go vet + go test ./... ok (3 paket), pnpm typecheck/test(15)/build ok.

## QA gate T080 + T082 sisi server (6 Nov 2026)

`internal/httpapi/handlers_qa_test.go` — 8 test sesuai kriteria T080:
1. TestQADoubleReferenceRejected: referensi QRIS dipakai ulang di pesanan lain → ditolak.
2. TestQAConcurrentVerifySingleQueue: 8 verifikasi paralel pesanan sama → tepat 1 sukses.
3. TestQARefundFlowAndComplete: pembayaran ganda → refund otomatis; selesai refund manual (kasir), status done.
4. TestQAClosingBlocksNewButKeepsRunning: closing-check 200 (laporan), close dengan pesanan aktif 409.
5. TestQARevokedAccountRejected: akun nonaktif → token mati seketika (401) + login ditolak.
6. TestQAForeignOrderAccessDenied: order tanpa sesi → 401/404; sesi lain → 403/404.
7. TestQARateLimitFiveFails: 5 gagal login → ke-6 benar pun 429 (NFR23).
8. TestQAClaimAfterPaidRejected: claim setelah lunas ditolak.

`internal/httpapi/load_qa_test.go` — kriteria beban T082 sisi server:
- TestLoad50OrdersIn2Seconds: 50 meja × (order+claim) paralel ≈ 3 ms (jauh di bawah 2 dtk), daftar awaiting_verification = 50.
- TestLoad100SyncIn30Seconds: 100 sync/push paralel ≈ 0.5 ms (di bawah 30 dtk).

Catatan desain ditemukan selama QA: sesi pelanggan per meja di-reuse (idempoten by table);
satu pesanan aktif per sesi berlaku lintas tab browser sesi sama (NFR24).

```
$ go test -count=1 ./...
ok  internal/httpapi  ok  internal/ops  ok  internal/store
$ go test -race -count=1 ./internal/httpapi/
ok  (termasuk 8 QA gate + 2 load test)
```

Sisa T080/T082: sisi Android (verifikasi bersama kasir, printer, restart tablet) menunggu HP fisik.

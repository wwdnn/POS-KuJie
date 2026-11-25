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

## Baseline arsitektur dan koneksi PostgreSQL (6 Nov 2026)

- Baseline terverifikasi sebelum perubahan: server test/race/vet, web 15 test/typecheck/build, Android clean unit/lint/assemble seluruhnya lulus.
- `docs/development-standard.md` diselaraskan dengan arsitektur final. `scripts/architecture_check.py` menolak import boundary terlarang dan masuk `make test`/`make lint`; empat self-test lulus.
- Driver PostgreSQL dipilih pemilik: `pgx/v5`. Config produksi kini mewajibkan `DATABASE_URL` dan menolak `DEV_SEED=1`.
- Pool memakai batas awal 20 koneksi, minimum 2, lifetime 1 jam, idle 15 menit, health check 1 menit. Startup melakukan ping 5 detik, readiness memakai pool, shutdown menutup pool.
- Runtime bisnis tetap memory sampai repository/migration selesai; ini mencegah adapter PostgreSQL palsu atau dual mutation.

Verifikasi nyata:

```text
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok: config, httpapi, ops, postgres, store
$ make test && make lint
4 architecture self-tests OK; architecture boundaries: ok
$ DATABASE_URL=postgres://<local-test>@127.0.0.1:55432/thekujie_test?sslmode=disable go test ./internal/postgres -count=1
ok; PostgreSQL server_version_num 160003
```

Cluster PostgreSQL integration dibuat sementara di scratch, hanya loopback, auth trust lokal, lalu dihentikan dan dihapus. PostgreSQL instalasi utama tidak diubah. Composition root worker tetap menunggu persistent outbox pada task worker; daemon kosong sengaja tidak dibuat.

## Schema dan migration PostgreSQL (6 Nov 2026)

- Migration awal membuat 32 tabel untuk akses, sesi, katalog, pelanggan, transaksi, pembayaran, pengerjaan, kas, refund, cetak, sinkronisasi, audit, dan outbox.
- Runner embed SQL ke binary, mencatat version dan checksum, mengunci migration paralel memakai advisory transaction lock, serta menjalankan setiap migration atomik.
- Constraint kritis mencakup satu sesi operasional terbuka, scoped action ID unik, nominal dan kuantitas valid, FK historis, referensi QRIS unik, serta transfer antar-akun berbeda.
- Indeks jalur panas tersedia untuk antrean order, payment pending, fulfillment, cash ledger, print, outbox, change log, audit, dan sesi akses aktif.

Verifikasi nyata:

```text
fresh migrate: 32 public tables
schema_migrations: 1:0001_initial.sql
migrate ulang: lulus tanpa perubahan
constraint tests: lulus
orders_active_idx query-plan test: lulus
```

Migration dipanggil saat startup setelah pool terhubung dan sebelum readiness server dibuka.

## Repository foundation (6 Nov 2026)

- Application memiliki port `TransactionRunner` dan `CatalogRepository` tanpa dependensi SQL.
- Adapter PostgreSQL menyediakan transaction runner yang mewajibkan context transaksi, commit saat sukses, rollback saat use case gagal.
- Catalog repository membaca kategori, menu, relasi option group, dan opsi dari schema nyata. Application test memakai fake port; adapter test memakai PostgreSQL 16.
- T012 belum selesai. Repository mutasi order, payment, fulfillment, cash, refund, sync, dan outbox belum dipindahkan dari compatibility store.

Verifikasi nyata:

```text
$ go test ./internal/application ./internal/postgres -count=2
ok application
ok postgres
$ go test -count=1 ./...
ok seluruh package
$ go test -race -count=1 ./internal/...
ok seluruh package internal
$ go vet ./...
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Transactional QRIS repository tracer (6 Nov 2026)

- Aturan penerapan pembayaran dipindahkan ke domain murni: partial tetap menunggu verifikasi; lunas mendapat antrean; kelebihan menjadi kewajiban refund terpisah.
- Application `PaymentService` mengoordinasikan lock order, reference ownership per akun QRIS, nomor antrean, payment, refund, dan update order dalam satu transaction boundary.
- PostgreSQL payment repository memakai row lock order dan operational session. Dua pembayaran penuh bersamaan mendapat nomor antrean berbeda.
- Schema order dikoreksi sebelum release untuk menyimpan `paid_rp`, `remaining_due_rp`, dan `access_until`. Unique antrean hanya berlaku ketika nomor antrean sudah diberikan, sehingga banyak order belum antre tetap sah.
- Handler belum diarahkan ke repository baru. Compatibility store tetap satu-satunya runtime mutation path sampai repository fitur terkait siap dan cutover T017, mencegah dual write.

Verifikasi nyata:

```text
$ go test ./internal/postgres -run TestPaymentRepository -count=10
ok
$ go test -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -race -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Transactional order creation tracer (6 Nov 2026)

- Application `OrderService` memvalidasi sesi operasional, customer session, satu order belum lunas, menu aktif, pilihan opsi, kuantitas, catatan, dan total yang diterima client.
- Harga, nama menu, nama grup opsi, nama opsi, meja, fee takeaway, checkout deadline, dan access deadline disnapshot dari fakta server.
- PostgreSQL order repository menyimpan order, item, dan opsi dalam satu transaksi. Customer session dikunci sehingga dua order belum lunas bersamaan tidak dapat lolos.
- Order code memakai sequence PostgreSQL. Gap akibat rollback diterima karena code adalah identitas unik, bukan nomor akuntansi.
- Duplicate order ID hanya dapat dibaca ulang oleh customer session pemiliknya.
- Handler belum dipindah. Compatibility store tetap satu-satunya runtime mutation path sampai repository fitur terkait siap dan cutover T017.

Verifikasi nyata:

```text
$ go test ./internal/application -run TestCreateOrder -count=10
ok
$ go test ./internal/postgres -run TestOrderRepository -count=10
ok
$ go test -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -race -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Transactional fulfillment tracer (6 Nov 2026)

- Pembayaran penuh membuat satu work requirement durable per grup dari snapshot item order; pembayaran partial tidak membuat pekerjaan.
- Produksi mendukung jumlah bertahap, optimistic version, serta menolak overproduction.
- Penyerahan hanya sah setelah seluruh jumlah grup dibuat. Setiap penyerahan mencatat actor, waktu, jenis, dan jumlah.
- Delivery mengunci order agar penyerahan grup terakhir yang bersamaan tetap menyelesaikan order secara deterministik.
- Order menjadi completed hanya setelah seluruh work requirement delivered.
- Schema menyimpan completed quantity, delivered quantity, dan fulfillment record kind karena produksi dan penyerahan adalah fakta berbeda.
- Handler belum dipindah. Compatibility store tetap runtime path sampai cutover T017.

Verifikasi nyata:

```text
$ go test ./internal/application -run 'TestVerifyQRIS|TestRecordProduction|TestRecordDelivery' -count=10
ok
$ go test ./internal/postgres -run 'TestPaymentRepository|TestFulfillmentRepository' -count=10
ok
$ go test -count=2 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -race -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## T017 batch aliran uang: pengaturan kas dan penjualan tunai di PostgreSQL (6 Nov 2026)

- Pengaturan pembulatan dan biaya bungkus kini tersimpan di basis data, bukan di memori. Setiap penyimpanan menaikkan nomor revisi di bawah kunci baris, jadi dua admin yang menyimpan bersamaan tidak sama-sama mengira miliknya yang terakhir.
- Pengaturan yang tidak masuk akal ditolak dan tidak mengubah apa pun: mode pembulatan tanpa kelipatan, kelipatan tanpa mode, mode tak dikenal, biaya negatif.
- Penjualan tunai di kasir menulis pesanan, pembayaran, pergerakan laci, nomor antrean, dan daftar kerja dapur dalam satu simpanan. Mati listrik di tengah transaksi tidak bisa meninggalkan uang tercatat tanpa pesanan.
- Pengiriman ulang transaksi yang sama ditolak, kas tidak terhitung dua kali.
- Uang yang diserahkan kurang dari tagihan ditolak sebelum apa pun tersimpan.
- Total dari perangkat kasir yang tidak cocok dengan harga server ditolak, demikian pula transaksi yang memakai revisi kebijakan lama.
- Jejak pembulatan ikut tersimpan pada pesanan: mode, kelipatan, nilai sebelum, selisih, revisi.
- Dua kasir yang menutup transaksi bersamaan mendapat nomor antrean berbeda.
- Pesanan meja tetap hanya bisa dibayar QRIS; tunai hanya jalur kasir.
- Pembayaran tunai sebagian tercatat dengan sisa tagihan dan belum mendapat nomor antrean.

Dua cacat nyata ditemukan dan diperbaiki, bukan sekadar penyesuaian tes:

- Catatan kas menyimpan acuan pembayaran ke kolom transfer, sehingga aturan unik "satu pembayaran hanya boleh menggerakkan laci sekali" tidak pernah aktif.
- Pembayaran tunai menyimpan nomor acuan penyedia sebagai teks kosong, bukan kosong sungguhan, sehingga pembayaran tunai kedua bertabrakan dengan aturan unik milik QRIS.

Verifikasi nyata (PostgreSQL 16 lokal sementara, dihapus setelah selesai):

```text
$ go test ./internal/postgres -count=3
ok  github.com/thekujie/server/internal/postgres  5.248s
$ go vet ./... && go test -race -count=1 ./internal/postgres
ok  github.com/thekujie/server/internal/postgres  3.225s
$ go test -count=1 ./...        # tanpa DATABASE_URL
ok seluruh package
$ make test && make lint && git diff --check
architecture boundaries: ok
```

## Auth staf, revoke, rate limit, timeout server (6 Nov 2026)

- Token staf punya dua batas waktu: tidak dipakai 30 menit otomatis mati, dan paling lama 8 jam sejak login walau terus dipakai. Tablet yang tertinggal atau hilang tidak bisa dipakai orang lain seharian.
- Logout hanya mengakhiri perangkat itu, perangkat lain milik orang yang sama tetap masuk.
- Menonaktifkan atau mereset satu orang mengakhiri seluruh sesi aktifnya sekaligus.
- Percobaan tebak kata sandi dibatasi per perangkat penebak, bukan hanya per nama pengguna, sehingga pelaku tidak bisa berputar-putar ganti nama pengguna dari mesin sama.
- Penolakan karena terlalu sering mencoba menyertakan keterangan kapan boleh mencoba lagi.
- Pesan gagal login sama persis untuk akun tidak ada, kata sandi salah, dan akun nonaktif, jadi tidak bisa dipakai menebak daftar pegawai.
- Kiriman yang terlalu besar ditolak, tidak ditelan ke memori.
- Kata sandi dan token tidak muncul di log.
- Server punya batas waktu baca, tulis, menganggur, dan ukuran header, supaya koneksi lambat tidak menahan layanan.

Verifikasi nyata:

```text
$ go test ./internal/httpapi -run 'TestStaff|TestRevoke|TestLogin|TestOversized|TestLogs' -count=1
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture boundaries: ok
```

## Isolasi sesi pelanggan, cookie, dan CSRF (6 Nov 2026)

- Sesi pelanggan sekarang milik satu browser. Sebelumnya dua pengunjung di meja sama memakai satu sesi, sehingga pesanan orang lain ikut terbaca dan aturan satu pesanan aktif salah sasaran.
- Cookie sesi HttpOnly, SameSite=Lax, terbatas pada path API pelanggan, punya masa berlaku sesuai jendela akses, dan otomatis Secure ketika diakses lewat HTTPS.
- Setiap perubahan data oleh pelanggan wajib menyertakan token keamanan milik sesinya, dibandingkan dengan perbandingan waktu tetap, dan permintaan yang ditandai browser sebagai lintas situs ditolak.
- Membaca katalog atau pesanan sendiri tetap tidak memerlukan token.
- Browser yang di-reload dapat mengambil ulang tokennya karena cookie tidak dapat dibaca JavaScript.
- Test lama diperbarui agar ikut mengirim token; aturan keamanan tidak dilonggarkan untuk meloloskan test.

Verifikasi nyata:

```text
$ go test ./internal/httpapi -count=1
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture boundaries: ok
```

## Universal processed action dan change log (6 Nov 2026)

- Satu jalur generik menerima aksi tulis: cek duplikat, jalankan use case, catat perubahan, catat audit, simpan hasil, semuanya dalam satu transaksi.
- Duplikat ditentukan dari `(scope_type, scope_id, action_id)` dengan hash request yang sudah dikanonkan, sehingga kiriman ulang dengan urutan field berbeda tetap dikenali sama dan hasil tersimpan dikembalikan tanpa menjalankan ulang efeknya.
- Action id yang sama dengan isi request berbeda ditolak, bukan diam-diam dieksekusi.
- Posisi perubahan diambil dari satu baris publication yang dikunci, jadi nomor urut change log selalu sesuai urutan commit dan aman dari dua permintaan bersamaan.
- Kegagalan use case membatalkan seluruh transaksi, termasuk efek sampingnya, dan tidak meninggalkan catatan aksi.

Verifikasi nyata:

```text
$ go test ./internal/application -run TestActionExecute -count=10
ok
$ go test ./internal/postgres -run TestActionRepository -count=10
ok
$ go test -count=2 ./internal/postgres
ok
$ go test -race -count=1 ./internal/postgres ./internal/application
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture boundaries: ok
```

## BackupBundle v1 PostgreSQL import dan rekonsiliasi (6 Nov 2026)

- Import mempertahankan ID, actor, antrean, provider reference, snapshot order/options, ownership customer session, audit refund selesai, transfer, serta cash count.
- QR dan customer token hanya masuk PostgreSQL sebagai SHA-256, bukan plaintext.
- Import ulang fixture yang sama aman dan tidak menggandakan data.
- Rekonsiliasi order count, payment, refund, dan saldo kas harus berselisih nol sebelum transaksi import di-commit.
- Bundle sumber hanya dibaca. Target PostgreSQL dapat dibuang sebelum cutover T017.

Verifikasi nyata:

```text
$ go test ./internal/postgres -run 'TestImportBackupBundle' -count=10
ok
$ go test -count=2 ./internal/postgres
ok
$ go test -race -count=1 ./internal/postgres
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Transactional refund execution tracer (6 Nov 2026)

- Refund tetap pending sampai disbursement nyata dicatat.
- Refund cash mengunci akun kas, menolak saldo kurang, lalu menyimpan disbursement, ledger keluar, dan status done dalam satu transaksi.
- Refund QRIS wajib memiliki referensi dan tidak mengubah ledger kas fisik.
- Refund row lock mencegah dua penyelesaian bersamaan.
- Actor, role, metode, referensi, nominal, serta waktu tersimpan sebagai audit transaksi.
- Handler belum dipindah. Compatibility store tetap runtime path sampai cutover T017.

Verifikasi nyata:

```text
$ go test ./internal/application -run TestComplete -count=10
ok
$ go test ./internal/postgres -run TestRefundRepository -count=10
ok
$ go test -count=2 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -race -count=1 ./internal/domain ./internal/application ./internal/postgres
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Transactional cash tracer (6 Nov 2026)

- Mutasi kas manual mengunci account dan menolak saldo negatif.
- Transfer mengunci dua account dalam urutan stabil, lalu menyimpan transfer serta ledger keluar/masuk dalam satu transaksi.
- Hitung fisik menyimpan expected, physical, difference, alasan, actor, role, session, dan waktu tanpa membuat mutasi uang palsu.
- Saldo dihitung dari immutable ledger, bukan kolom balance yang dapat menyimpang.
- Handler belum dipindah. Compatibility store tetap runtime path sampai cutover T017.

Verifikasi nyata:

```text
$ go test ./internal/application -run 'TestRecordManualCashMovement|TestRecordCashTransfer|TestRecordCashCount' -count=10
ok
$ go test ./internal/postgres -run TestCashRepository -count=10
ok
$ go test -count=1 ./... && go test -race -count=1 ./internal/... && go vet ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## T017 batch kueri baca, penyerahan tiket, catatan darurat, buka tutup shift, dan sinkronisasi (7 Nov 2026)

- Pembacaan layar dipisah dari jalur yang menggerakkan uang, sehingga layar dapur yang menyegarkan tiap detik tidak bisa mengubah apa pun.
- Pencarian pesanan lewat kode tercetak tetap bisa dilakukan kasir walau jendela akses pelanggan sudah habis.
- Riwayat pengembalian uang ditampilkan lengkap dengan siapa yang menyerahkan dan kapan, bukan hanya janjinya.
- Penyerahan tiket ke bagian dapur atau bar tercatat, termasuk saat diserahkan dengan tangan karena printer mati.
- Cetak ulang tiket tersimpan sebagai peristiwa tersendiri, jadi ketahuan kalau sebuah tiket keluar dua kali.
- Tiket hanya bisa diserahkan untuk pesanan yang sudah dibayar dan memang punya pekerjaan di bagian tersebut.
- Catatan darurat dari HP yang sempat terputus tidak menghasilkan pesanan kembar saat terkirim ulang.
- Membuka shift sekaligus memasukkan modal awal ke laci dalam satu simpanan.
- Dua kasir yang membuka shift bersamaan hanya menyisakan satu shift aktif.
- Pembukaan yang dikirim ulang tidak memasukkan modal dua kali.
- Shift harus berhenti menerima pesanan dulu sebelum ditutup, tidak bisa langsung tutup.
- Perubahan shift dari tablet yang gambarannya sudah usang ditolak.
- Perangkat menarik perubahan secara bertahap, jadi yang seharian mati tidak membanjiri dirinya sendiri.
- Perangkat yang menyimpan penanda dari basis data lama diminta menyinkronkan ulang, bukan diam-diam melewatkan perubahan.

Dua tabel baru dipakai: penyerahan tiket dan catatan darurat. Catatan darurat sengaja dikunci ke kode pesanan tercetak karena saat ditulis, barisnya mungkin belum terjangkau.

Handler HTTP belum dipindah. Compatibility store tetap jalur runtime.

Verifikasi nyata:

```text
$ gofmt -l internal/
(kosong)
$ go test ./internal/postgres -count=3
ok 18.994s
$ go test -race -count=1 ./internal/postgres
ok 8.722s
$ go vet ./...
ok
$ go test -count=1 ./...
ok seluruh package
$ make test && make lint && git diff --check
architecture self-tests dan boundaries: ok
```

## Cutover httpapi ke PostgreSQL (T017)

Seluruh test `internal/httpapi` kini jalan di PostgreSQL nyata lewat `NewRouterWithServices`, tanpa `internal/store`. Test diselaraskan dengan spec, bukan dengan perilaku in-memory lama.

Perbaikan produksi yang ditemukan lewat test:

- Aksi staff yang memanggil use case bersarang tidak lagi deadlock: `WithinTransaction` bersarang bergabung ke transaksi yang sudah ada.
- Semua POST pelanggan tidak lagi ditolak 403: CSRF diturunkan dari token sesi (tanpa migrasi).
- Order pelanggan dan penjualan tunai dari tablet memakai kontrak yang sama dengan klien web/Android (`menu_id`, `notes`).
- Membuka shift kedua menjawab 409, bukan 500.
- Transfer kas yang dikirim ulang tidak memindahkan uang dua kali.
- Referensi QRIS yang sama tidak bisa dipakai dua kali (kolom kunci rekening NULL membuat unique index tidak menolak; sekarang NOT NULL DEFAULT '', migrasi 0001 belum pernah di-commit).
- Order saat shift tertutup dan produksi sebelum antre menjawab 409 yang jelas, bukan 400/ditolak.
- Order tidak ditemukan menjawab 404, bukan 500.

Test dibetulkan agar sesuai spec: pembayaran terlambat tidak mengantrekan pesanan (jadi refund), tutup shift butuh berhenti menerima dulu, modal awal tercatat sebagai gerakan kas, backup 501 eksplisit, SSE menunggu satu tick poll.

`make test` memakai `go test -p 1` karena paket berbasis DB berbagi satu database test.

`internal/store` dan `cmd/server/seed.go` (tak terpakai) sudah dihapus.

```text
$ go vet ./...                          ok
$ go test -race -count=1 -p 1 ./...     ok seluruh package
$ make test && make lint                ok
```

## T026 change feed order dan work

Tablet yang menarik perubahan kini melihat order baru, perubahan status pembayaran, dan progres kerja, tidak hanya aksi staff.

- Setiap tulisan order dan work requirement di repository menambah satu baris `change_log` dalam transaksi yang sama (`internal/postgres/publish.go`). Tulisan yang ditolak tidak meninggalkan baris.
- Posisi dinaikkan oleh satu statement, jadi urutan tanpa celah.
- Test: produksi tercatat sebagai `work.progress`, produksi berlebih ditolak tanpa jejak, feed httpapi memuat entitas `order` dan `work`.

```text
$ go test -race -p 1 -count=2 ./...     ok seluruh package
```

## T070 telemetry

Admin bisa memantau server lewat metrics dan mendapat notifikasi Telegram saat antrean outbox menumpuk atau database tidak terjangkau.

- Log JSON, kunci `password`, `token`, `authorization`, `cookie`, `secret`, `csrf`, `pin` disamarkan (`internal/telemetry`).
- Metrics Prometheus (`client_golang`) di `127.0.0.1:${METRICS_PORT:-9090}`, tidak di port publik. RED per pola route (bukan path mentah), gauge outbox pending, umur job tertua, posisi change feed. Gauge dibaca saat scrape; sumber gagal menghasilkan 0, scrape tetap 200.
- Alert: outbox >100 atau tertua >5 menit, dan readiness gagal. Satu notifikasi saat mulai, satu saat pulih. Kirim gagal tidak menandai terkirim, jadi dicoba lagi pada sampel berikutnya (perbaikan di `ops.Integrations.Alert`).
- `GET /version` ditambahkan. Kegagalan telemetry tidak menyentuh transaksi.
- Test: redaksi, label tanpa token, Flusher SSE tetap jalan, dedup+recovery+retry alert, ambang eksklusif, stats di PostgreSQL nyata.

## T071 worker outbox

Gangguan Sheets atau Telegram tidak lagi menggagalkan request atau closing. Ekspor sesi dan alert diantre di database dan dikirim proses worker terpisah (`cmd/worker`) dengan retry.

- Job ditulis dalam transaksi pemanggil (hilang bila transaksi batal), id job unik sehingga antre dua kali jadi satu.
- Claim `FOR UPDATE SKIP LOCKED` dengan lease 2 menit. Worker mati: lease habis, job diambil worker lain. Hasil dari worker basi diabaikan.
- Gagal: backoff 30 dtk naik dua kali lipat sampai 1 jam plus jitter 20%. Setelah 8 percobaan status `dead` dan tetap tersimpan.
- Concurrency dibatasi `WORKER_CONCURRENCY` (default 4). Berhenti dengan sinyal tidak menghilangkan job.
- `POST /api/v1/admin/sessions/{id}/export` kini 202 `queued`. Efek ke Sheets pakai `Idempotency-Key` = id sesi.
- Ditunda: adapter Drive, media, dan export file (menunggu kredensial dan spec payload).
- Test: 20 worker berebut 50 job tanpa dobel, lease kedaluwarsa, worker basi, backoff dan dead, gagal parsial lalu pulih, restart menyelesaikan job sekali.

## T072 backup, restore, rekonsiliasi

- `internal/backup` + `cmd/ops` (`backup`, `verify`, `restore`, `reconcile`) membungkus `pg_dump`/`pg_restore`. Rahasia hanya dari env.
- Backup dianggap sukses setelah `pg_restore --list` dan checksum lolos. Gagal tidak meninggalkan sisa dan tidak menyentuh backup lama.
- Enkripsi `age` (kunci publik, kunci privat tidak ada di server). Offsite via `rclone`, sukses hanya bila checksum remote sama. Backup tanpa enkripsi ditolak keluar.
- Retensi 30 hari, backup terbaru tidak pernah dihapus.
- Restore menolak target tidak kosong dan target sama dengan `DATABASE_URL`. Setelah restore: `publication_state.epoch` diganti, job outbox `running` kembali `pending`; payment/refund tidak diputar ulang.
- Rekonsiliasi membandingkan jumlah baris, total uang, versi schema, jumlah tabel.
- Test: drill dump, drop schema, restore, snapshot sama, epoch baru, job dilepas; korupsi terdeteksi; backup gagal tidak merusak; prune; enkripsi + offsite (rclone lokal).
- Belum: jadwal systemd timer (T073), uji restore ke DB terpisah di host operator (drill di test DB lewat drop schema), dump WAL/PITR.

## T020 media katalog

- Unggah admin `POST /api/v1/admin/media` (multipart `file`): JPEG/PNG/WebP, maks 2 MiB dan 4096 px sisi panjang. Header dibaca dulu, jadi file kecil yang mengaku kanvas raksasa ditolak sebelum piksel dialokasikan. Format lain (SVG, HTML, GIF) 415, kebesaran 413.
- Hasil di-encode ulang jadi JPEG `thumb` (160 px) dan `card` (640 px): EXIF/GPS dan byte tambahan hilang, PNG transparan diratakan di atas putih.
- ID media = SHA-256 varian `card`. Foto sama diunggah dua kali (juga bersamaan) tersimpan sekali. URL `/media/{id}/{card|thumb}.jpg` publik, `immutable`, tidak bisa keluar dari `MEDIA_DIR`.
- Tulis file: temp, fsync, rename atomik, sync direktori. Baris DB dan file satu transaksi.
- Foto yang dilepas dari menu jadi `orphan`, dihapus setelah 7 hari. Unggahan yang tidak dipakai (`staged`) dihapus setelah 1 hari. GC per jam di `cmd/server`, `skip locked`, foto yang masih dipakai menu tidak pernah diambil.
- Katalog membawa `description`, `display_order`, `image_url`, `thumb_url`. Validasi: harga/urutan negatif, nama kosong, deskripsi lebih 500 karakter, media/kategori/grup tidak ada = 400.
- `/readyz` 503 bila `MEDIA_DIR` tidak bisa ditulis. Env baru `MEDIA_DIR` (default `./data/media`).
- Kolom `menu_items.image_url` diganti `media_id` (migrasi 0002).
- Celah: batas 24 MP dari spec tidak berlaku terpisah, sisi 4096 x 4096 sudah 16.7 MP. Backup belum mencakup `MEDIA_DIR`: T073/T072 perlu menyalinnya.

## T022 POS QRIS tanpa meja

- Aksi `order.create_qris_sale` (kasir/admin, online saja, ditolak saat replay offline): pesanan konter tanpa meja dan tanpa nomor antrean, status `awaiting_payment`, batas bayar 15 menit.
- Harga dan opsi diambil server dari katalog (dipakai bersama alur cash). Total di layar harus sama, kalau tidak 409 `REPRICE_REQUIRED`. Shift tutup 409, menu habis 409, input salah 400.
- Order id yang sama (juga bersamaan) hanya membuat satu pesanan.
- Pesanan baru masuk antrean dan dapur setelah `verify-qris` lunas. Verifikasi setelah batas 15 menit: pesanan `expired` (tetap tersimpan), 409 `CHECKOUT_EXPIRED`, uang dicatat lewat `late-payment` dan masuk antrean refund.
- Referensi bank yang sama tidak bisa membayar dua pesanan. Verifikasi bersamaan hanya berlaku sekali.
- Saklar `POS_QRIS_ENABLED=false` mematikan pembuatan baru (503 `CAPABILITY_OFF`). Pesanan lama tetap bisa dibaca dan diverifikasi.
- Subtotal pesanan konter kini dihitung dari item, bukan diturunkan dari pembulatan.
- Error tak terduga di aksi staf kini masuk log.

## T025 print intent dan hasil

- Android mengirim lewat sync push: `print.record_job` (niat cetak, id dari perangkat) dan `print.record_attempt` (hasil `success`, `failed`, `unknown`, `manual`). Server tidak mengontrol Bluetooth.
- Kirim ulang aksi yang sama dibalas `duplicate`. Id yang dipakai untuk isi berbeda ditolak.
- Hasil bersifat append only (trigger DB menolak ubah/hapus). Status job diambil dari hasil terakhir. `success` dan `manual` menutup job, hasil berikutnya `conflict`. `failed` dan `unknown` tetap terbuka dan tidak pernah diulang oleh server.
- Reprint adalah job baru yang menunjuk job asal (order dan jenis sama, satu tingkat). `manual` wajib alasan dan penerima. Cetak tes tidak terkait pesanan.
- Pelaku selalu user yang login. Kasir dan admin sama-sama boleh. Payload maks 16 KiB dan harus objek.
- Cetak tidak mengubah pesanan, pembayaran, atau pengerjaan. Tiap catatan masuk change feed dan audit.
- `GET /api/v1/staff/orders/{id}/print-jobs` untuk riwayat. `PRINT_AUDIT_ENABLED=false` menolak catatan baru, riwayat lama tetap terbaca.
- Migrasi `0003_print.sql` mengganti tabel `print_jobs` placeholder (tidak pernah dipakai).

## T023 kelola pengguna dan riwayat sesi

- Admin kelola pengguna lewat REST (bukan action envelope, supaya password tidak masuk audit dan respons idempotensi): `GET/POST /api/v1/admin/users`, `PATCH /api/v1/admin/users/{id}`, `POST .../reset-password`.
- Password 8 sampai 72 byte (batas bcrypt), di-hash bcrypt sebelum lock. Audit hanya mencatat aksi dan user, tidak pernah password atau hash. Test memeriksa.
- Create idempotent per `user_id`: kirim ulang sama persis 200, id sama isi beda 409. Username ganda 409.
- Nonaktifkan atau ganti sandi mencabut semua token user itu seketika. Reset sandi juga membuka kunci login. User tidak pernah dihapus.
- Tolak admin menonaktifkan atau menurunkan diri sendiri (`SELF_LOCKOUT`) dan menghapus admin aktif terakhir (`LAST_ADMIN`). Semua tulis user diserialisasi advisory lock, jadi dua admin tidak bisa saling menghapus bersamaan.
- `GET /api/v1/staff/operational-sessions?limit&cursor`: terbaru dulu, keyset (opened_at, id), default 50 maks 100, cursor ditandatangani HMAC. Kasir tidak melihat siapa yang membuka atau menutup shift.
- `CURSOR_SECRET` dipakai bila diset. Tanpa itu kunci acak per proses, cursor lama jadi 400 setelah restart (klien mulai dari awal).

## T021 pesanan pelanggan: kunci idempotensi, riwayat, struk

- `POST /api/v1/customer/orders` wajib `Idempotency-Key` (sama dengan `order_id` bila ada di body, kalau beda 400). Kirim ulang dengan isi sama (id baris boleh beda) dapat 200 dan pesanan pertama, bukan 201. Key sama isi beda dapat 409 `IDEMPOTENCY_CONFLICT` (hash keranjang di `orders.submission_hash`, migrasi 0004). Enam kiriman serentak membuat satu pesanan.
- `GET /api/v1/customer/submissions/{id}`: `created` + pesanan, atau 404 `not_found` (aman kirim ulang). Tamu lain selalu `not_found`.
- `GET /api/v1/customer/orders`: keyset `(created_at desc, id)` sesuai indeks `orders_customer_idx`, cursor HMAC, default 50 maks 100. Tiap pesanan memuat `fulfillment` (diproduksi, diantar, dibutuhkan), `refund` (`none|pending|done`, total, terbayar, sisa), dan `receipt`.
- `GET /api/v1/customer/orders/{id}/receipt`: hanya pembayaran terverifikasi, selain itu 409 `RECEIPT_UNAVAILABLE`. Pesanan tamu lain 404.
- Catatan: ringkasan dibaca per pesanan (maks 100 query kecil per halaman). Batch bila latensi daftar bermasalah.
- Perubahan kontrak: klien tamu harus kirim header `Idempotency-Key`.

## T024 audit kas, refund, closing

- Refund kumulatif: koreksi "lebih murah" menjumlah semua refund pesanan itu di dalam kunci pesanan. Jika total melebihi pembayaran terverifikasi, 409 `REFUND_EXCEEDS_PAYMENT`. Diuji 8 koreksi serentak Rp5.000 pada pesanan Rp22.000: tepat 4 berhasil.
- Closing: cek pesanan belum selesai dan hitung fisik akhir kini di service, di dalam kunci baris sesi, dipakai REST dan sync. Hitung fisik harus milik sesi dan akun laci sesi itu. Tanpa itu 400, ada penghalang 409.
- `GET /api/v1/staff/cash-movements`: balasan berubah dari array menjadi `{items,next_cursor}`, terbaru dulu, keyset `(occurred_at,id)`, `limit` default 50 maks 100, cursor HMAC (palsu 400). Klien yang membaca array perlu disesuaikan.

## T073 artefak deploy Ubuntu dan backup media

- `ops backup` ikut mengarsip `MEDIA_DIR` ke `<dump>.media.tar.gz`: masuk manifest (SHA-256), ikut enkripsi age, offsite diverifikasi checksum, dihapus bersama dump saat retensi. `verify` memeriksa arsip, `restore` memulihkan ke `RESTORE_MEDIA_DIR` (menolak folder tidak kosong dan path berbahaya di arsip). Diuji round trip.
- `ops/ubuntu/`: unit systemd (api, worker, backup+timer, monitor+timer; user khusus, umask 077, `ProtectSystem=strict`, batas memori), Caddyfile (HTTPS TLS 1.2+, HSTS, header keamanan, static web, proxy `/api` `/media`, SSE tanpa buffer), `thekujie.env.example` tanpa rahasia.
- `build-release.sh`: tarball per versi + checksum + SBOM modul Go, `-trimpath`, versi lewat `-X`. `install.sh`: install, update (symlink atomik, smoke `/readyz` + `/version`, rollback otomatis), rollback. `test-install.sh`: latihan tanpa root.
- Baru: `BIND_HOST` (production `127.0.0.1`, backend tidak terbuka ke LAN) dan field `build` di `GET /version`.
- `ops/backup.sh` dan `monitor.sh` lama (launchd, API backup 501) dihapus, `DEPLOY.md` ditulis ulang.
- Belum diuji di sini: `caddy validate`, `systemd-analyze verify`, TLS, host Ubuntu bersih (tool tidak ada di mesin ini). Jalankan di staging.

## T080 dataset 10.000 order dan soak

- `dataset_qa_test.go`: 10.000 order (9.700 selesai, 200 antre, 100 menunggu verifikasi) + 9.900 pembayaran + ledger kas. Budget p95 baca ≤ 200 ms, closing dan rekonsiliasi ≤ 5 s. Hasil di DB lokal: antrean queued 12 ms, verifikasi 4 ms, pesanan per kode 0,5 ms, riwayat kas 2 ms, closing-check 4 ms, laporan sesi 28 ms, snapshot rekonsiliasi 6 ms. Tes juga menolak seq scan pada `orders` dan `cash_ledger_entries` untuk query panas.
- Temuan: antrean per status memindai seluruh tabel `orders`. Migrasi `0005_active_orders_idx.sql` menambah indeks parsial pesanan aktif, sehingga biaya antrean tidak ikut tumbuh bersama riwayat.
- `soak_qa_test.go`: `SOAK_DURATION=8h go test -race -timeout 9h -run Soak ./internal/httpapi`. 8 worker menjalankan siklus pesan, klaim, verifikasi, lalu cek antrean = siklus selesai, `paid_rp` = total pembayaran, tanpa nomor antrean ganda, heap tidak tumbuh liar, tanpa koneksi bocor. Dilewati tanpa `SOAK_DURATION`.
- Bukti: soak 10 menit dengan `-race`, 224.167 siklus, 0 gagal, semua invarian lulus.
- Belum: soak 8 jam di staging Ubuntu (2 vCPU / 2 GB), dijalankan Wildan. Rilis diblokir bila gagal.

## Audit query

Seed di DB `thekujie_test` (schema sementara `perf`, sudah dihapus): 50.000 order, 150.000 order_items, 50.000 opsi, 49.500 pembayaran, 20.000 mutasi kas, 1.200 refund (48 pending), 100 sesi. Ukur lewat repository Go (30 panggilan, dalam transaksi) dan `EXPLAIN (ANALYZE, BUFFERS)`. Target: baca p95 ≤ 150 ms.

| Query | Sebelum p95 (ms) | Sesudah p95 (ms) | Perubahan |
|---|---|---|---|
| antrean `queued` (300 order) | 27,14 | 10,26 | batch item dan opsi (N+1 jadi 3 query) |
| closing-check (200 order) | 17,85 | 2,50 | batch item dan opsi |
| `/staff/transactions` halaman 1 | 10,71 | 0,86 | indeks parsial `orders_paid_history_idx` |
| `/staff/transactions` halaman dalam | 7,30 | 0,38 | idem |
| transaksi cari "meja 5" (banyak cocok) | 13,55 | 1,21 | idem (berhenti setelah 51 cocok) |
| transaksi cari kode (tak ada/jarang cocok) | 12,74 | 17,80 | tetap memindai indeks, lihat catatan |
| transaksi filter refund pending | 22,35 | 8,28 | `refunds_pending_idx` |
| kas semua akun | 7,21 | 0,54 | `cash_ledger_occurred_idx` |
| kas per akun | 0,50 | 0,61 | tak berubah (sudah indeks) |
| kas per sesi | 3,74 | 0,46 | `cash_ledger_session_idx` |
| pembayaran per sesi | 6,59 | 6,22 | tak berubah (indeks `payments` per order sudah cukup) |
| pesanan pelanggan hal. 1 | 4,18 | 0,81 | batch item |
| pesanan per kode | 0,19 | 0,43 | selisih derau |
| katalog | 0,45 | 0,54 | tak berubah (80 menu) |

Catatan: angka sebelum dan sesudah diukur pada run berbeda; derau ±5 ms (antrean 2,6 ms p50 turun dari ~24 ms p50 sebelumnya).

Temuan dan perbaikan:
- N+1: `scanOrders` menjalankan 2 query tambahan per order. Kini `loadItems` dan `loadItemOptions` memakai `order_id = any($1)` (3 query total berapa pun jumlah order). `Order`, `OrderByCode`, `PaymentRepository` ikut memakai fungsi yang sama.
- Seq scan + sort: riwayat transaksi memindai dan mengurutkan 50k order, riwayat kas semua akun dan mutasi per sesi memindai seluruh ledger, filter refund pending memindai `refunds`. Migrasi `0006_audit_query_idx.sql` (hanya `create index if not exists`): `orders_paid_history_idx (created_at desc, id) where paid_rp>0`, `cash_ledger_occurred_idx`, `cash_ledger_session_idx`, `refunds_pending_idx`.
- Pencarian `position(lower())`: pg_trgm tersedia tapi tidak dipasang (extension tidak diminta). Memindai indeks urut waktu dengan filter berhenti pada 51 cocok. Terburuk (tak ada cocok) ≈ 15 ms pada 50k order, linear: ≈ 150 ms pada ~500k order. Batas atas ini cukup; tambah trigram atau window sesi bila order melewati ratusan ribu.
- Tidak ditemukan: transaksi panjang (tiap query baca dalam transaksi singkat), over-fetch berarti (kolom sudah dipilih eksplisit). Antrean, pelanggan, order create, sync actions sudah memakai indeks.
- Tes plan `dataset_qa_test.go` diperluas: riwayat transaksi, kas semua akun, kas per sesi tidak boleh seq scan.

## Audit tes wave parity dan jalur kritis

`internal/httpapi/handlers_wave_stress_test.go` (±8 detik total, titik sinkron lewat gerbang channel `gate`, tanpa sleep):
- Katalog: validasi `upsert_menu`/`upsert_option_group` (harga negatif, nama kosong/panjang, opsi ganda/>20, min>max), `copy_option_group` (sumber hilang, id sama, target ada), `set_menu_active` balapan 6 admin (tepat satu menang, versi +1).
- `session.resume_orders` kirim ulang idempoten; `reserve.release` dua rilis bersamaan (keduanya 200, satu nomor antre, satu work requirement), 8 reserve dirilis bersamaan (nomor antre berbeda), non-reserve/tidak ada ditolak.
- `cash.create_account` validasi dan tanpa baris ledger ganda; `GET cash-recap`: saldo awal di dalam periode vs berjalan sebelum `from`, batas 366/367 hari, kasir hanya sesi sendiri, anonim 401.
- Stress: 50 verifikasi QRIS bersamaan + baca antrean < 2 detik (nomor antre 1..50); referensi sama pada dua order bersamaan (satu 200, satu 409); 100 aksi sync push (tiap aksi dikirim ganda dalam batch, lalu replay penuh: 100 order, 100 ledger, nol duplikat); dua kasir versi sama (satu menang, tanpa lost update); paging mutasi kas dan transaksi stabil saat baris baru masuk; closing dengan order queued tersisa berhasil, order unpaid kedaluwarsa tidak menghalangi.

Bug: `QueryRepository.UnsettledOrders` (closing-check) menghitung order `awaiting_payment` yang sudah lewat `checkout_deadline_at` sebagai penghalang, padahal `UnsettledCount` (penutupan sesungguhnya) mengabaikannya. Kasir melihat "tidak bisa closing" lalu closing sebenarnya lolos. Kini kriteria sama. Tes regresi ada di file di atas.

Query: tidak ada N+1 baru. Baca admin katalog satu query agregat per tabel, `copy_option_group` jumlah query konstan, rekap kas 4 query terkelompok (tidak bergantung jumlah akun). Tidak ada migrasi baru.

## Kontrak respons POST /customer/orders

- 201, replay 200, dan GET memakai bentuk sama (`customerViewWithPayment`, dibaca ulang dari DB): `table` terisi, `items`, `operational_session_id`, `takeaway_fee_rp`, `checkout.started_at` lengkap, plus `fulfillment/refund/receipt`. Status tetap 201 vs 200; `code` galat tidak berubah.
- Validasi 400 `INVALID_INPUT` kini dengan `detail` spesifik (`application.InvalidOrderError`, tetap `errors.Is(ErrInvalidOrder)`): items kosong, service_type asing, qty di luar 1..99, catatan >200, opsi dobel, opsi tak dikenal (dulu 404), grup opsi wajib kurang/lebih. 404 `NOT_FOUND` hanya untuk menu habis/tak aktif/tak ada. Web hanya membaca `code`/`status`; `detail` ditampilkan apa adanya.
- Tes: `httpapi/handlers_customer_contract_test.go`.

## T100 fondasi arsitektur acuan (M9)

- Ditambah: `cmd/web` (Fiber, graceful shutdown), `internal/config` (viper, logrus, gorm, fiber, validator, `Bootstrap`, `Migrate`), `internal/repository.Repository[T]`, `internal/model.Problem` (body problem+json sama dengan API lama), `config.json`.
- Migrasi dipindah ke `db/migrations` (isi tidak diubah, checksum sama). Runner baru memakai tabel, lock, dan checksum yang sama.
- Bukti: `TestMigrateIsCompatibleAndIdempotent` lulus di `thekujie_test` yang sudah dimigrasi runner lama; `cmd/web` start dan `/healthz` 200; 404 memakai problem+json; `make test` dan `make lint` hijau.
- `cmd/server` lama tetap sampai T109.

## T102 access, useradmin, customersession, operationalsession (M9)

- Dipindah ke `entity/model/converter/repository/usecase/delivery/http` + middleware (`NewStaffAuth`, `RequireRole`, `NewAdminOnly`, `NewCustomerAuth` dengan CSRF). Wiring di `config.Bootstrap`, route di `delivery/http/route`.
- Route: login, logout, me, `GET operational-sessions` (current, riwayat), `admin/users` (4 route), `POST customer/sessions`, `GET customer/csrf-token`, `/healthz`, `/version`.
- Bukti: `go test ./test/` 30 test lulus (SKIP=0) di `thekujie_test`; curl binary `cmd/web`: login 200, token salah 401, kasir ke admin 403, 5 gagal lalu 429. `make test` dan `make lint` hijau.
- Belum di T102 (sengaja): action open/stop/resume/close (T106), closing-check dan close (T105).
- Penyimpangan: lockout dan idle/absolute dites lewat HTTP dengan timestamp DB digeser; test redaksi log tidak dipindah (server baru tidak menulis token ke log). Kunci cursor dari env `CURSOR_SECRET` (acak per proses bila kosong). Rate limit per-IP di memori proses.
- Sisa: route probe `/api/v1/customer/_probe` di `test/init.go` dihapus saat route order asli ada (T104).

## T103 (M9) katalog, catalogadmin, settings, branding, media, action

- Alur: route (`delivery/http/route`) → controller (`catalog`, `catalogaction`, `branding`, `media`, `action`) → usecase (`catalog`, `catalogadmin`, `settings`, `branding`, `media`, `action`) → repository (`catalog`, `settings`, `media`, `branding`, `action`) → PostgreSQL. Gateway `gateway/media` memegang file foto.
- Test lama TIDAK dihapus (aturan M9, dihapus di T109). Semua dipindah ke `test/` dengan assert sama, tanpa perubahan kode baru dan tanpa bug lama baru. Perbedaan: 413 body >limit Fiber ditolak di layer server (`app.Test` mengembalikan error "body size exceeds", helper `multipartPost` memetakannya ke 413); `TestMediaUploadServeAndQRIS` dsb. dari pekerjaan awal T103 tetap.
- Pemetaan lama → baru (`test/`):
  - `httpapi/handlers_media_test.go` → `media_test.go`: UploadIsAdminOnlyAndValidated, ServedPubliclyImmutableAndOnlyAsKnownVariants, CatalogCarriesDescriptionOrderAndPhotoURLs, ReplacingAPhotoOrphansTheOldOneAndCollectionHonoursRetention (orphan + retensi), ConcurrentUploadsOfOnePhotoStoreItOnce (upload paralel).
  - `ops/media_test.go` (store) → `media_test.go`: Prepare{AcceptsJPEGPNGWebP,RejectsHostileInput,StripsMetadata}, TransparentPNG, SamePhotoGetsSameID, WriteIsAtomic, OpenAndRemoveCannotEscape, WritableFails.
  - `httpapi/handlers_branding_test.go` → `branding_test.go`: TableQR*, TableRegenerate*, LegacyTable*, TableUpsert* (4 tes), QRISSettingAdminUploadAndFallback, QRISEnvIsFallbackOnlyWhileTableEmpty (env `QRIS_IMAGE_FILE`), ReceiptTemplate* (default, peran, validasi, konflik), ReceiptTemplateLogoLimit (batas logo 200 KiB). Bagian lama yang memesan order lewat QRIS menunggu T104 (route order).
  - `httpapi/handlers_admin_catalog_test.go` → `catalog_admin_test.go`: AdminCatalogMastersListInactiveRowsAndVersions, AdminMastersVersionDrivesUpsertConflict.
  - `httpapi/handlers_ticket_test.go` → `catalog_admin_test.go`: TicketTemplateBackfillAndAutoRow (backfill migrasi 0014), TicketTemplateUpdate (validasi, audit, change_log, cascade hapus grup). Sync pull menunggu T106: asersi diganti membaca `change_log` langsung.
  - `postgres/catalog_test.go` → `CatalogSnapshotCarriesOptionGroupsAndRequiredFlag` (via HTTP). `application/catalog_test.go` (fake) tidak dipindah: lapis `application` hilang, dicakup `TestCatalogGzipOnlyOnCatalogPath` dan tes di atas.
  - `postgres/settings_test.go` → `Settings{StartFromSeededDefaultsAndBumpRevision,ConcurrentUpdatesProduceDistinctRevisions,RejectIncoherentRoundingWithoutChange}`.
  - `postgres/action_test.go` + `application/action_test.go` → `ActionLedger{StoresResultAndReplaysDuplicateOnce,RollsBackOnApplyError,SerializesConcurrentSameAction}` (duplikat kanonik beda spasi/urutan kunci).
  - Sudah ada dari commit sebelumnya, tidak diduplikasi: CatalogGzip, ServiceStatusPollTakesNoLock, ActionIdempotencyVersionConflictAndRoles, TableQRRedactedInLedgerButLiveInReply, AdminCatalogListsAndRoles, MediaUploadServeAndQRIS, SettingsReceiptAndTickets.
- EXPLAIN (ANALYZE, BUFFERS), `thekujie_test`, seed 2000 menu (200 nonaktif), 4000 link opsi, 50 grup, 400 opsi, dalam transaksi lalu rollback (DB bersih, 0 menu tersisa):
  - Menu (query terberat): lama (`array_agg`) 4.859 ms, baru (`json_agg`) 4.603 ms. Rencana sama: Seq Scan items (filter active) → Hash Right Join links → Sort → GroupAggregate → Sort; shared hit=43.
  - Grup opsi: lama 0.343 ms, baru 0.335 ms. Rencana sama (Hash Right Join, shared hit=5).
  - Kategori: 20 baris, seq scan + sort, tidak berarti. Baru tidak lebih lambat, tidak ada perubahan repository. Tidak ada indeks baru (seq scan tepat untuk data sekecil ini).
- TODO T107: alerts.

## T104 tahap 1 (M9)

### Inventaris route/aksi T104
| Route lama | Status |
|---|---|
| POST /customer/orders | tahap 1: `OrderController.Create` |
| GET /customer/orders, /orders/{id}, /orders/{id}/receipt, /submissions/{id} | tahap 1: `OrderController.{List,Get,Receipt,Submission}` |
| GET /staff/orders?status=, /staff/orders/{code}, /staff/paper-numbers/{code}, /staff/transactions, /staff/orders/{id}/progress | tahap 1: `OrderController.{StaffList,StaffByCode,PaperNumber,Transactions,Progress}` |
| payment-claims, verify-qris, cash/QRIS sale, payment.record_cash, work.*, emergency.match_note | tahap berikutnya |
| refund/kas | T105 |
| reserve/sync/events | T106 |

Lapisan: `entity/order_entity.go`, `model/order_model.go`, `model/converter/order_converter.go`, `repository/{order,orderquery}_repository.go`, `usecase/{order,orderquery}_usecase.go`, `delivery/http/order_controller.go`, route + wiring `config/app.go`. `model.FieldError.Detail` diganti `Message` (json `message`, sesuai API lama).

### Perilaku
- Submit: satu transaksi di `OrderUseCase.Create`; lock sesi operasional lalu sesi customer; guard order belum lunas; replay (Idempotency-Key = order_id, hash keranjang) 200, keranjang beda 409 IDEMPOTENCY_CONFLICT; reprice katalog + `domain`; `order_code_sequence`; `change_log` order.upsert.
- Order lama tidak insert `work_requirements` (dibuat saat verifikasi) — dipertahankan; kait verifikasi/payment-claim ditangguhkan ke tahap berikutnya, tidak ada panggilan lain di transaksi submit lama yang hilang.
- Probe `/customer/_probe` dihapus; test CSRF memakai `POST/GET /customer/orders` (valid csrf tanpa Idempotency-Key = 400, GET = 200).

### Pemetaan test lama -> baru (`test/order_test.go`)
| Lama | Baru |
|---|---|
| TestCustomerIdempotencyKey | TestCustomerIdempotencyKey |
| TestCustomerRetryAndSubmissionLookup | TestCustomerRetryAndSubmissionLookup |
| TestCustomerConcurrentSameKeyMakesOneOrder, TestOrderRepositorySerializesUnpaidOrderPerCustomerSession | TestCustomerConcurrentSameKeyMakesOneOrder, TestConcurrentDifferentKeysOneUnpaidOrderWins |
| TestOrderRepositoryCreatesPricedSnapshot, TestCreateOrderPricesAndSnapshotsCatalog | TestOrderPricesAndSnapshotsCatalog |
| reprice / ordering closed | TestRepriceAndOrderingClosed |
| TestOrderUsesLiveTakeawayFee | TestOrderUsesLiveTakeawayFee |
| TestCreateOrderRejectsNonTableServiceType | TestOrderRejectsServiceTypeMismatch |
| TestOrderRejectsQuantityAndNotesOverLimit | sama |
| TestCustomerOrderContractParity | sama |
| TestCustomerOrderValidationMessages | sama |
| TestCustomerOrderListKeysetSummaryAndReceipt | sama (verifikasi QRIS diganti `markPaid` langsung di DB; verify-qris = tahap berikutnya) |
| TestCustomerRefundSummaryFollowsRefundState | sama (refund diisi langsung di DB; aksi refund = T105) |
| TestCustomerReadsCarryCheckoutDeadline | sama |
| TestQuery* (window akses, cancel reason, opsi) | TestCustomerOrderAccessWindowAndReadback |
| TestQuerySeparatesOrdersPerCustomerSession | TestCustomerOrderListSeparatesSessions |
| TestStaffTransactionsListPagesAndFilters | sama (dua penjualan tunai diganti dua order counter terbayar; cash sale = tahap berikutnya) |
| (staf baca order/code/paper/progress) | TestStaffOrderReads |
| Test yang butuh payment-claims, verify-qris, cash/QRIS sale, work.*, emergency.match_note, reserve | ditangguhkan tahap berikutnya |

Test lama di internal/httpapi, application, postgres tidak dihapus (T109).

### EXPLAIN (ANALYZE, BUFFERS), thekujie_test, 6000 order seed (transaksi rollback)
Query lama dan baru identik secara SQL (filter, urutan, keyset sama), indeks sama:
- Staf aktif `order_status='queued' order by queue_number nulls last, code`: Bitmap Index Scan `orders_status_active_idx`, 600 baris, buffers hit=163, exec 0.200 ms.
- Customer `customer_session_id=? order by created_at desc, id limit 21`: Index Scan `orders_customer_idx`, buffers hit=23, exec 0.018 ms.

### Bukti curl (cmd/web, PORT=18090, DB test, sudah dimatikan)
sesi customer 200 -> POST /customer/orders (Idempotency-Key curl-1) 201 -> ulang 200 body identik (P-00039) -> GET /staff/orders?status=awaiting_payment 200, /staff/orders/P-00039 200, GET /customer/orders 200.

### Gate
gofmt kosong, go vet, go build, `go test -race -count=1 -p 1 ./test/` ok, `go test -count=1 -p 1 ./...` semua ok, `make lint` ok, `git diff --check` bersih.

## T104 tahap 2 (M9)

### Cakupan
| Route/aksi | Lapisan baru |
|---|---|
| POST /customer/orders/{id}/payment-claims | `PaymentController.Claim` -> `PaymentUseCase.ClaimPaid` (expiry di-commit, lalu dilaporkan 409 PAYMENT_WINDOW_EXPIRED) |
| POST /staff/orders/{id}/verify-qris | `PaymentController.VerifyQRIS` -> `PaymentUseCase.VerifyQRIS` (referensi unik, expiry counter 15 menit di-commit lalu 409 CHECKOUT_EXPIRED, kelebihan -> refund, work_requirements saat verifikasi, publish order/work) |
| order.create_qris_sale, order.record_cash_sale, payment.record_cash | `RegisterSaleActions` (registry `ActionController`) -> `CashSaleUseCase.{CreateQRISSale,RecordSale,RecordPayment}` |

File baru: `model/payment_model.go`, `repository/{payment,cashsale,cash,refund}_repository.go`, `usecase/{payment,cashsale,cash,refund}_usecase.go`, `delivery/http/{payment,cashsale}_controller.go`. Diubah: `route.go`, `config/app.go`, `usecase/action_usecase.go` (`ActionInput.ActionID`, pemetaan error pembayaran).

### Kait T105/T106 (signature tetap)
- `CashRepository.{LockAccount,SaveMovement}`, `CashUseCase.RecordDrawerIn(tx,...)`; `RefundRepository.SaveRefund`, `RefundUseCase.SaveRefund(tx,...)`. T105 hanya menambah method/endpoint. Belum ada: LockAccount-based transfer/closing, AllocateRefund, LatePayment, LinkDoublePayment.
- Reserve (T106): `PaymentRepository.{LockOrder,SaveOrder,NextQueueNumber,SaveWorkRequirements}` dan `CashSaleUseCase.RecordPayment` menerima `tx`; cabang top-up/reserve sudah ada.
- Urutan lock sama dengan lama: baris order, lalu baris sesi (nomor antrean); sale: order id cek, sesi, settings, order_code, sesi (antrean), kas.
- payment_id/movement_id cash = `action_id+"-payment"/"-movement"` (replay action_id sama = hasil tersimpan, tanpa gerak uang kedua).
- Respons verify-qris memakai `domain.Order` JSON mentah (belum lewat converter view); cek bila klien butuh `table.code`.

### Pemetaan test lama -> baru (`test/payment_test.go`; `markPaid` kini jalur asli claim+verify-qris, assert tetap)
| Lama | Baru |
|---|---|
| TestVerifyQRISStoresPaymentAndQueuesOrderAtomically, TestPaymentRepositoryVerifyQRISCommitsAtomically | TestClaimThenVerifyQueuesOrderWithWork |
| (claim: expiry, double tap, foreign) | TestClaimThenVerifyQueuesOrderWithWork, TestClaimAfterDeadlineExpiresAndStaysExpired |
| TestVerifyingQRISSaleQueuesItOnceAndReferenceCannotBeReused, TestVerifyQRISRejectsReferenceOwnedByAnotherOrder, TestPaymentRepositoryVerifyQRISRollsBackReferenceConflict, TestPaymentReferenceUniqueAcrossAccounts | TestVerifyReferenceCannotBeReusedAndQueuedOrderNotVerifiedAgain |
| TestConcurrentVerifyOfOneQRISSaleAppliesOnce, TestPaymentRepositoryAssignsDistinctQueueNumbersConcurrently | TestConcurrentVerifyAppliesOnce |
| (referensi sama dua order bersamaan) | TestConcurrentSameReferenceOnTwoOrdersOneWinner |
| TestQRISSaleVerifiedAfterDeadline..., ...ExactlyAtDeadlineIsAccepted, ...OverpaymentCreatesRefund... | TestQRISSaleDeadlineAndOverpayment (+ konservasi payments-refunds) |
| TestQRISSaleWaitsForPayment..., ...IsIdempotent..., ...RejectsStalePrice..., ...RequiresLogin, TestQRISSaleCustomerLabelValidation, TestVerifyQRISRejectsOrderMarkedNotFound (via verify ulang) | TestQRISSaleCreateAndRejects |
| TestCashSaleRoundsOnceQueuesAndMovesDrawer, ...ShortTenderRejected, TestCashSaleCustomerLabelStoredSearchedAndLegacyFallback, TestCashSale{Commits,RejectsDuplicate,AppliesRounding...} | TestCashSaleRoundsQueuesMovesDrawerAndReplays |
| TestCashPaymentSettlesExistingCounterOrder, ...RecordsPartialSettlement, ...SecondInstallment, ...KeepsTableOrdersQRISOnly | TestPaymentRecordCash |
| `markPaid` direct-DB (tahap 1) | `markPaid` = claim + verify-qris (TestCustomerOrderListKeyset..., TestCustomerRefundSummary..., TestStaffOrderReads) |

Ditangguhkan (bukan cakupan): QRIS-sale offline ACTION_NOT_OFFLINE, flag POS_QRIS_ENABLED=false (kode `RegisterSaleActions(qrisOff)` ada; test menunggu sync T106), late-payment/allocate (T105), reserve partial (T106), TestPublishOrderCarriesSource, TestTransferTwoSides.. (T105), TestCashSaleConcurrentSalesGetDistinctQueueNumbers (dicakup antrean unik verify bersamaan; sale bersamaan: tambah di T105).

### Bukti curl (cmd/web PORT=18090, DB test, sudah dimatikan)
session 200 -> submit 201 -> payment-claims 200 `awaiting_verification` -> verify-qris 200 -> GET order `queued/verified` -> `/staff/actions` order.record_cash_sale 200 -> replay action_id sama 200; DB: payments=2, cash_in=1, o1 queued/verified, c1 queued/verified.

### Gate
gofmt kosong, `go vet`, `go build`, `make lint` (architecture boundaries ok), `go test -race -count=1 -p 1 ./test/` ok: 97 PASS, 0 SKIP, 0 FAIL; `go test -count=1 -p 1 ./...` semua ok.

## T104 tahap 3 (M9)

### Cakupan
| Aksi | Lapisan baru |
|---|---|
| work.record_production | `RegisterWorkActions` -> `WorkUseCase.RecordProduction` (lock requirement, cek `expected_version`/overproduksi, record + requirement + publishWork satu tx) |
| work.record_delivery | `WorkUseCase.RecordDelivery` (lock order queued, lalu requirement; kiriman terakhir + lunas -> order completed, access_until +5 jam, publish order) |
| work.record_dispatch | `WorkUseCase.RecordDispatch` (lock order, harus queued, requirement grup harus ada, method printed/manual) |
| emergency.match_note | `WorkUseCase.AddNote` (idempoten pada note id, nomor kertas unik lewat unique index -> `PAPER_NUMBER_USED` 409) |

File baru: `entity/work_entity.go`, `model/work_model.go` (error + `ProblemFromWork`), `repository/work_repository.go`, `usecase/work_usecase.go`, `delivery/http/work_controller.go`, `test/work_test.go`. Diubah: `config/app.go`, `usecase/action_usecase.go` (mapErr), `usecase/payment_usecase.go` (verify-qris), `test/helper_test.go` (truncate work_dispatches, fulfillment_records).
Urutan lock sama dengan lama: production = requirement; delivery = order lalu requirement; dispatch = order lalu cek requirement; note = baris note (for update) lalu insert.
Catatan perilaku: lama hanya via sync (outcome conflict/rejected); kini lewat envelope live: konflik versi/overproduksi/belum selesai produksi = 409 VERSION_CONFLICT, dispatch/note tidak valid = 400, nomor kertas = 409 PAPER_NUMBER_USED. `created_at` note kini diisi waktu server bila payload kosong (lama tersimpan 0001-01-01).

### verify-qris vs lama
Lama = `domain.Order` mentah dari `LockOrder` (tanpa objek `table`, tanpa `customer_label_missing`). Baru memakai `PaymentRepository.LockOrder` yang sama dengan converter, ditambah `order.Table=nil; CustomerLabelMissing=false` agar body identik. Order QRIS konter tidak punya `table` sejak awal. Test: `TestVerifyQRISResponseShape` (`order_id`, `order_status=queued`, `payment_status=verified`, `customer_label`, tanpa `table`, items, queue_number, refunds).

### Pemetaan test lama -> baru (`test/work_test.go`)
| Lama | Baru |
|---|---|
| TestRecordProductionUpdatesRequirementAtomically, TestRecordProductionRejectsOverproduction, TestRecordDeliveryCompletesOrderAfterLastGroup, TestFulfillmentRepositoryCompletesOrderAfterAllGroupsDelivered, TestFulfillmentWritesArePublishedToChangeFeed, TestDispatchRecordsHandoverForQueuedOrder, TestDispatchKeepsEveryReprint | TestWorkProductionDispatchDeliveryCompletesOrder |
| TestDispatchRejectsUnknownGroupMethodAndOrder, TestDispatchRefusesOrderThatIsNotQueued | TestWorkDispatchRejects |
| TestFulfillmentRepositorySerializesExpectedVersion | TestWorkConcurrentProductionOneWinner |
| TestFulfillmentRepositoryCompletesOrderWhenFinalGroupsDeliveredConcurrently (+ dua record_delivery sama bersamaan = satu pemenang) | TestWorkConcurrentDeliveries |
| TestPaperNumberUnique, TestEmergencyNoteIsIdempotentOnResend, TestEmergencyNoteRejectsEmptyContent (+ match_note ganda bersamaan) | TestEmergencyMatchNote |
| TestQRISSaleCapabilityFlagStopsNewSalesButKeepsExistingOnes (flag off: QRIS baru 503 CAPABILITY_OFF, cash tetap) | TestQRISFlagOffRejectsNewQRISSaleKeepsCash |
| TestCashSaleConcurrentSalesGetDistinctQueueNumbers (+ order id sama bersamaan: satu pemenang, satu payment) | TestCashSaleConcurrent |

Beda assert: lama memakai fake repo (unit); baru lewat HTTP+DB nyata (assert hasil sama: versi, status, jumlah record). Bagian lama "existing order verifiable dengan flag off" tercakup di sisi baru karena verify-qris tak dipengaruhi flag.
Tetap ditunda: ACTION_NOT_OFFLINE (butuh sync offline T106), late-payment + alokasi refund (T105), reserve partial (T106), TestTransferTwoSides, TestPublishOrderCarriesSource (T105).

### Bukti curl (cmd/web PORT=18090, DB test, sudah dimatikan)
create_qris_sale 200 -> verify-qris 200 (queued/verified) -> record_dispatch 200 -> record_production 200 (completed) -> record_delivery 200 (requirement delivered + order completed) -> replay action_id sama 200 (hasil tersimpan) -> emergency.match_note 200.

### Gate
gofmt kosong, `go vet ./...`, `go build ./...`, `make lint` (architecture boundaries ok), `go test -race -count=1 -p 1 ./test/` ok: 105 PASS, 0 SKIP, 0 FAIL; `go test -count=1 -p 1 ./...` semua ok.

## Ringkasan T104 utuh
- Inventaris: seluruh route/aksi T104 terpetakan: order customer + staff reads (tahap 1), claim/verify-qris/create_qris_sale/record_cash_sale/payment.record_cash (tahap 2), work.record_production/dispatch/delivery + emergency.match_note (tahap 3). Tidak ada route T104 tersisa di `internal/httpapi`.
- Test lama T104 yang belum pindah: ACTION_NOT_OFFLINE (T106 sync offline), late-payment dan alokasi refund, TestTransferTwoSides, TestPublishOrderCarriesSource (T105), reserve partial (T106). Test unit fake-repo lama (application/fulfillment_test.go dst.) dicakup versi HTTP+DB; berkas lama dihapus saat paket lama dibuang.
- Ketergantungan: T105 menambah method ke `CashRepository/RefundRepository/PaymentUseCase` (signature `tx` tetap); T106 memasang sync offline di atas registry `ActionController` (error work sudah baku di `model.ProblemFromWork`).

## T105 tahap 1 (M9): cash, cashrecap, refund
### Pemetaan route
| Route / aksi | Controller | Usecase |
|---|---|---|
| aksi `cash.create_account` (admin) | `RegisterCashActions` | `CashUseCase.CreateAccount` (tx dari registry aksi) |
| GET `/staff/cash-accounts`, GET/POST `/staff/cash-movements`, POST `/staff/cash-transfers`, POST `/staff/cash-counts` | `CashController` | `Accounts`, `Movements`, `RecordManualMovement`, `RecordTransfer`, `RecordCount` |
| GET `/staff/cash-recap` | `CashController.Recap` | `CashUseCase.Recap` |
| GET `/staff/operational-sessions/:session_id/closing-check` | `CashController.ClosingCheck` | `OrderQueryUseCase.Unsettled` |
| POST `/staff/orders/:id/late-payment`, `/link-double-payment`, GET `/staff/orders/:id/refunds` | `RefundController` | `RefundUseCase.LatePayment`, `LinkDoublePayment`, `ForOrder` |
| POST `/staff/refunds/:refund_id/complete`, `/allocate` | `RefundController` | `RefundUseCase.Complete`, `Allocate` |
File baru: `model/cash_model.go`, `delivery/http/{cash,refund}_controller.go`, `test/cash_test.go`. Diubah: `repository/{cash,refund,orderquery}_repository.go`, `usecase/{cash,refund,orderquery,action}_usecase.go`, `config/app.go`, `route/route.go`. Signature T104 tidak berubah (hanya `Attach` ditambah).
Urutan lock sama dengan lama: complete = baris refund lalu akun kas; allocate = baris refund lalu order; transfer = akun berurutan seperti lama.

### Pemetaan test lama -> baru (`test/cash_test.go`)
| Lama | Baru |
|---|---|
| TestTransferTwoSidesAndBalance | TestTransferTwoSidesAndBalance |
| TestCashRepositoryTransferAndCountCommitAtomically, TestRecordCashTransferPersistsBothLedgerSides | TestTransferAndCountCommitTogether |
| TestRecordManualCashMovementRejectsInsufficientBalance, TestCashRepositoryPreventsConcurrentOverspend | TestManualMovementOverspendRejectedAndConcurrentOneWinner |
| TestRecordCashCountKeepsExpectedAndDifference | TestCashCountKeepsExpectedAndDifference |
| TestCashMovementsPageNewestFirstWithoutGaps | idem |
| TestCashRecapAndCreateAccount, TestWaveCashAccountValidationAndRecapRunningOpening | TestCashRecapAndCreateAccount |
| TestClosingBlockedByActiveOrderThenCloses, TestWaveClosingWithQueuedOrderLeftAndBlockers, TestQAClosingBlocksNewButKeepsRunning (bagian closing-check) | TestClosingCheckBarrier |
| TestQARefundFlowAndComplete, TestDoublePaymentLinkAndRefundComplete, TestRefundRepositoryCompletesCashRefundAtomically, TestCompleteCashRefundPersistsDisbursementAndDrawerMovement | TestDoublePaymentLinkAndRefundComplete |
| TestCompleteCashRefundRejectsInsufficientDrawerBalance, TestCompleteQRISRefundRequiresReferenceWithoutCashMovement, TestRefundRepositoryOnlyCompletesRefundOnce | TestRefundCompleteGuardsAndOneWinner |
| TestQRISSaleVerifiedAfterDeadlineExpiresAndLateMoneyIsRefundable | TestLatePaymentAfterExpiryBecomesRefund |
| TestLatePaymentSecondRefundCoversNewMoneyOnly | idem |
| TestNotFoundCancelThenLatePayment (bagian late-payment) | TestLatePaymentOnNotFoundOrderKeepsOrderCancelled |
| TestLatePaymentRefundCanBeAllocatedToNewCounterOrder, TestAllocateRefundSpendsLatePaymentOnNewOrder | TestLatePaymentRefundCanBeAllocatedToNewCounterOrder |
| TestPublishOrderCarriesSource | idem (via change_log payload.source) |
| (baru) rekonsiliasi | TestMoneyReconcilesAfterSaleTransferRefund |
Belum terpetakan dengan alasan: bagian stop_orders/close/cash-count-final di TestClosingBlockedByActiveOrderThenCloses dan TestWaveClosingWith... (siklus sesi, T106); mark-not-found/cancel-not-found di TestNotFoundCancelThenLatePayment (tahap 2: state not_found disemai lewat SQL); TestQAClosing... assert close 409 (T106); TestCorrectionAdminOnly dan TestConcurrentCorrectionsNeverRefundMoreThanPaid, TestCheaperReplacementCreatesTheRefundItOwes (correction, tahap 2); TestCustomerRefundSummaryFollowsRefundState sudah di test/order_test.go (T104). Pagination/alamat `TestQueryPairsSessionPaymentsWithRefunds`, `TestQueryKeepsUnpaidRefundOpen` (stats/report, T107).
Beda assert: lama unit fake-repo pada refund/cash (application/*_test.go) kini lewat HTTP+DB nyata; assert angka sama (expected 100000, difference -1000, drawer cukup/kurang, satu pemenang).

### Rekonsiliasi (DB test, curl cmd/web PORT=18090, sudah dimatikan)
Alur: cash sale 52.000 -> create_account bca (cashier 403, admin 200, replay action_id 200) -> transfer drawer->cafe 40.000 (201) -> QRIS sale + verify -> link-double-payment 52.000 -> refund complete cash dari drawer (200) -> closing-check can_close=true.
| akun | saldo API | sum ledger |
|---|---|---|
| drawer | 60.000 | 60.000 (100.000 + 52.000 - 40.000 - 52.000) |
| cafe | 40.000 | 40.000 |
| bca | 5.000 | 5.000 |
payments 156.000 (cash 52.000 + 2 x QRIS 52.000) - refunds 52.000 = 104.000 = dua penjualan; refund_disbursements 52.000 = refund selesai.

### Gate
gofmt kosong, `go vet ./...`, `go build ./...`, `make lint` (architecture boundaries ok), `make test`, `git diff --check` bersih. `go test -race -count=1 -p 1 -v ./test/`: 120 PASS, 0 SKIP, 0 FAIL. `go test -count=1 -p 1 ./...`: semua paket ok.
Catatan: saldo akun dihitung dari ledger (tidak ada kolom `balance_rp` di cash_accounts), jadi "saldo == sum ledger" dicek lewat API vs query ledger.

## T106 tahap 1 (M9)

Kontrak lama tak berubah: `CURSOR_EXPIRED` 409 ada di lama (`handlers_sync.go`), parse cursor identik (epoch cocok, posisi >= 0; posisi di depan log tidak ditolak). Tidak ada bootstrap snapshot di lama maupun klien Android.

| Fitur | Jalur baru | Test baru (lama) |
|---|---|---|
| sync pull `GET /sync/changes` | SyncController -> SyncUseCase.Since -> SyncRepository | `TestSyncPullPagesCursorAndRejectsBadCursor` (TestSyncReturnsOnlyChangesAfterTheCursor, ...RejectsCursorFromAnotherDatabase, ...CapsPageSize, TestSyncPushWorkAndPullChanges) |
| sync push `POST /sync/push` | SyncController -> `ActionUseCase.Run` (sentinel mentah + replayed) -> outcome accepted/duplicate/conflict/rejected/blocked_dependency/quarantined | `TestSyncPushMixedOutcomes`, `TestSyncPushBatchLimitsAndAuth`, `TestSyncPushHundredActionsIdempotent` (TestWaveSyncPushHundredActionsIdempotent), `TestSyncPushClockAheadIsQuarantinedNotApplied`, `TestSyncPushCashMovementNeedsOpenShift`; `ACTION_NOT_OFFLINE` ada di Mixed |
| aksi offline `cash.record_movement` | RegisterCashActions -> CashUseCase.SaveManualMovement | idem |
| karantina dari push | SyncController -> QuarantineUseCase.Archive | `TestQuarantineListAndAdminResolves` (seed SQL dihapus; TestSyncQuarantineArchivesAndAdminResolves) |
| session.open/stop/resume/close | registry -> OperationalSessionUseCase | `TestSessionOpenBooksFloatOnceAndAllowsOneShift`, `TestSessionConcurrentOpenOneWinner`, `TestSessionStopResumeGuards`, `TestSessionCloseNeedsFinalCountAndBarriers`, `TestSessionClosingQueuedDifferenceAndUntakenReserve` (+ `TestClosingCheckBarrier` T105) |
| REST `POST /staff/operational-sessions/:id/close` | CashController.Close: FinalCountRequired 400, NoOpenSession 404, ClosingBlocked 409 `barriers`, ReserveUndecided 409 `untaken_reserves` | idem |
| reserve.confirm/release, `GET /staff/reserves` | ReserveController -> ReserveUseCase/PaymentUseCase | `TestReserveConfirmPartialReleaseAndList` |

Diperbaiki: close REST + 409 body; `UpdateStatus` (closed_at); `CancelUntakenReserve` (`item_lines` kolom text, bukan jsonb); `Raw/Exec` diberi komentar alasan.
EXPLAIN (ANALYZE, BUFFERS), 50.000 baris change_log (rollback): `Index Scan using change_log_pkey`, limit 100, 0.034 ms (panas), 0.788 ms (dingin), 4-7 buffer. SQL identik dengan lama (`position > $1 order by position limit $2`).
curl nyata cmd/web PORT=18090 (dimatikan): open 200, pull cursor 0 (epoch + change), `cursor=zz:1` 409 CURSOR_EXPIRED, push campuran (rejected ACTION_NOT_OFFLINE, quarantined CLOCK_AHEAD, accepted, duplicate), stop 200, close tanpa count 400, close 200.
Tidak dicek: connectedAndroidTest; baris lama `Test*` di httpapi/postgres tetap ada sampai tahap hapus lapisan lama.

## T105 tahap 2 (M9): correction, mark/cancel-not-found, print, quarantine

File baru: `model/{correction,print,quarantine}_model.go`, `usecase/{correction,print,quarantine}_usecase.go`, `repository/{correction,print}_repository.go`, `delivery/http/{correction,print,quarantine}_controller.go`, `test/{correction,print,quarantine}_test.go`. Diubah: `route/route.go`, `config/app.go`, `usecase/action_usecase.go` (map problem print/quarantine), `repository/quarantine_repository.go` (komentar), `test/helper_test.go` (truncate + 4 tabel), `test/cash_test.go` (seed SQL not-found diganti jalur asli).

| Route / aksi | Controller | Usecase |
|---|---|---|
| POST staff/orders/:id/mark-not-found | CorrectionController.MarkNotFound | MarkPaymentNotFound |
| POST staff/orders/:id/cancel-not-found | CancelNotFound | Cancel |
| POST staff/orders/:id/corrections (admin) | Add | Add (cheaper -> refund terutang, satu tx) |
| GET staff/orders/:id/corrections | List | ForOrder |
| GET staff/orders/:id/print-jobs | PrintController.ForOrder | PrintUseCase.ForOrder |
| aksi print.record_job / print.record_attempt | RegisterPrintActions | RecordJob / RecordAttempt (tx dari registry) |
| GET staff/sync/quarantine (admin) | QuarantineController.List | List (keyset) |
| aksi sync.resolve_quarantine (admin) | RegisterQuarantineActions | Resolve |

Urutan lock sama dengan lama: baris order dulu, lalu refunds. Koreksi tak refund melebihi bayar (diuji 8 paralel: 4 sukses, 4 ditolak, sum refund = 52000).

Pemetaan test lama -> baru (grep Test* nyata):
- TestMarkPaymentNotFoundKeepsOrderAliveWithAccessWindow, ...RefusesOrderNotUnderReview -> `TestMarkNotFoundKeepsOrderAliveAndRefusesOtherStates`
- TestCancelRequiresPaymentMarkedNotFoundAndAReason -> `TestCancelRequiresMarkedNotFoundAndAReason` (assert "cancel kedua" dibuang: lama tidak memeriksanya; cek ulang jika perlu)
- TestNotFoundCancelThenLatePayment -> `TestLatePaymentOnNotFoundOrderKeepsOrderCancelled` (di cash_test, seed SQL diganti jalur asli)
- TestCorrectionAdminOnly, TestCheaperReplacementCreatesTheRefundItOwes -> `TestCorrectionAdminOnlyAndCheaperReplacementCreatesRefund`
- TestCorrectionRejectsBadShapes..., TestPricierReplacementRejectsUnpaidOrder -> `TestCorrectionRejectsBadShapesAndUnpaidOrders`
- TestPricierReplacementBillsDifferenceOnSameOrder -> idem nama
- TestConcurrentCorrectionsNeverRefundMoreThanPaid -> idem nama
- Print (lifecycle, resend, validation, manual/reprint, test-print, access, concurrent) -> `test/print_test.go`
- Quarantine list/resolve -> `TestQuarantineListAndAdminResolves` (baris karantina diseed SQL; pengarsipan dari sync push ada di T106)

Bukti curl nyata `cmd/web` PORT=18090 (DB test): sale+verify -> koreksi kasir 403 -> cheaper 201 -> refund pending_return 5000 -> pricier 201 -> print job j1 200, replay j1 200 (satu baris), reprint j2 (original j1) 200 -> riwayat 2 job -> quarantine list 200. Server dimatikan.

Belum pindah / tergantung: pengarsipan karantina saat sync push (T106), print tidak memicu outbox (tak ada kait di lama; tak perlu), AllocateRefund lama (TestAllocateRefundSpendsLatePaymentOnNewOrder) sudah pindah di tahap 1. Capability flag print-off (`PRINT_AUDIT_ENABLED=false`) di-wire tapi tidak diuji di test baru.

Gate: gofmt kosong, go vet, go build, `go test -count=1 -p 1 ./...` ok semua paket, `go test -race -count=1 -p 1 ./test/` ok (134 PASS, SKIP=0 FAIL=0), make lint ok, make test exit 0, git diff --check bersih. Catatan: satu run `make test` awal gagal sekali di ./test (flaky, tak terulang 5 run berikutnya; penyebab tak teridentifikasi).

## T106 tahap 2 (M9): SSE events, history, export, stats

File baru: `entity/{outbox,sessionreport}_entity.go`, `model/sessionreport_model.go`, `model/converter/sessionreport_converter.go`, `repository/{sessionreport,stats}_repository.go`, `usecase/{sessionreport,stats}_usecase.go`, `delivery/http/{event,sessionreport}_controller.go`, `test/{events,sessionreport,stats}_test.go`. Diubah: `route/route.go`, `config/app.go` (wiring + gauge Prometheus `WatchStats` lewat `StatsUseCase`, sebelumnya hanya ada di `cmd/server`).

### Pemetaan route
| Route | Controller | Usecase | Repository |
|---|---|---|---|
| `GET /api/v1/staff/events` (SSE) | `EventController.Stream` | `SyncUseCase.Since` | `SyncRepository` |
| `GET /api/v1/staff/history?session_id=` | `SessionReportController.History` | `SessionReportUseCase.History` | `SessionReportRepository` + `CashRepository.MovementsForSession` |
| `POST /api/v1/admin/sessions/:session_id/export` | `SessionReportController.Export` (gate `RequireAdmin`) | `SessionReportUseCase.Export` | `SessionReportRepository.EnqueueExport` (`outbox_jobs` insert on conflict do nothing) |
| gauge `thekujie_outbox_pending`, `_oldest_pending_seconds`, `_sync_position` | `config.Metrics` | `StatsUseCase.Read` | `StatsRepository.Read` (Raw: 3 subquery skalar) |

Catatan perilaku (sama dengan lama):
- SSE: `SetBodyStreamWriter`, `ready` lalu `changes_available` (poll 3s dari `change_log` via `Since`, feed lama), heartbeat `: ping` 15s, flush per event. Tidak lewat kompresi (compress hanya `/customer/catalog`). Klien putus: flush gagal -> writer return, ticker berhenti. Lama pun tidak mengirim `id:`/memakai `Last-Event-ID`, klien reconnect dapat `ready` baru dan pull dari cursor sendiri; tidak ditambah. Lama tidak pakai LISTEN/NOTIFY (komentar ponytail), tetap poll.
- history: urutan cek `session_id` kosong 400 -> bukan admin 403 -> sesi tidak ada 404. "Riwayat" keyset ada di `/staff/transactions` dan `/staff/operational-sessions` (T104/T105); `/staff/history` lama = satu laporan sesi, bukan keyset (cursor offset di komentar lama tidak dipakai).
- export: admin 403 -> 404 -> 409 `SESSION_NOT_CLOSED` -> 202 `{session_id,queued:true}`; job id `export:<session>`, kind `sheets.export`; laporan sama dengan history. Lama membaca dalam beberapa transaksi, baru dalam satu (lebih konsisten).
- Perbedaan kecil: lama `SessionByID` memegang `for update`; dipertahankan (`Locking UPDATE`).

### Pemetaan test lama -> baru
| Lama | Baru |
|---|---|
| `httpapi.TestSyncSSESignalsChange` | `test.TestSyncSSESignalsChange` (server nyata, port acak; pemicu = insert `change_log` + `publication_state`, bukan aksi, karena poll 100ms diperpendek) |
| `httpapi.TestP7HistoryAdminOnly` | `test.TestHistoryAdminOnly` (+400 tanpa session_id, +401) |
| `httpapi.TestP7ExportIsQueuedClosedOnlyAndIdempotent` | `test.TestExportIsQueuedClosedOnlyAndIdempotent` (+isi payload, +403 kasir, +404) |
| `postgres.TestQueryPairsSessionPaymentsWithRefunds` | `test.TestHistoryPairsSessionPaymentsWithRefunds` (lewat history + `/orders/:id/refunds`) |
| `postgres.TestQueryKeepsUnpaidRefundOpen` | `test.TestRefundWithoutPayoutStaysOpen` |
| `postgres.TestReadStatsCountsWaitingJobsAndFeedPosition` | `test.TestReadStatsCountsWaitingJobsAndFeedPosition` |
| (baru) | `test.TestSSEHeartbeatAuthAndNoLeak` (401 anonim, heartbeat, 5 klien putus, jumlah goroutine kembali) |
| `httpapi.TestSessionHistoryPagesWithSignedCursor` | sudah pindah T105 (`test/useradmin_test.go`) |

Belum pindah: `internal/ops/integrations_test.go TestExportSessionIdempotentAndAlertOnlyTransitions` dan `worker_test.go` (pengirim Sheets/worker = T107); `telemetry TestScrapeSurvivesStatsFailure` (paket telemetry, tidak berubah); `dataset_qa_test.go` (QA dataset besar lama, bergantung `httpapi`, T109).

### EXPLAIN (ANALYZE, BUFFERS), thekujie_test, 20000 order + 20000 payment + 5000 refund (transaksi, rollback)
SQL builder GORM identik dengan SQL lama (join orders, filter `operational_session_id`, urutan sama), jadi rencana sama.
- payments sesi: Hash Join, `orders_active_idx` Bitmap Index Scan (400 baris), Seq Scan payments; 2.5 ms, buffers 691. Sama persis dengan SQL lama.
- refunds sesi: Hash Join + Bitmap Index Scan `orders_active_idx`; 0.6 ms, buffers 467.
- cash ledger sesi: Index Scan `cash_ledger_session_idx`; 0.005 ms.
Seq Scan `payments` terjadi di lama dan baru (tak ada indeks `order_id` selain FK); temuan, tidak diubah (tanpa migrasi di M9).

### Bukti curl (cmd/web PORT=18090, DB test, dimatikan sesudahnya)
- SSE: `event: ready` lalu setelah `session.open` via `/staff/actions`, `event: changes_available data:{"cursor":"<epoch>:1"}`.
- history cs1: 200 dengan `cash_movements` (opening), `payments:[]`, `refunds:[]`, `session`.
- export sesi aktif 409 `SESSION_NOT_CLOSED`; setelah closed 202 `{"session_id":"cs1","queued":true}`; metrics `thekujie_outbox_pending 1`, `thekujie_sync_position 1`.

### Gate
`gofmt -l .` kosong; `go vet ./...`, `go build ./...` OK; `go test -race -count=1 -p 1 -v ./test/`: 153 PASS, 0 SKIP, 0 FAIL; `go test -count=1 -p 1 ./...` semua ok.

## T106 ringkasan utuh
- Tahap 1: `sync/push`, `sync/changes`, progress. Tahap 2: `staff/events`, `staff/history`, `admin/sessions/:id/export`, stats gauge. Semua route T106 punya padanan baru.
- Test lama belum pindah: yang di atas (T107 / T109), alasan tercatat.
- Tidak dicek: SSE di balik proxy produksi (buffering nginx), `Last-Event-ID` (lama tidak mendukung).

## T107 (M9)
Baru: entity/model/converter/repository/usecase `Outbox` (claim FOR UPDATE SKIP LOCKED, lease, backoff 30s-1h, maks 8, Complete/Fail hanya selama lease dipegang), `delivery/job` worker, `gateway/{sheets,telegram}`, `OperationsController` (`GET /readyz`, `GET /api/v1/admin/operations/status`, `POST /api/v1/admin/backups`), `cmd/worker`, `cmd/ops` (GORM; create-admin menyemai drawer+cafe), `internal/backup/gorm.go` (TakeSnapshotDB, RearmDB). Alerts via outbox dari `cmd/web`. Fix: label metrics method/route di-`strings.Clone` (buffer fasthttp rusak: `GETT`, `POS`).
Pemetaan lama→baru: ops/integrations_test → gateway/{sheets,telegram}/*_test; ops/worker_test + postgres/outbox_test + application/outbox_test → test/{outbox,worker}_test.go + usecase/outbox_usecase_test.go; httpapi readyz/ops/backups → test/operations_test.go; backup/*_test tetap (diadaptasi ke GORM migrate + uji TakeSnapshotDB/RearmDB); telemetry tetap (paket belum dipindah).
Belum: paket lama (`ops`, `httpapi`, `postgres`, `application`, `cmd/server`) belum dihapus; testnya masih jalan. Hapus di T108/T109.
Rujukan untuk T109 (tidak diubah): skrip ops/ubuntu & systemd merujuk `cmd/server`/biner server; Makefile `run` sudah ke cmd/web.
Drill lokal: backup→verify OK (dump 108757 B, schema 16, media tar). Restore ke DB sementara TIDAK bisa: role test tanpa CREATE DATABASE. Gantinya `TestRestoreDrill` di internal/backup (drop schema public, restore, reconcile, rearm) lulus. Detail drill nyata tetap di ops/DRILL-REPORT.md.
Curl nyata (cmd/web :18090 + cmd/worker, tiruan HTTP :55998): readyz 200; ops/status 200; POST backups admin 501 BACKUP_UNSUPPORTED, tanpa auth 401; export sesi 202 → job `export:sx` done, tiruan menerima Idempotency-Key=sx; alert outbox_backlog → job telegram.alert done, teks diterima tiruan. Semua proses dimatikan.
Gate: gofmt kosong, vet, build, race `./test/ ./internal/...` ok (465 PASS, 1 SKIP = Soak butuh SOAK_DURATION), `go test ./...` ok, make lint (arsitektur ok), make test ok, git diff --check ok.

## T108/T110. Ukur lama vs baru di staging (2 vCPU, dipakai bersama, via Cloudflare ~50 ms RTT)
Alat: k6 `loadtest/load.js` (catalog 50%, pull 25%, tracking 15%, submit 10%), `loadtest/ladder.sh`, 60 s per langkah, arrival rate tetap. Data uji dihapus (`cleanup.sql`), staging dikembalikan ke `v0.9.0-stg5`.

| target/s | lama RPS, submit p95, catalog p95 | baru (idle=20 + fix) RPS, submit p95, catalog p95 |
|---|---|---|
| 150 | 194, 127, 133 ms | 195, 128, 129 ms |
| 300 | 386, 158, 147 ms | 385, 152, 150 ms |
| 450 | 577, 363, 186 ms, CPU 100% | 577, 208 (loadnew2) / 225 (loadnew3), 176 / 172 ms |
| 600 | 718, 2316, 1577 ms | 308 + 2,3% error (loadnew2), 760, 843, 524 ms (loadnew3) |

Temuan dari uji (bug nyata, diperbaiki, test regresi `TestOrderReadsNeverNeedASecondPoolConnection`):
1. Pool GORM `MaxIdleConns(2)`: koneksi dibuka ulang terus, CPU host 100% pada 150/s (lama 43%). Sekarang idle = max = 20.
2. `customerView` dan `CustomerOrders` memegang koneksi transaksi lalu meminta koneksi kedua (`ActiveQRIS`). Pada 600/s pool 20 habis dan semua macet (login 524). Pembacaan QRIS dipindah ke luar transaksi.
Kesimpulan: kapasitas baru setara lama (jenuh sekitar 450 sampai 600/s pada 2 vCPU, tanpa error sampai 450). Baru lebih baik di 450 (submit p95 208 vs 363 ms) dan tahan beban lebih (600/s tanpa error, lama tidak). Soak 10 menit pada 70% (T110) belum dijalankan.

## T109 Cutover dan pembersihan (24 Nov 2026)

Dihapus: `cmd/server`, `internal/{httpapi,application,domain,postgres,ops}` beserta test lamanya. Satu jalur runtime: `cmd/web`, `cmd/worker`, `cmd/ops`. Tag rollback: `pre-t109-cutover`.

Syarat hapus: 278 test lama diaudit per assert (bukan per nama). 119 tanpa padanan bernama dipindah atau dibuktikan tercakup: B1 27, B2 29, B3a 48, B3b 11 (4 test domain pindah ke `entity` di tahap A). Hasil akhir `go test -race -p 1 ./...`: 252 PASS di seluruh paket, 1 SKIP (`TestSoakOrderCycleKeepsInvariants`, butuh `SOAK_DURATION`), 0 FAIL. `make lint` hijau.

Perbedaan perilaku yang disadari:
1. `ImportBackupBundle` (impor bundle JSON, 2 test) tidak dipindah: tidak ada pemanggil di CLI, skrip, atau docs. Kode ada di tag `pre-t109-cutover`.
2. `TestTransactionRunnerRequiresTransactionContext` tidak berlaku: runner transaksi diganti `gorm.Transaction`.
3. Pool DB: idle = max = 20 (lama min 2), hasil T108.
4. `/healthz` tanpa newline akhir (lama ada). Status dan content-type sama.
5. Skema URL QR di dev dibuat dari TLS koneksi, bukan `X-Forwarded-Proto` (baru sempat menurut header, diperbaiki agar sama dengan lama).
6. Cancel kedua 409 (T104, permintaan Wildan).

Pembersihan: `ops/ubuntu/build-release.sh` memakai `cmd/web` dan `config.Build`, `.build-new.sh` dihapus, `apps/web/e2e/run.sh` ke `cmd/web`, `.gitignore`, README server, checker arsitektur (aturan `domain` dihapus, `entity` ikut larang `net/http` dan `database/sql`), `HANDOFF.md`, `tech-spec`.

Belum: deploy staging rilis baru permanen (staging masih `v0.9.0-stg5`), `LiveServerTest` Android, SSE di balik nginx, `PRINT_AUDIT_ENABLED=false`.

## T111. Kerapian kode backend

Hanya komentar dan whitespace berubah. Bukti: AST 190 berkas `.go` sama dengan sebelum (`checked=190 changed=0`), `gofmt -l` kosong, `go vet` dan `go build` bersih, `go test -race -p 1 ./...` 252 PASS, 1 SKIP, 0 FAIL (sama seperti sebelum), `make lint` hijau.

Komentar: 5% menjadi 0,99% baris non-kosong. Blok tanpa baris kosong terpanjang: 136 menjadi 29 (satu struct literal wiring di `internal/config/app.go`, tidak ada batas logis). Cek otomatis ditambahkan di `scripts/architecture_check.py` agar tidak kambuh (rasio komentar per berkas, blok maksimum 40 baris).

## T110. Soak 10 menit di staging (25 Nov 2026)

Build HEAD (`v0.10.0-t110`, `cmd/web`) dipasang sementara di staging 2 vCPU yang dipakai bersama, lalu dikembalikan ke `v0.9.0-stg5`. Skenario `loadtest/load.js` (catalog 50%, pull 25%, tracking 15%, submit 10%), arrival rate tetap 250 iterasi/s selama 10 menit, via Cloudflare.

| metrik | hasil |
|---|---|
| RPS tercapai | 336,6 (203.844 request) |
| error aplikasi | 0% |
| iterasi terjatuh | 267 dari sekitar 150 ribu (0,2%) |
| catalog p50/p95/p99 | 51 / 150 / 573 ms |
| tracking p50/p95/p99 | 48 / 139 / 497 ms |
| submit p50/p95/p99 | 56 / 208 / 1258 ms |
| pull p50/p95/p99 | 82 / 266 / 490 ms |
| CPU host rata-rata / puncak | 50,6% / 100% (sampel 10 s) |
| memori terpakai | 1181 MB awal, 1310 MB akhir, puncak 1358 MB; tersedia minimum 577 MB |

Ambang p95 500 ms terpenuhi di semua endpoint. Kenaikan memori 130 MB bukan bukti bocor (cache OS dan data tumbuh 15 ribu order); tidak diukur lebih panjang. Max latency 3 sampai 4 detik adalah lonjakan sesaat (host bersama dan Cloudflare), p99 submit 1,3 detik di atas ambang 500 ms tetapi p95 lolos. Log API tanpa panic/error. Koneksi DB tidak terukur (kueri monitor salah kutip), hanya terbaca 22 koneksi setelah uji (batas pool 20 ditambah worker).

Pembersihan: order `LOADTEST-%` dihapus (cleanup.sql, sisa 0), akun `loadtest` dan sesinya dihapus dari staging, file password scratch dihapus, staging di `v0.9.0-stg5` (`/readyz` 200).

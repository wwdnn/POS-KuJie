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

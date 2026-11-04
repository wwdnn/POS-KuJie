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

# The Kujie server

Fiber, GORM, PostgreSQL. Layout and layer rules: `docs/tech-spec.md` §3.1.

```sh
make -C ../.. run     # cmd/web, reads config.json and DATABASE_URL
make -C ../.. test    # ./test and unit tests, needs DATABASE_URL (scripts/dev-db.sh test-url)
```

Binaries: `cmd/web` (API), `cmd/worker` (outbox), `cmd/ops` (backup). Migrations: `db/migrations`. Evidence per task: `REPORT.md`.

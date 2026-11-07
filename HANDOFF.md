# HANDOFF — TheKujie (sesi 2026-11-07)

Catatan pindah konteks. Baca ini dulu setelah `/new`, lalu lanjut dari bagian "Sisa Pekerjaan".

## Keadaan terverifikasi sekarang

- Branch `main`, commit terakhir `61e61ec`. **Semua T000–T017 belum di-commit.**
- PostgreSQL development **sudah jalan dan dipakai**:
  - `scripts/dev-db.sh setup|check|url|test-url`, kredensial di `~/.pgpass` (chmod 600, di luar Git).
  - `scripts/dev-db.sh check` → `thekujie@thekujie_dev`, `thekujie@thekujie_test`.
  - Server nyata hidup: `DATABASE_URL="$(scripts/dev-db.sh url)" go run ./cmd/server` → `/readyz` 200 `{"status":"ready"}`, 37 tabel termigrasi.
  - Scratch PostgreSQL port 55432 sudah dihentikan dan dihapus.
- **T017 cutover selesai**: `internal/httpapi` tidak lagi menyentuh `internal/store` sama sekali.
  - `cmd/server/main.go` PostgreSQL-only, `httpapi.NewRouterWithServices(logger, services, pool)`; `DATABASE_URL` wajib.
  - `NewRouter`/`NewRouterWithReadiness` dihapus.
  - Handler kas, action, sync, ops, customer, edgecase, verify semua lewat `application.Services`.
  - Baru: `internal/postgres/catalogadmin.go`, `CashRepository.Accounts/Movements/MovementsForSession`, `application.SyncOutcome/MaxPushBatch/SyncPushTypes`.
  - Backup HTTP → 501 `BACKUP_UNSUPPORTED`; status operasi lapor `managed_externally` (ditandai `ponytail:`).
- Test hijau terhadap database asli:
  `go test ./internal/postgres ./internal/application ./internal/domain ./internal/store -count=1` → semua `ok`.

## Sisa Pekerjaan (urut)

1. **Test `internal/httpapi`** — 12 berkas, ~2.390 baris, masih memanggil `NewRouter` lama. Tulis ulang di atas PostgreSQL + `NewRouterWithServices`. Ini satu-satunya yang membuat `go vet ./...` dan `go test ./...` merah.
2. Gate penuh: `gofmt -l internal/`, `go vet ./...`, `go test -race -count=1 ./internal/...`, `make test && make lint && git diff --check`.
3. Catat evidence di `apps/server/REPORT.md`, ringkasan ke vault.
4. Commit T000–T017.
5. T026 sync kedua, T071 worker outbox.
6. T040–T047 parity UI Android dengan `mockup/kujie-cashier.html`; UAT di HP fisik `RR8RC0EWJ4R` (Samsung SM-A325F, Android 13).

## Perintah yang dipakai

```bash
export DATABASE_URL="$(scripts/dev-db.sh url)"        # server dev
export DATABASE_URL="$(scripts/dev-db.sh test-url)"   # go test

export JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home
export ANDROID_HOME=/opt/homebrew/share/android-commandlinetools
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"
adb reverse tcp:8080 tcp:8080
./gradlew clean :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
adb -s RR8RC0EWJ4R install -r app/build/outputs/apk/debug/app-debug.apk
```

## Aturan yang berlaku

- Jangan pernah mengetik sandi/credential; kredensial hanya lewat `~/.pgpass` dan environment.
- Keputusan desain diajukan sebagai 2–4 opsi + trade-off + rekomendasi, bukan diputuskan sendiri.
- Perubahan sinkron dengan `docs/` dan tidak melompati dependency task di `docs/tasks.md`.

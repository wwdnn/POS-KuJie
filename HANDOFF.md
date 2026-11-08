# HANDOFF TheKujie (diperbarui 2026-11-08)

Baca ini dulu setelah `/new`, muat skill `thekujie-task-workflow`, lanjut dari "Sisa".

## Keadaan

- Branch `main`, commit terakhir `c65d033` (T036). Tree bersih.
- Selesai: server T000–T017, T020–T026, T070–T073, T080. Web T030–T036. Detail per task ada di `apps/server/REPORT.md` dan `apps/web/REPORT.md`.
- Sisa: **T040–T047 Android**, T081–T083.
- Server tuntas kecuali soak 8 jam di staging (tugas Wildan): `SOAK_DURATION=8h go test -race -timeout 9h -run Soak ./internal/httpapi`.
- Belum teruji: Safari iPhone dan Chrome Android fisik, foto dan QR asli, pembaca layar, deploy host (`caddy validate`, `systemd-analyze verify`).

## Kontrak API untuk Android

- `POST /api/v1/customer/orders` wajib `Idempotency-Key` (= `order_id`). `POST /sessions` tidak butuh CSRF (ia menerbitkannya).
- Batas keranjang: jumlah 99, catatan 200 karakter. `takeaway_fee_rp` dari `GET /customer/service-status` dan ada di order.
- Order memuat `payment_instructions {merchant_name, qr_url}` (bisa `null`), gambar di `GET /api/v1/customer/qris-image`. Countdown pakai `meta.server_time`, bukan jam HP.
- Hasil kirim tak pasti: cek `GET /submissions/{id}` dulu sebelum kirim ulang (401/404 = belum ada pesanan).
- `GET /api/v1/staff/cash-movements` mengembalikan `{items,next_cursor}`.
- Deploy: `CURSOR_SECRET` wajib; `QRIS_MERCHANT_NAME` dan `QRIS_IMAGE_FILE` diisi Wildan.

## Perintah

```bash
export DATABASE_URL="$(scripts/dev-db.sh url)"        # server dev
export DATABASE_URL="$(scripts/dev-db.sh test-url)"   # go test, selalu -p 1
make test; make lint

export JAVA_HOME=/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home
export ANDROID_HOME=/opt/homebrew/share/android-commandlinetools
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"
adb reverse tcp:8080 tcp:8080
./gradlew clean :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
adb -s RR8RC0EWJ4R install -r app/build/outputs/apk/debug/app-debug.apk   # Samsung SM-A325F, Android 13
```

Android: parity UI dengan `mockup/kujie-cashier.html`, UAT di HP fisik di atas.

## Aturan

- Kredensial hanya lewat `~/.pgpass` dan environment, jangan diketik atau dicommit.
- Keputusan desain: 2–4 opsi + trade-off + rekomendasi, bukan diputuskan sendiri.
- Perubahan sinkron dengan `docs/`, tidak melompati dependency di `docs/tasks.md`.
- Test mengikuti spec, bukan perilaku lama. Jangan filter output tes terlalu ketat.
- Tes server menghapus isi DB test.

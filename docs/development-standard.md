# Standar Development TheKujie

Berlaku untuk seluruh perubahan di `apps/server`, `apps/web`, dan `apps/android`. Dokumen ini wajib. Pelanggaran ditolak saat review.

Acuan arsitektur lengkap: [tech-spec](tech-spec.md), bagian 3.

## Prinsip umum

1. Layer menjawab jenis tanggung jawab. File dan package dinamai berdasarkan fitur bisnis.
2. Arah dependensi: presentation/transport → application → domain. Infrastructure mengimplementasikan port dari application/domain.
3. Domain tidak mengetahui HTTP, SQL, browser, Android, filesystem, printer, atau integrasi.
4. UI dan handler tidak memuat aturan bisnis serta tidak mengakses DB/network secara langsung.
5. Satu fakta memiliki satu pemilik resmi. Server memiliki fakta transaksi; browser/Room hanya memiliki draf, cache berlabel, dan outbox.
6. Dependensi lintas fitur melalui use case atau port, bukan storage internal fitur lain.
7. Satu file satu alasan berubah. File sekitar 300 baris ditinjau untuk dipecah berdasarkan tanggung jawab, bukan dipotong mekanis.
8. Nama fase, task, aktor umum, dan folder `util` tidak dipakai sebagai penampung lintas fitur.
9. Abstraction dibuat hanya pada boundary nyata atau saat substitusi diperlukan. Tidak membuat interface untuk satu fungsi internal.
10. Perubahan perilaku memakai test-first. Test harus gagal karena perilaku belum ada sebelum production code ditulis.

## Backend Go

Struktur target:

```text
apps/server/
  cmd/
    server/       composition root API
    worker/       composition root pekerjaan pendukung
  internal/
    domain/       model dan aturan murni per fitur
    application/  use case dan port
    httpapi/      adapter masuk REST/SSE
    postgres/     adapter keluar PostgreSQL dan migration
    ops/          media, backup, ekspor, alert
    config/       parsing dan validasi konfigurasi
```

`internal/store` (compatibility path JSON) sudah dihapus; PostgreSQL adalah satu-satunya jalur runtime.

### Rules

- `domain` hanya memakai stdlib yang murni. Dilarang mengimpor `net/http`, SQL driver, `httpapi`, `postgres`, `ops`, atau `store`.
- `application` mengatur permission bisnis, transaksi, idempotensi, serta koordinasi repository. Dilarang parsing HTTP dan query SQL.
- `httpapi` menangani auth transport, DTO, validasi bentuk, body limit, dan problem+json. Dilarang menghitung total atau mengubah state lewat map/repository langsung.
- `postgres` menangani SQL, locking, constraint mapping, transaction runner, serta keyset query. Dilarang menentukan role atau state transition bisnis.
- `ops` hanya berjalan lewat job setelah commit untuk integrasi yang bukan bagian transaksi utama.
- `cmd` hanya wiring, config, lifecycle, dan graceful shutdown.
- Handler bernama `handlers_<fitur>.go`. Use case, domain, dan repository bernama fitur, bukan fase.
- Satu mutasi lintas modul dikoordinasikan satu application use case dan satu transaksi.
- Domain test tanpa DB. Application test memakai fake port kecil. PostgreSQL memakai integration test. Handler memakai contract test.

## Web Preact dan TypeScript

Struktur target:

```text
apps/web/src/
  app.tsx                route parser dan composition root
  pages/                 container state, efek, koordinasi
  components/customer/   komponen presentasional per fitur
  lib/                    API adapter dan aturan murni
  styles/                 token, base, component, page styles
  assets/                 font dan fallback statis
```

### Rules

- `app.tsx` membaca hash, memilih page, dan wiring adapter. Dilarang memuat bisnis atau JSX layar penuh.
- `pages` memiliki state layar, efek, polling, API/persistence orchestration. Markup kompleks dipindahkan ke komponen.
- `components` menerima props dan memancarkan event. Dilarang mengimpor API, fetch, sessionStorage, atau menjalankan polling.
- `lib/api.ts` menjadi satu-satunya tempat fetch, DTO parser, timeout, abort, dan transport error.
- `lib/persistence.ts` menjadi satu-satunya tempat sessionStorage serta migrasi envelope.
- Aturan cart, route, status, dan polling policy berupa fungsi murni teruji.
- Raw enum backend tidak tampil di JSX. Nominal, fee, deadline, antrean, dan status resmi berasal dari server.
- Warna, spacing, radius, dan typography memakai token CSS. Dilarang nilai visual ad hoc pada JSX.
- Test berdampingan. Vitest tanpa globals wajib `cleanup()` dan `vi.restoreAllMocks()` pada `afterEach` bila menyentuh DOM/mock.

## Android Kotlin

Struktur target:

```text
com.thekujie.pos/
  ui/           Activity, renderer, immutable screen state
  application/  controller, use case, repository port
  domain/       model dan aturan murni
  data/
    api/        HTTP, DTO, parser
    room/       entity, DAO, migration
    repository/ adapter repository
    sync/       durable outbox dan cursor
    auth/       Keystore token
    printer/    Bluetooth dan ESC/POS
```

### Rules

- Activity hanya binding View, render, event, navigasi, dan modal.
- `ui` dilarang mengimpor DAO, `JSONObject`, `HttpURLConnection`, atau `BluetoothSocket`.
- `application` mengoordinasikan use case, stable identity, repository, dan state reduction. Dilarang mengimpor Android View, SQL, JSON, atau Bluetooth.
- `domain` tidak mengimpor `android.*`, Room, network, atau waktu global langsung.
- `data/api` tidak menentukan label atau state visual.
- `data/room` tidak menentukan permission atau transition bisnis.
- Repository mengembalikan model domain/application, bukan DTO atau JSON.
- Write lokal penting memakai `@Transaction`. Retry memakai action/object ID awal yang sama.
- Dilarang `GlobalScope`, network main thread, `URL.readText`, destructive migration, cleartext release, dan singleton DB dari renderer/controller.
- Test JVM mengikuti package production. Migration, Keystore, layout, process death, serta offline diuji instrumented dan pada perangkat fisik.

## Ownership state

| Fakta | Pemilik resmi | Cache/draf |
|---|---|---|
| user, role, sesi staf | server | Keystore dan UI state Android |
| meja/customer session | server | cookie browser |
| katalog, harga, fee | server | browser/Room cache |
| cart atau draf belum dikirim | browser atau Room | bukan fakta server |
| order, payment, refund, antrean, progress | server | browser query state/Room cache |
| outbox dan print queue fisik | Room Android | server menyimpan processed action/audit |
| kas, opening, closing | server | Room cache |

## Definition of done

- Task menyebut fitur/layer, sumber state, kontrak, transaksi/idempotensi, migration/rollback, serta test.
- Perubahan baru memiliki test yang terbukti gagal lebih dulu, lalu lulus.
- Server: `go test -count=1 ./...`, race test, `go vet ./...`.
- Web: `pnpm test`, `pnpm typecheck`, `pnpm build`.
- Android: clean unit test, lint, assemble; perangkat fisik untuk acceptance.
- `make test`, `make lint`, dan `git diff --check` lulus.
- Bukti aktual ditulis ke `apps/*/REPORT.md`.
- Commit hanya atas instruksi pemilik. Format: `<type>(<scope>): <ringkasan>`, tanpa nomor fase.

## Review checklist

- [ ] Nama file/package berbasis fitur, bukan fase/task
- [ ] Domain tidak mengimpor layer luar
- [ ] Handler/page/Activity/renderer tidak memuat aturan bisnis
- [ ] UI tidak mengakses DB/network langsung
- [ ] Adapter tidak menentukan permission atau transition bisnis
- [ ] Modul tidak membaca storage internal modul lain
- [ ] Satu fakta tidak memiliki dua sumber resmi
- [ ] Mutasi memiliki transaction boundary dan stable idempotency identity
- [ ] Migration dan rollback menjaga fakta transaksi
- [ ] Test membuktikan behavior dan gagal sebelum implementasi
- [ ] Tidak ada abstraction, dependency, atau folder kosong untuk kebutuhan hipotetis
- [ ] Dead code dan jalur mutasi ganda tidak tersisa

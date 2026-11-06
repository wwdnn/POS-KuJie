# Standar Development TheKujie

Berlaku untuk semua perubahan kode di `apps/server`, `apps/web`, `apps/android`. Dokumen ini adalah standar wajib; pelanggaran ditolak saat review.

## Prinsip umum

1. **Layered architecture.** Setiap platform punya lapisan dengan tanggung jawab tunggal, dependensi hanya boleh mengarah ke dalam (UI → domain → infrastruktur), tidak pernah sebaliknya.
2. **File dinamai per fitur, bukan per fase/tiket.** Nama fase (P4/P6/P7) adalah artefak perencanaan, bukan struktur kode.
3. **Satu file satu alasan berubah.** Handler HTTP tidak berisi logika bisnis; logika bisnis tidak tahu HTTP.
4. **Ukuran maksimal wajar per file: ±300 baris.** Lebih dari itu, pecah per fitur/sub-domain.
5. **Ganti bahasa = ganti nama file.** Tidak pernah `pN.go`.

## apps/server (Go)

Layout:
```
internal/
  domain/    tipe + konstanta + validasi murni (tanpa I/O, tanpa framework)
  store/     state + mutation engine per fitur (order.go, payment.go, cash.go, ...)
  httpapi/   transport: parsing request, auth, response shape (handlers_<fitur>.go)
  ops/       integrasi eksternal (backup, webhook, alert)
cmd/server/  main
```

Aturan:
- Handler file: `handlers_<fitur>.go` (customer, staff_orders, cash, ops, sync, edgecases, actions). Test: `handlers_<fitur>_test.go` berdampingan.
- Wiring router di `server.go` (dulu router.go).
- Store file per fitur: `order.go`, `payment.go`, `paymentedge.go` (edge case pembayaran), `cash.go`, `catalog.go`, `sync.go`, `work.go`, `backup.go`. Tidak ada `customer.go` raksasa; "customer" adalah aktor, bukan fitur.
- Domain murni: tidak boleh `import net/http`, tidak boleh akses `store`.
- httpapi tidak memanipulasi state store secara langsung lewat map; lewat method CustomerStore/CashStore.
- Persistence (`STATE_FILE`) tetap di `store/backup.go`; middleware di `server.go`.
- Validasi: `DisallowUnknownFields` tetap default untuk semua endpoint.
- Nama fungsi mount: `mount<Fitur>` (mountCash, mountOps), bukan `mountP<n>`.

## apps/web (Preact + TypeScript)

Layout:
```
src/
  pages/       container component: state + efek + koordinasi (MenuPage.tsx)
  components/  presentasional per aktor
    customer/  MenuBrowser, CartView, OrderStatus, OrdersList, OptionSheet, TableConfirm
  lib/         api client, cart logic (murni, teruji)
  app.tsx      routing hash
```

Aturan:
- `pages/` = container: memegang state, panggilan `api`, efek polling/timer; TIDAK menulis JSX panjang inline, hanya compose komponen dari `components/customer/`.
- `components/customer/` = presentasional: props in → JSX out, tanpa `api` import, tanpa efek samping. Boleh `formatRupiah` dari lib.
- `lib/` murni dan teruji unit; `lib/api.ts` satu-satunya tempat fetch.
- Test berdampingan: `X.test.tsx` untuk `X.tsx`; `cleanup()` + `vi.restoreAllMocks()` wajib di `afterEach` (vitest tanpa globals).
- Routing tetap hash-based di `app.tsx`; tambah rute baru = tambah parse di situ, bukan efek samping di page.

## apps/android (Kotlin)

Layout:
```
java/com/thekujie/pos/
  ui/      Activity + view helper (LoginActivity, ..., TicketBuilder)
  domain/  aturan murni (PosRules, SessionRules, SyncRules)
  data/    Room + repository + sync engine + parser QRIS
```

Aturan:
- Activity hanya: binding view, ambing state, render, navigasi. Logika keputusan → `domain/` (fungsi murni), akses data → `data/`.
- Manifest pakai `.ui.NamaActivity`.
- Parser/format yang dipakai view boleh di `ui/` (TicketBuilder) jika tidak menyentuh Room.
- Test JVM: `app/src/test/` meniru struktur package.
- Belum ada lokal SDK: perubahan diverifikasi via HP fisik (adb), JDK 17 via toolchain gradle saat itu.

## Definisi selesai (semua platform)

- Test hijau: server `go test ./...`, web `pnpm test && pnpm typecheck && pnpm build`, android (menunggu HP).
- `gofmt` bersih, `go vet` bersih.
- File baru mengikuti penamaan dokumen ini; kalau tidak, rename dulu sebelum PR.
- Commit: `<type>(<scope>): <ringkasan>` tanpa nomor fase.

## Review checklist

- [ ] Nama file = fitur, bukan fase
- [ ] Handler tak berisi logika bisnis, store tak tahu HTTP
- [ ] Page = container, komponen presentasional tanpa efek samping
- [ ] Activity tanpa logika keputusan; domain murni
- checklist ini bagian dari review pra-commit SOP vault

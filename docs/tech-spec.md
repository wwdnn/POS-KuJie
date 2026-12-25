# Tech Spec The Kujie

Status: **Disetujui Wildan, 6 November 2026**

Revisi: 6 November 2026

Acuan yang disetujui:

- [product-spec](product-spec.md), 6 November 2026
- [features](features.md), 6 November 2026
- System Design The Kujie: modular monolith Go, PostgreSQL, Preact, Kotlin/Room, REST dan SSE

Dokumen ini menetapkan target teknis untuk penyelarasan web dan Android terhadap mockup serta menutup gap backend aktual. Kode saat ini tetap sumber kebenaran mengenai perilaku yang sudah ada. Tech spec ini menjadi sumber kebenaran untuk perubahan berikutnya setelah disetujui.

## 1. Kondisi awal dan target

### 1.1 Kondisi kode aktual

- Server berupa modular monolith Go dengan layer `entity`, `model`, `usecase`, `repository`, `delivery`, dan `gateway` (arsitektur acuan Fiber/GORM, §3.1).
- Runtime server memakai PostgreSQL lewat GORM (migrasi `db/migrations`). Store memori dan `STATE_FILE` sudah dihapus di T109.
- Web memakai Preact, TypeScript, Vite, CSS tunggal, dan adapter API manual.
- Android memakai Kotlin/XML, Room 2.6.1, `HttpURLConnection`, JSON manual, serta beberapa Activity terpisah.
- Fungsi inti pesanan meja, klaim/verifikasi QRIS, POS tunai, antrean, sync, kas, closing, persistence, backup, dan integrasi sebagian sudah ada.
- UI web baru mengikuti sebagian alur mockup. UI Android masih form dan Activity operasional dasar, belum shell enam halaman.

### 1.2 Target arsitektur

```text
Browser pelanggan ─HTTPS─┐
                         ├─ Caddy ─ Go API modular monolith ─ PostgreSQL
Android kasir/admin ─HTTPS┘                 │
                                            ├─ persistent job worker
                                            ├─ media filesystem
                                            └─ Sheets, Drive, Telegram

Android: XML View shell ─ repositories ─ Room/outbox ─ API
Web: route pages ─ presentational components ─ typed API adapter
```

- Server resmi: waktu, role, harga, status, pembayaran, antrean, kas, versi, dan audit.
- Room resmi untuk fakta lokal yang belum dikirim, draf, cursor, cache, outbox, dan print queue. Label UI wajib membedakan lokal dari diterima server.
- SSE hanya sinyal. Android mengambil data resmi melalui REST sejak cursor terakhir.
- Integrasi eksternal dan printer tidak berada dalam transaksi utama.
- Reserve tetap tidak aktif.

## 2. Prinsip implementasi

1. Perubahan bisnis melewati use case dan transaksi, bukan handler atau View.
2. Satu tindakan memakai satu identitas tetap sejak sebelum I/O sampai hasil final.
3. Catatan uang, pembayaran, refund, koreksi, opening, closing, dan audit bersifat append-only.
4. Status pembayaran, pengerjaan, pencetakan, serta sinkronisasi disimpan sebagai dimensi terpisah.
5. Perubahan skema bersifat expand, migrate, verify, contract. Tidak ada destructive migration untuk fakta transaksi.
6. Kontrak baru additive minimal satu siklus Android agar APK stabil sebelumnya tetap berjalan.
7. Tidak menambah framework bila stdlib atau native platform cukup.
8. Mockup menentukan hierarchy dan perilaku visual. Mockup tidak menentukan nominal, credential, atau state produksi.

## 3. Arsitektur per platform

Arsitektur wajib berbentuk layered architecture dengan modul bernama fitur. Layer menjawab **jenis tanggung jawab**, sedangkan nama file menjawab **fitur bisnis**. Nomor fase, nomor task, aktor umum seperti `customer`, dan nama layar tidak boleh menjadi tempat menumpuk seluruh logika.

Aturan dependensi bersama:

```text
Presentation/transport → application → domain
                              ↓
                    ports/interfaces
                              ↑
             infrastructure/data adapters
```

- Domain tidak mengimpor presentation, transport, database, Android, browser, atau integrasi.
- Application mengoordinasikan use case dan hanya bergantung pada domain serta port.
- Infrastructure mengimplementasikan port. Infrastructure tidak dipanggil langsung oleh UI atau handler.
- Presentation/transport menerjemahkan input dan output. Layer ini tidak memutuskan aturan bisnis.
- Wiring dilakukan hanya pada composition root setiap aplikasi.
- Dependensi silang fitur hanya melalui kontrak application/domain yang jelas, bukan membaca tabel, store, state, atau komponen fitur lain secara langsung.

### 3.1 Backend Go

Backend wajib mengikuti **satu arsitektur acuan**: repo `golang-clean-architecture` (Fiber, GORM, logrus, viper, validator). Struktur folder, nama layer, pola constructor, dan `config.Bootstrap` sama persis agar siapa pun dapat menebak lokasi kode dari nama fitur. Keputusan ini menggantikan bentuk `httpapi/application/domain/postgres` dan prinsip "tanpa framework" untuk backend saja (disetujui Wildan, 24 November 2026). Aturan lintas platform di §3.4 dan kontrak API di §7 tidak berubah.

#### 3.1.1 Bentuk arsitektur

Tetap satu modular monolith dan satu database PostgreSQL. Satu transaksi boleh menyentuh beberapa fitur bila invariant lintas modul (pembayaran, antrean, ledger kas).

```text
HTTP request
    │
    ▼
delivery/http  controller  (parse + auth actor + response)
    │ model.XxxRequest
    ▼
usecase  (validate, transaksi *gorm.DB, idempotensi, permission bisnis)
    ├─► entity (struct GORM + aturan baris)
    ├─► repository (query GORM, dipanggil dengan tx dari usecase)
    └─► gateway  (adapter eksternal, setelah commit)
          │
          ▼
cmd/worker ─ delivery/job ─ usecase  (outbox consumer)
```

#### 3.1.2 Struktur folder target

```text
apps/server/
  cmd/
    web/main.go             composition root API
    worker/main.go          composition root outbox/ops (tetap)
    ops/main.go             CLI ops (create-admin, backup, restore), tetap
  db/migrations/            file SQL migrasi (0001..); runner checksum tetap
  config.json               konfigurasi viper (nilai rahasia tetap dari env)
  internal/
    config/                 app.go (Bootstrap), fiber.go, gorm.go, logrus.go,
                            validator.go, viper.go, migrate.go
    delivery/
      http/
        <fitur>_controller.go
        middleware/         auth_middleware.go, csrf, rate limit, gzip, body limit
        route/route.go      RouteConfig.Setup()
      job/                  consumer outbox (padanan delivery/messaging)
    entity/<fitur>_entity.go
    model/
      <fitur>_model.go      request/response DTO
      <fitur>_event.go      payload outbox/change log
      converter/<fitur>_converter.go
      auth.go, model.go
    repository/
      repository.go         Repository[T] generik
      <fitur>_repository.go
    usecase/<fitur>_usecase.go
    gateway/                adapter keluar: sheets, drive, telegram, media fs, backup
  test/                     integration test black-box + helper
```

Daftar `<fitur>` mengikuti file aktual: access/auth, useradmin, catalog, catalogadmin, branding, media, settings, operationalsession, customersession, order, cashsale, payment, fulfillment, dispatch, cash, cashrecap, refund, correction, quarantine, print, sync, outbox, stats, query. Telemetry (Prometheus, alert) tetap di `internal/telemetry` karena bukan fitur bisnis.

#### 3.1.3 Tanggung jawab layer

| Layer | Boleh | Dilarang |
|---|---|---|
| `entity` | struct GORM (`TableName`, tag kolom) | logika bisnis, import layer lain |
| `model` + `converter` | DTO request/response, tag `validate`/`json`, entity↔model | akses DB, status HTTP |
| `repository` | query GORM menerima `*gorm.DB` dari usecase, `FOR UPDATE`, keyset, mapping constraint | transaksi sendiri, role, transisi status bisnis |
| `usecase` | validasi (`validator`), `Begin/Commit/Rollback`, idempotensi, permission bisnis, koordinasi repository, panggil gateway setelah commit | `fiber.Ctx`, SQL mentah di luar repository |
| `delivery/http` | parse body/query, ambil actor dari middleware, panggil usecase, tulis response problem+json | hitung total, akses repository/GORM langsung |
| `delivery/job` | ambil job outbox, panggil usecase | aturan bisnis |
| `gateway` | Sheets, Drive, Telegram, filesystem media, backup | dipanggil sebelum commit, ubah fakta transaksi |
| `config` | viper, logger, DB, Fiber, validator, `Bootstrap` wiring | aturan bisnis |
| `cmd` | membuat config lalu `Bootstrap`, lifecycle, graceful shutdown | logika lain |

Dependensi satu arah: `delivery → usecase → repository/gateway → entity`; `model` dipakai delivery dan usecase. `entity` dan `model` tidak mengimpor `usecase`/`delivery`.

#### 3.1.4 Pola wajib (sama dengan acuan)

- Constructor `NewXxx(deps...)` mengembalikan pointer struct konkret. Tidak ada interface kecuali di boundary gateway yang butuh fake test.
- `config.Bootstrap(&BootstrapConfig{DB, App, Log, Validate, Config, ...})` satu-satunya wiring repository → usecase → controller → middleware → `RouteConfig.Setup()`.
- Usecase memegang `DB *gorm.DB`, membuka `tx := DB.WithContext(ctx).Begin(); defer tx.Rollback()`, lalu meneruskan `tx` ke repository.
- Repository generik `Repository[T]` (Create, Update, Delete, CountById, FindById) disematkan di repository per fitur; query khusus ditambah di file fitur.
- Error ke delivery berupa `*fiber.Error` atau error domain yang dipetakan satu kali oleh error handler Fiber ke problem+json (kontrak §7.1 tetap).
- Satu mutasi lintas fitur dikoordinasikan satu usecase dan satu transaksi. Contoh `VerifyQRIS` ada di `payment_usecase.go`, memanggil repository payment, order, cash, change log dalam satu `tx`.

#### 3.1.5 Kepemilikan fitur

Ownership data per fitur tidak berubah (Access: user/credential/session/device; Catalog; Session; Order; Payment; Fulfillment; Cash; Refund/correction; Print; Sync; Operations). Usecase fitur lain hanya dipanggil lewat usecase pemilik atau repository dengan `tx` yang sama dalam satu mutasi; handler tidak memanggil dua repository.

#### 3.1.6 Dampak stack

| Aspek | Sebelum | Sesudah | Risiko dan mitigasi |
|---|---|---|---|
| HTTP | `net/http` mux | Fiber v2 (fasthttp) | SSE, gzip selektif, body limit, `httptest` diganti `app.Test`; contract test API wajib lulus tanpa perubahan assert |
| DB | pgx langsung + SQL tulis tangan | GORM + `gorm.io/driver/postgres` (pgx) | N+1 dan SQL tidak sengaja; query panas tetap `Raw/Clauses` dengan EXPLAIN sama; `FOR UPDATE` lewat `clause.Locking`; keyset dan indeks tidak berubah |
| Log | `slog` | logrus | Field log dan redaksi rahasia dipertahankan |
| Config | env + `config.Load` | viper + `config.json` + env override | Rahasia tetap dari env, bukan berkas |
| Validasi | manual | `go-playground/validator` | Aturan rune/`char_length`/kontrol karakter tetap dicek di usecase bila validator tidak cukup |

Biaya: dependensi baru (fiber, gorm, logrus, viper, validator) menambah ukuran binary dan permukaan keamanan; pin versi dan jalankan `govulncheck`. Performa jalur panas (polling katalog, sync pull, order) wajib diukur ulang dan tidak boleh lebih buruk dari baseline NFR.

#### 3.1.7 Pengujian

- Entity/converter/aturan murni: unit test tanpa DB.
- Usecase dan repository: integration test dengan PostgreSQL nyata (`thekujie_test`), karena usecase memegang `*gorm.DB`.
- Controller/route: contract test lewat `app.Test` dengan Bootstrap penuh, termasuk body yang sama persis dengan client Android dan web.
- `test/` berisi helper bersama dan skenario black-box; unit test kecil boleh tetap sebelah file.

#### 3.1.8 Keputusan (24 November 2026)

0. Repository memakai query builder GORM penuh (`Where/Joins/Clauses(clause.Locking, clause.OnConflict)/Scan`), bukan SQL mentah. `Raw/Exec` hanya bila builder tidak bisa mengekspresikan query (CTE, window, `generate_series`, DDL), wajib diberi komentar alasan. Wajib `EXPLAIN` sama dengan baseline untuk query jalur panas. Eksekusi lewat subagent berurutan per kelompok fitur.

Dipakai rekomendasi untuk:

1. Gateway eksternal: folder `gateway/` per integrasi (rekomendasi) vs `gateway/messaging` meniru acuan harfiah.
2. Migrasi: pertahankan runner checksum sendiri di `config/migrate.go` dengan SQL pindah ke `db/migrations` (rekomendasi, migrasi 0001..0016 sudah terapan dan tidak boleh diedit) vs ganti ke golang-migrate CLI (butuh rekonsiliasi tabel versi).
3. Test: unit test tetap sebelah file, integration pindah ke `test/` (rekomendasi) vs semua ke `test/`.
4. Nama binary: `cmd/web` (rekomendasi, sama dengan acuan) memerlukan update Makefile, ops/systemd, DEPLOY, dan skrip `dev-db`.

### 3.2 Web Preact

#### 3.2.1 Bentuk arsitektur

Web memakai container/presentational architecture dengan domain logic murni. Tidak memakai global store, service locator, atau fetch dari komponen.

```text
hash URL + browser event
          │
          ▼
app route parser
          │
          ▼
page container
   ├─ application controller functions
   ├─ domain rules/view mapping
   ├─ API adapter
   └─ session persistence adapter
          │
          ▼
presentational components
```

#### 3.2.2 Struktur folder target

```text
apps/web/src/
  app.tsx                         route parser + composition root
  pages/
    MenuPage.tsx
    CartPage.tsx
    PaymentPage.tsx
    OrdersPage.tsx
    OrderDetailPage.tsx
  components/customer/
    shell/
      CustomerHeader.tsx
      BottomAction.tsx
      StatusNotice.tsx
    menu/
      MenuBrowser.tsx
      MenuCard.tsx
      OptionSheet.tsx
    cart/
      CartView.tsx
      CartItem.tsx
    order/
      PaymentView.tsx
      OrdersList.tsx
      OrderDetail.tsx
    common/
      ConfirmDialog.tsx
      EmptyState.tsx
      LoadingState.tsx
  lib/
    api.ts                        HTTP transport + DTO parser
    routes.ts                     parse/build hash URL
    cart.ts                       aturan keranjang murni
    order-status.ts               state → label/action/view model
    persistence.ts                sessionStorage adapter/versioning
    polling.ts                    scheduler murni dan policy
    money.ts                      format rupiah, tanpa hitung bisnis
  styles/
    tokens.css
    base.css
    components.css
    pages.css
  assets/
    fonts/
    fallback-menu.*
```

Subfolder komponen boleh dibuat saat komponennya benar-benar ada. Tidak membuat barrel file, hook abstrak, atau folder kosong untuk kemungkinan masa depan.

#### 3.2.3 Tanggung jawab layer

| Bagian | Boleh | Dilarang |
|---|---|---|
| `app.tsx` | membaca hash, memilih page, wiring adapter | fetch bisnis, cart logic, JSX satu layar penuh |
| `pages` | state layar, efek, polling, koordinasi API/persistence, menyusun komponen | markup kartu/modal panjang, menghitung total resmi, akses DOM manual tanpa alasan |
| `components` | props masuk, event keluar, semantic HTML, state visual lokal seperti buka/tutup accordion | import `api`, fetch, sessionStorage, timer/polling, aturan transaksi |
| `lib` domain | fungsi murni cart/status/route/policy, DTO ke view model | Preact state, DOM, network |
| `lib/api.ts` | fetch tunggal, parser runtime, DTO, error mapping, abort | label UI, navigasi, cart state |
| `lib/persistence.ts` | envelope versi, scope key, validasi/migrasi data browser | menentukan status resmi atau menyimpan secret |
| `styles` | token dan kelas semantik | nilai warna/spacing ad hoc pada JSX |

#### 3.2.4 Ownership state

- URL memiliki halaman aktif dan ID resource.
- Server memiliki order, harga, fee, deadline, payment, antrean, progress, refund.
- Page memiliki loading/error/filter/modal selection dan snapshot query saat ini.
- `sessionStorage` memiliki konfirmasi meja, cart, pending request identity, dan active order IDs dalam envelope berversi.
- Komponen hanya memiliki state visual sesaat yang tidak perlu dipulihkan.
- Tidak ada dua sumber state resmi. Data cache selalu dapat diganti hasil server.

#### 3.2.5 Alur contoh

Checkout:

1. `CartPage` meminta `lib/cart` memvalidasi bentuk lokal.
2. `persistence` menyimpan `submission_id`, `order_id`, item IDs, dan payload sebelum network.
3. `api.createOrder` mengirim DTO serta Idempotency-Key.
4. DTO response diparse dan diubah ke view model.
5. Page berpindah ke route payment berdasarkan ID resmi.
6. Bila respons putus, page memanggil lookup submission/order dengan ID sama. Tidak membuat ID baru.
7. `PaymentView` hanya merender props dan memancarkan event klaim.

#### 3.2.6 Aturan review web

- Tidak ada `fetch` di luar `lib/api.ts`.
- Tidak ada `sessionStorage` di luar `lib/persistence.ts`.
- Tidak ada timer di komponen presentasional.
- Tidak ada raw enum backend di JSX.
- Tidak ada nominal/fee/deadline resmi yang dihitung dari konstanta UI.
- Page lebih dari kira-kira 300 baris atau JSX kompleks wajib dipecah berdasarkan komponen nyata, bukan wrapper kosong.
- Test component memakai props/fixture view model. Contract test memakai payload endpoint aktual.

### 3.3 Android Kotlin

#### 3.3.1 Bentuk arsitektur

Android memakai presentation, application, domain, data. Satu shell Activity bukan berarti satu kelas besar. Setiap destination memiliki controller dan immutable screen state sendiri.

```text
Activity/XML View
      │ UI event
      ▼
Screen controller / application use case
      │
      ├────────► domain rules
      │
      ▼
Repository port
      ▲
      │ implemented by
Room + API + Keystore + Bluetooth adapters
```

#### 3.3.2 Struktur package target

```text
com.thekujie.pos/
  ui/
    login/
      LoginActivity.kt
      LoginRenderer.kt
    shell/
      MainActivity.kt
      ShellState.kt
      Destination.kt
    pos/
      PosController.kt
      PosState.kt
      PosRenderer.kt
    queue/
      QueueController.kt
      QueueState.kt
      QueueRenderer.kt
    catalog/
      CatalogController.kt
      CatalogState.kt
      CatalogRenderer.kt
    cash/
      CashController.kt
      CashState.kt
      CashRenderer.kt
    history/
      HistoryController.kt
      HistoryState.kt
      HistoryRenderer.kt
    settings/
      SettingsController.kt
      SettingsState.kt
      SettingsRenderer.kt
    common/
      DialogHost.kt
      UiText.kt
      TicketBuilder.kt
  application/
    auth/
    session/
    order/
    payment/
    fulfillment/
    cash/
    catalog/
    print/
    sync/
  domain/
    auth/
    session/
    order/
    payment/
    fulfillment/
    cash/
    catalog/
    print/
    sync/
  data/
    api/
      ApiClient.kt
      dto/
      parser/
    room/
      PosDatabase.kt
      entity/
      dao/
      migration/
    repository/
    sync/
    auth/
      SecureTokenStore.kt
    printer/
      BluetoothPrinter.kt
      EscPosEncoder.kt
```

Folder hanya dibuat saat file pertamanya dibutuhkan. Pemecahan package mengikuti fitur nyata, bukan satu package `util` atau `common` besar.

#### 3.3.3 Tanggung jawab layer

| Layer | Boleh | Dilarang |
|---|---|---|
| `ui` | bind View, event listener, render immutable state, navigation/modal, format presentasi | HTTP, DAO, JSON, keputusan uang/status, membuat action ID saat retry |
| `application` | use case, controller, koordinasi repository, request identity, state reduction | Android View, SQL, `JSONObject`, Bluetooth socket |
| `domain` | data type dan aturan murni, transition, validasi, money calculation | `android.*`, Room annotation, network, waktu global langsung |
| `data/api` | HTTP, DTO, parser, auth header, timeout, error mapping | mengubah View atau menentukan label UI |
| `data/room` | entity, DAO, migration, transaksi lokal | aturan role atau transition bisnis |
| `data/repository` | menggabungkan API, Room, cache sesuai kontrak application | menghidupkan sesi cache ketika server resmi menyatakan null |
| `data/sync` | outbox claim/push/ACK/pull/cursor/epoch | menghapus conflict/rejected/unknown diam-diam |
| `data/printer` | Bluetooth, ESC/POS, attempt result | menandai order selesai atau pembayaran sah |

#### 3.3.4 Ownership state

- Server memiliki fakta resmi dan permission.
- Room memiliki draf, cache berlabel, outbox, cursor, conflict, print queue, dan data resmi terakhir yang tersinkron.
- Controller memiliki `ScreenState` untuk loading, selection, filter, modal, validation, dan hasil operasi.
- Activity shell memiliki destination aktif, user display, connection/sync summary, serta modal host.
- View tidak menjadi state store. Nilai input penting dipindah ke controller/draf sebelum navigasi atau process death.
- Token hanya di `SecureTokenStore`, bukan Room atau state UI.

#### 3.3.5 Alur contoh

POS tunai/offline:

1. `PosRenderer` memancarkan event Simpan.
2. `PosController` meminta domain memvalidasi cart, pembulatan, tender, dan kembalian.
3. Application membuat `client_object_id` serta `action_id` sekali.
4. Repository menjalankan satu Room transaction untuk draf/order lokal dan outbox.
5. Setelah commit lokal berhasil, state berubah menjadi Tersimpan lokal dan cart boleh dibersihkan.
6. Sync engine mengirim action ID yang sama.
7. ACK accepted/duplicate mengubah state resmi lokal; conflict/rejected/unknown dipertahankan untuk review.
8. Renderer menampilkan makna state tanpa menyatakan lunas sebelum server mengesahkan.

Cetak:

1. Application membuat PrintJob deterministik dari snapshot ticket.
2. Room menyimpan job sebelum Bluetooth I/O.
3. Printer adapter membuat attempt dan mengirim byte.
4. Result success/failed/unknown disimpan. Unknown tidak diulang otomatis.
5. Server menerima audit result melalui outbox terpisah. Printer tidak mengubah state order langsung.

#### 3.3.6 Aturan review Android

- Activity tidak mengimpor DAO, `JSONObject`, `HttpURLConnection`, atau `BluetoothSocket`.
- Renderer/controller tidak mengakses singleton database secara langsung.
- Repository tidak mengembalikan DTO/JSON ke UI.
- Semua write lokal penting memakai `@Transaction`.
- Semua retry memakai ID awal yang sama.
- Tidak ada `GlobalScope`, network main thread, `URL.readText`, destructive migration, atau cleartext release.
- File sekitar 300 baris ditinjau untuk dipisah berdasarkan tanggung jawab. Bukan dipotong mekanis.
- Domain test berjalan sebagai JVM test tanpa Android runtime.

### 3.4 Kontrak lintas platform dan ownership akhir

| Fakta | Pemilik resmi | Cache/presentasi |
|---|---|---|
| user, role, sesi staf | server access | Keystore + display state Android |
| meja dan customer session | server | cookie browser; token QR bukan credential order |
| katalog, harga, fee | server catalog | web session state; Room cache |
| cart/draf belum dikirim | browser atau Room sesuai platform | bukan fakta server |
| order dan snapshot | server order | web query state; Room cache |
| payment dan refund | server payment/refund | view model web/Android |
| antrean dan progress | server order/fulfillment | Room cache, UI ringkas web |
| kas dan closing | server cash/session | Room cache |
| outbox Android | Room | server processed action setelah push |
| print queue fisik | Room Android | server hanya intent/audit result |
| backup, ekspor, alert | server operations | tidak mengubah transaksi utama |

Satu fitur tidak boleh memiliki implementasi aturan yang berbeda di web, Android, dan server. Klien boleh melakukan validasi cepat untuk UX, tetapi server menjalankan validasi yang sama secara otoritatif. Perhitungan tampilan yang berisiko berbeda, seperti total, fee, deadline, payment state, dan queue assignment, selalu memakai hasil server.

### 3.5 Enforcement arsitektur saat implementasi

Setiap task dan review wajib menyebut:

1. fitur dan layer yang berubah;
2. sumber state resmi;
3. port/kontrak yang dipakai;
4. transaction boundary dan idempotency identity bila mutasi;
5. migration serta rollback bila penyimpanan berubah;
6. test pada domain, application, adapter, dan acceptance sesuai dampaknya.

Perubahan ditolak bila:

- handler, page, Activity, atau renderer berisi aturan bisnis;
- domain mengimpor layer luar;
- UI mengakses DB/network langsung;
- adapter menentukan permission atau transition bisnis;
- modul membaca storage internal modul lain tanpa use case/port;
- satu fakta memiliki dua sumber resmi;
- file dinamai fase/task atau menjadi penampung lintas fitur;
- abstraction dibuat tanpa boundary nyata atau implementasi kedua yang dibutuhkan.

Aturan ini juga wajib diselaraskan ke `docs/development-standard.md` saat tech spec disetujui, sebelum implementasi dimulai.

## 4. Model state dan invariant

### 4.1 Dimensi state

| Dimensi | Nilai utama |
|---|---|
| Sesi operasional | `active_accepting`, `stopped_accepting`, `pending_close`, `closed` |
| Siklus order | `awaiting_payment`, `awaiting_verification`, `queued`, `completed`, `expired`, `cancelled` |
| Pembayaran | `unpaid`, `partial`, `not_found`, `late_arrival`, `verified`, `partially_refunded`, `refunded` |
| Pengerjaan ringkas | `not_queued`, `queued`, `in_progress`, `ready_partial`, `completed` |
| Cetak | `not_requested`, `pending`, `succeeded`, `failed`, `unknown`, `manual` |
| Sync | `pending`, `sending`, `accepted`, `duplicate`, `blocked_dependency`, `conflict`, `rejected`, `quarantined`, `unknown` |

Enum klien memiliki fallback `Unknown(raw)` agar server dapat berkembang tanpa crash. Klien tidak menggabungkan dimensi menjadi enum order baru.

### 4.2 Invariant database dan domain

- Maksimal satu sesi operasional belum closed.
- Customer session acak unik per browser. `table_id` bukan identitas sesi.
- Maksimal satu order belum lunas aktif per customer session sesuai kebijakan produk.
- Harga, nama, opsi, work group, biaya, dan pembulatan disalin sebagai snapshot order.
- Klaim bayar bukan pembayaran sah.
- Referensi QRIS unik dalam konteks akun penerima. Satu referensi tidak melunasi dua order.
- Nomor antrean dibuat sekali setelah pembayaran sah, unik per sesi operasional.
- Pembayaran partial tidak mendapat antrean.
- `produced <= required`; `delivered <= produced`; completed hanya jika semua grup diserahkan.
- Transfer kas membuat dua ledger entry seimbang dalam satu transaksi.
- Refund kumulatif tidak melebihi hak dari alokasi pembayaran.
- Closing memakai cash count laci milik sesi dan ledger cutoff yang sah.
- Semua mutasi memiliki identitas, scope, actor, canonical request hash, outcome, serta result tersimpan.

## 5. PostgreSQL dan migrasi runtime JSON

### 5.1 Database target

PostgreSQL adalah database pusat sesuai keputusan system design dan sudah menjadi satu-satunya runtime (T109).

Kelompok tabel:

- akses: `staff_users`, `staff_sessions`, `registered_devices`
- sesi: `operational_sessions`, `cash_counts`
- pelanggan/meja: `customer_sessions`, `cafe_tables`
- katalog: `categories`, `work_groups`, `menu_items`, `option_groups`, `options`, `menu_option_groups`
- media: `media_objects`, `menu_media`
- pesanan: `orders`, `order_items`, `order_item_options`, `checkout_windows`, `queue_tickets`
- pembayaran: `payment_claims`, `payments`, `payment_verifications`, `payment_allocations`
- pengerjaan: `work_requirements`, `work_progress_events`
- refund/koreksi: `refunds`, `refund_disbursements`, `corrections`
- kas: `cash_accounts`, `cash_ledger_entries`, `cash_transfers`
- cetak: `print_jobs`, `print_attempts`
- sync/audit: `processed_actions`, `sync_conflicts`, `audit_events`, `publication_state`, `change_log`
- pekerjaan pendukung: `outbox_jobs`, `export_manifests`

JSONB hanya untuk payload action, metadata aman, atau snapshot ekstensi. State utama memakai kolom relasional.

### 5.2 Constraint dan indeks

- Partial unique untuk satu sesi aktif.
- Partial unique untuk order unpaid/partial aktif per customer session.
- Unique `(receiving_account_id, provider_reference)`.
- Unique `(operational_session_id, queue_number)`.
- Unique `(scope_type, scope_id, action_id)`.
- FK historis memakai RESTRICT; master dinonaktifkan, bukan cascade delete.
- Ledger append-only; koreksi memakai reversal/reference entry.
- Indeks awal mengikuti pola sesi/status/waktu/id, kode order, antrean, QRIS, action ID, publication position, job availability, dan account/time.

Target algoritmik query terindeks: pencarian O(log N), pembacaan halaman O(K), memori aplikasi O(K). K maksimum 100.

### 5.3 Tahap migrasi

1. Bekukan BackupBundle v1, backup, checksum, dan uji restore.
2. Tambah schema PostgreSQL, constraint, indeks, serta `migration_version`.
3. Import state JSON dalam satu transaksi sambil mempertahankan ID, kode, antrean, nominal, dan audit.
4. Jalankan shadow read dan laporan rekonsiliasi. Tidak melakukan dual-write jangka panjang.
5. Maintenance singkat: stop write, final import, alihkan `DATABASE_URL`.
6. Verifikasi count, checksum uang, sesi aktif, referensi QRIS, antrean, saldo, dan audit sebelum membuka write.
7. Pertahankan bundle pra-cutover read-only sampai satu siklus backup/restore PostgreSQL lulus.
8. Hapus fallback JSON pada rilis terpisah.

Down migration tidak menghapus fakta transaksi. Rollback binary hanya jika schema tetap kompatibel.

## 6. Transaksi, konkurensi, dan idempotensi

- `processed_actions` menyimpan scope, action ID, canonical request hash server, actor, outcome, response, dan waktu.
- Duplicate diperiksa sebelum version/deadline agar retry sukses lama tetap mendapat hasil lama.
- ID sama dengan payload berbeda menghasilkan `IDEMPOTENCY_KEY_REUSED` tanpa efek baru.
- Satu action adalah satu transaksi DB.
- Aggregate dikunci `SELECT ... FOR UPDATE` dengan urutan konsisten: publication state, session, order/payment, cash account.
- `expected_versions` wajib untuk master, session, work progress, serta koreksi sensitif uang.
- Constraint DB menjadi pertahanan terakhir untuk sesi, referensi QRIS, antrean, action, payment, refund, dan transfer.
- Posisi `change_log` dinaikkan dalam transaksi yang sama. SSE dikirim setelah commit.
- Payload `order.upsert` (additive) membawa `total_due_rp`, `takeaway_fee_rp`, dan `removed_items` (`[{id,name_snapshot,quantity}]`, selalu array, kosong bila tidak ada) dengan nilai sama seperti `GET /customer/orders/{id}`. `GET /staff/orders/{code}` juga selalu memuat `removed_items` array. Tiap item di `items[]` payload sync juga membawa `menu_id` (string id menu; `""` bila menu dihapus/tak ada), sama dengan `items[].menu_id` di `GET /staff/orders/{code}`; dipakai klien untuk foto menu di baris antrean.
- Sync batch maksimal awal 25 action, pull maksimal 100 perubahan, request maksimal 256 KiB. Action independen boleh lanjut; dependency gagal menjadi blocked.
- Hasil tidak pasti diperiksa melalui submission/action ID lalu retry ID sama.
- Refund fisik, uang fisik, dan print unknown tidak diulang otomatis.

## 7. Kontrak API

### 7.1 Konvensi

- Base `/api/v1`, HTTPS produksi.
- JSON sukses: `data` dan `meta.server_time`, `request_id`.
- Daftar: `items`, `next_cursor`, `has_more`.
- Error `application/problem+json` RFC 9457 dengan `code`, `retryable`, `required_action`, dan field detail aman.
- Uang integer rupiah. Waktu RFC 3339 UTC, ditampilkan WIB.
- Body maksimum 1 MiB serta batas domain eksplisit.
- Mutasi pelanggan cookie wajib Origin/CSRF. Mutasi staf memakai action envelope.

### 7.2 Perubahan kontrak pelanggan

- `POST /customer/sessions`: membuat/melanjutkan sesi cookie browser, tidak mencari sesi berdasarkan meja.
- `POST /customer/sessions` body `{"table_id":"T1"}` (QR meja) atau `{"entry":"reserve"}` (tautan umum reserve, tanpa meja, FR84); keduanya/tidak satupun = 400. Sesi meja hanya `dine_in`/`takeaway`, sesi reserve hanya `reserve` (selain itu 400). Order reserve: tanpa meja, status `awaiting_kitchen`, tanpa `checkout` dan tanpa instruksi QRIS, klaim bayar 409 (FR19).
- Staff action `reserve.confirm` `{order_id, expected_version, unavailable_item_ids[]}` (kasir/admin, FR20): kosong -> `awaiting_payment` + checkout 15 mnt; sebagian -> baris dibuang, total dihitung ulang (catatan di `reserve_unavailable_items`); semua -> `cancelled`. Error: 409 `VERSION_CONFLICT`/`NOT_AWAITING_KITCHEN`, 400 id baris tak dikenal.
- Validasi `POST /customer/orders`: 400 `INVALID_INPUT` dan 404 `NOT_FOUND` membawa `errors[]` `{field, code, message}` di samping `code`/`detail` lama. Kode: `OPTION_UNKNOWN`, `OPTION_DUPLICATE`, `OPTION_SELECTION_INVALID`, `QUANTITY_INVALID`, `NOTES_TOO_LONG`, `ITEMS_EMPTY`, `SERVICE_TYPE_INVALID`, `SERVICE_TYPE_MISMATCH`, `ORDER_INVALID` (400, field kosong); `ITEM_UNAVAILABLE` (404, `items[i].menu_id`; hanya menu habis/nonaktif/tak ada). Opsi tak dikenal = 400, bukan 404. Replay idempoten (200) memakai bentuk yang sama dengan 201 dan GET.
- Respons order pelanggan (POST/GET/list/submission) memuat `removed_items[]` `{id, name_snapshot, quantity}`: baris yang dibuang `reserve.confirm`, dari `reserve_unavailable_items`; selalu array (kosong bila tidak ada).
- Tes server berbagi DB `thekujie_test`: jalankan `go test -p 1`; audit UI paralel pakai DB lain, jangan DB test.
- `GET /staff/reserves?q=<prefix kode>&cursor=&limit=`: reserve `reserve_paid` belum dilepas, terlama dulu, cursor keyset (FR25). Rilis tetap `reserve.release`.
- `sync/push`: aksi dengan `occurred_at` > server+5 menit -> outcome `quarantined` (`code: CLOCK_AHEAD`, tidak diterapkan, `durably_archived:true`) (FR96). Admin: `GET /staff/sync/quarantine?status=quarantined|approved|rejected` dan aksi online `sync.resolve_quarantine` `{action_id, decision: approved|rejected, note}` (409 `ALREADY_RESOLVED`, 404 `NOT_FOUND`). Keputusan hanya dicatat, aksi tidak diputar ulang.
- Nomor kertas (`emergency.match_note`) unik per sesi operasional, tanpa beda huruf besar/spasi tepi; duplikat via sync -> outcome `conflict` `code: PAPER_NUMBER_USED`. Cek awal: `GET /staff/paper-numbers/{code}` -> `{code, used}`.
- `POST /customer/orders`: wajib Idempotency-Key/submission ID tetap.
- `GET /customer/submissions/{id}`: memastikan hasil kiriman tidak pasti.
- `POST /customer/orders/{id}/payment-claims`: idempotent.
- `GET /customer/orders` dan detail menambah payment state, fulfillment summary, refund summary, antrean, deadline, receipt metadata.
- `GET /customer/orders/{id}/receipt`: bukti transaksi setelah pembayaran sah.
- Katalog menambah description, image variants, display order, fee/config revision.
- Checkout menambah konfigurasi QRIS resmi, merchant, payload/image, serta server time.

### 7.3 Perubahan kontrak staf/admin

- Semua mutasi lama diarahkan ke `POST /staff/actions` atau use case action yang sama.
- Tambah action `order.create_qris_sale` untuk POS QRIS online tanpa sesi meja.
- Tambah sesi historis dan history terfilter/keyset untuk kasir serta admin sesuai role.
- Tambah CRUD/deaktivasi/reset akses user melalui action admin.
- Tambah katalog admin, media menu, settings, refund umum, correction, print job/result/manual/reprint.
- Tambah `GET /sync/actions/{action_id}` dan `/sync/conflicts`.
- Endpoint list order, history, kas, print memakai keyset cursor bertanda tangan, default 50, maksimum 100, urutan stabil `(created_at,id)`.

### 7.4 POS QRIS

`order.create_qris_sale` membuat dalam satu transaksi:

- order `source=counter`
- item dan snapshot
- checkout QRIS 15 menit
- status awaiting payment
- processed action dan change log

Wajib online karena deadline, harga, konfigurasi QRIS, serta deduplikasi berasal dari server. Saat offline Android hanya menyimpan draf. Verifikasi tetap manual tanpa payment gateway.

### 7.6 Antrean Android: kartu/daftar, popup detail, pull to refresh

- Tanpa kontrak server baru: memakai `queuedOrders`, `progress`, `orders.list(status)` yang sudah ada.
- `QueueState` menambah `detail` (popup terbuka) dan `list` (mode daftar). `select(id)` membuka popup, `closeDetail()` menutup, `focus(id)` dari notifikasi memakai `select`/`openVerify`. Popup tertutup otomatis bila order hilang dari antrean.
- Mode kartu/daftar disimpan di SharedPreferences `queue_ui` (per perangkat, bukan server).
- Pull to refresh: `ScrollView` khusus yang menangkap drag ke bawah hanya saat `scrollY == 0`, lepas melewati ambang 56 dp memanggil `refresh(true)`. Header dan sidebar tidak ikut bergerak.
- Kompleksitas render: O(n) per perubahan data (n order aktif per sesi, puluhan). Body dibangun ulang hanya bila `entries/incoming/created/minute/list` berubah; poll 5 dtk dengan data sama tidak menggambar ulang. Batas: bila n > ~100, pakai diff per kartu.

### 7.5 Setting admin, notifikasi, identitas pesanan kasir (FR120 sampai FR124)

Keputusan Wildan, 11 November 2026: notifikasi lokal tanpa FCM, satu field identitas, QRIS via media server, template struk terstruktur, QR meja admin kelola.

**QR meja (FR120)**
- Migration `0010`: `cafe_tables` tambah `qr_token text` (token URL, bukan credential order sesuai 3.4) agar QR aktif dapat ditampilkan ulang untuk cetak. `qr_token_hash` tetap dipakai lookup. Rekomendasi; menunggu persetujuan karena token tersimpan terbaca (alternatif: token tampil sekali saat regenerasi, daftar tidak bisa cetak ulang).
- `GET /staff/tables` (admin dan kasir): `id, name, active, qr_url, version`. Mutasi lewat action admin `table.set_active {table_id, active, expected_version}` dan `table.regenerate_qr {table_id, expected_version}`; kasir 403. Regenerasi mengganti token, QR lama ditolak. Keduanya masuk audit dan change log.
- Kompleksitas O(T) untuk daftar, T = jumlah meja (puluhan), tanpa paging. Lookup web tetap indeks unik `qr_token_hash`.
- QR image dirender klien dari `qr_url`; server tidak menyimpan gambar.

**Notifikasi (FR121)**
- Tanpa endpoint baru. Android memakai SSE signal-only yang ada, lalu sync pull. Notifikasi dipicu saat pull membawa order `source=table` baru atau klaim bayar baru; dedup per `order_id` + jenis di Room agar sinyal/pull berulang tidak menggandakan.
- Foreground service dengan notification channel `new_orders`. Izin `POST_NOTIFICATIONS` (API 33+) diminta saat login. Tanpa FCM, jadi tidak ada push saat aplikasi mati; batas ini ditampilkan di Setting.

**Identitas pesanan kasir (FR122)**
- Migration `0010`: `orders` tambah `customer_label text NOT NULL DEFAULT ''`, batas 60 karakter. Dipakai untuk `source=counter`; pesanan meja tetap memakai `table_name_snapshot`.
- `order.create_cash_sale` dan `order.create_qris_sale` menambah `customer_label` wajib non-kosong setelah trim; server menolak kosong atau lebih dari 60. Field masuk payload order, list antrean, receipt, dan search riwayat (haystack). Order offline lama di outbox tanpa field memakai fallback `''` dan ditandai perlu dilengkapi, tidak ditolak.

**Gambar QRIS (FR123)**
- `qris_settings` (satu baris): `media_id` FK `media_objects`, `merchant_name`, `revision`, `updated_by`, `updated_at`. Env `QRIS_IMAGE_FILE` jadi fallback bila tabel kosong, lalu dihapus saat T094 selesai.
- `POST /staff/settings/qris` multipart (admin saja) memakai validasi bagian 8: MIME, dimensi, pixel bomb, metadata dibuang, content-addressed. Gambar lama menjadi orphan, transaksi lama tidak berubah. `GET /staff/settings/qris` untuk pratinjau (admin dan kasir lihat). Checkout web dan POS membaca gambar aktif lewat konfigurasi QRIS yang ada. Audit pelaku dan waktu.

**Template struk (FR124)**
- `receipt_template` (satu baris, JSON tervalidasi): `show_logo, logo_media_id, cafe_name, address, footer, show_table_or_name, show_queue, show_cashier, paper_mm in (58,80)`, `revision`. Batas teks 40 karakter per baris header dan 200 untuk footer; logo memakai jalur media bagian 8 dengan batas 200 KiB agar cetak ESC/POS cepat.
- `GET /staff/settings/receipt-template` (admin dan kasir baca; Android mengambil lewat sync), `PUT` admin saja dengan `expected_revision`. Render struk tetap di Android (ESC/POS, bagian 10.5); pratinjau memakai renderer yang sama dengan printer agar tidak ada dua implementasi. Struk dicetak ulang memakai template aktif saat itu.

**Akses:** semua mutasi bagian ini admin saja, ditegakkan server (403 untuk kasir), bukan hanya disembunyikan di UI.

**Keputusan implementasi (11 November 2026)**
- Gate role aksi staf berupa allowlist kasir (`staffActionCashier`); tipe aksi lain admin saja, termasuk `settings.update_rounding`. Test matriks membaca dispatch sehingga tipe baru tanpa peta gagal.
- `qr_url` memakai `PUBLIC_BASE_URL` (origin http(s), wajib di production, divalidasi saat boot). Token QR dibuang dari change_log, audit, dan respons idempoten tersimpan; hanya respons langsung ke admin dan `GET /staff/tables` memuatnya.
- Batas nama kafe dan baris alamat: 32 karakter untuk 58 mm, 40 untuk 80 mm; karakter format Unicode (Cf) ditolak.
- Env `QRIS_IMAGE_FILE` tetap sebagai fallback selama `qris_settings` kosong (tidak dihapus; T095 diubah: hapus setelah produksi mengunggah gambar).
- Notifikasi: ledger `order_alerts` berstatus pending sampai notifikasi benar-benar tampil; lebih dari 3 pending diringkas jadi satu.
- Template tiket per kelompok kerja (migration `0014`, tabel `ticket_template`, 1:1 ke `work_groups`, cascade): judul (1-40) dan footer (0-100); baris dibuat otomatis saat group dibuat, judul default nama group. `group.ticket_update` admin saja dengan `expected_revision`; `GET /staff/settings/tickets` dan event `ticket_template.upsert` terbaca semua staf. Struk pelanggan tetap satu template global. Tanpa template, tiket memakai header lama (fallback offline).
- `table.upsert` menerima `id` kosong untuk meja baru (server membuat id dan QR token; `active` default true) dan `code` kosong untuk ubah nama tanpa mengganti QR tercetak; nama duplikat ditolak 400. UI Tambah/Ubah nama meja hanya admin.
- Android mencetak logo struk dan QR meja lewat raster ESC/POS; gambar QRIS aktif tampil di tab QRIS dialog bayar POS.

## 8. Media menu

- Admin mengunggah multipart JPEG, PNG, atau WebP. Batas awal 2 MiB, keputusan final dicatat pada tasks sebelum implementasi.
- Server mendecode dan memeriksa MIME, dimensi, pixel bomb, lalu membuang metadata.
- Nama file dibuat server. File ditulis temp, fsync, lalu atomic rename.
- Object memakai SHA-256 content address. DB menyimpan MIME, byte, width, height, hash, dan status.
- URL immutable menyediakan thumb/card variant dengan cache immutable.
- Penggantian foto tidak mengubah snapshot transaksi.
- Detach menandai orphan; garbage collection berjalan setelah retensi.
- Web memakai width/height, aspect ratio, lazy loading, async decode, dan fallback lokal.

## 9. Web

### 9.1 State dan persistence

- `sessionStorage`, bukan `localStorage`, memakai envelope versi per customer session/table scope.
- Simpan konfirmasi meja, cart, service type, pending checkout payload, active order IDs, dan filter opsional.
- Persist order ID serta item ID sebelum POST pertama. Hapus pending hanya setelah server mengakui atau lookup memastikan status.
- Data rusak/versi lama dibuang aman atau dimigrasi fungsi murni.
- `BroadcastChannel` native mencegah checkout ganda lintas tab.
- Snapshot lokal hanya fallback berlabel; detail resmi selalu fetch berdasarkan rute.

### 9.2 Typed boundary

- DTO terpisah dari view model.
- Parser runtime ringan dibuat manual pada `lib/api.ts`; dependency schema baru tidak ditambah.
- Mapping status memakai discriminated union dan exhaustive mapping.
- Nominal, deadline, fee, antrean, QRIS, dan status selalu server-authoritative.

### 9.3 Design system

Token CSS `:root`:

- leaf `#327A32`, ink `#203C2C`, cream `#F6F8EF`, paper `#FFFFFF`
- soft `#E4F3D4`, line `#D8E5CE`, muted `#586E50`
- info `#2468B5`, attention `#8B5A14`, error `#A33E32`, success `#356231`
- spacing 4, 8, 12, 16, 24, 32
- radius 10, 14, 18, 22
- touch minimum 44 CSS px

Nunito self-hosted WOFF2 dengan fallback `ui-rounded, system-ui`. Tidak memakai import font runtime, library ikon, atau CSS mockup utuh.

Shell mobile-first maksimum 412 px. Layar lebar hanya memberi frame/background. Gunakan `100dvh`, safe-area inset, internal scroll, sticky action, dan breakpoint tinggi pendek. Tidak ada overflow viewport horizontal pada 320 sampai 412 px.

### 9.4 Aksesibilitas

- Dialog native bila cukup; initial focus, focus trap, Escape, restore focus.
- `aria-pressed` untuk kategori dan layanan.
- `aria-live` untuk jumlah/status, alert untuk kegagalan.
- `focus-visible`, reduced motion, teks+ikon+bentuk untuk status.
- Keyboard tidak menutup aksi utama.

### 9.5 Polling

- Deadline dihitung dari `server_time` dan `deadline_at`.
- Awaiting payment/verification: 3 detik.
- Queued/in progress: 5 detik.
- Hentikan pada completed/cancelled/refunded/expired atau tab hidden.
- Saat visible/online, fetch segera.
- Abort request lama; tidak overlap; failure backoff sampai 15 detik dengan jitter.
- Verified bukan terminal.

## 10. Android

### 10.1 Layout dan resources

- `layout-land/activity_main.xml`: shell.
- `layout-port/activity_main.xml`: hanya logo, status penyimpanan aman, dan arahan memutar perangkat.
- Hapus `screenOrientation=landscape` agar portrait gate dapat tampil.
- `sw600dp` untuk tablet. Default landscape HP memakai sidebar 64 dp dan layout adaptif.
- Tablet: header 68 dp, sidebar 82 dp, panel scroll internal.
- POS dua panel. HP landscape mempertahankan fungsi dengan proporsi 55/45 atau pane switch pada Antrean.
- Insets memakai API platform. Target sentuh minimum 48 dp.

Resources wajib: `colors.xml`, `dimens.xml`, `styles.xml`, `strings.xml`, shape drawable, serta font lokal bila lisensi tersedia. Tidak ada warna, spacing, radius, string pengguna, atau ukuran teks ad hoc di Kotlin/layout.

### 10.2 Network dan typing

- Pertahankan `HttpURLConnection` dan `org.json` platform.
- Satu `ApiClient` menangani timeout, auth, JSON, URL encoding, request ID, refresh terserialisasi, serta error mapping.
- Data class dan parser ketat per endpoint. Uang `Long`, waktu ISO-8601, ID opaque, enum unknown-safe.
- Result: Success, HttpError, NetworkError, ParseError, Unauthorized, Conflict, UnknownCommit.
- Katalog tidak lagi memakai `URL.readText()` langsung.

### 10.3 Auth dan cache

- Login wajib online.
- Access/refresh token disimpan AES-GCM memakai Android Keystore; SharedPreferences hanya ciphertext, IV, metadata.
- Token tidak masuk Room, log, URL, Bundle, atau crash text.
- Satu refresh terserialisasi untuk 401. Gagal, dicabut, atau user nonaktif menghapus token dan kembali login.
- `currentSession=null` dari server menimpa cache. Cache memiliki `lastConfirmedAt` dan label offline; tidak boleh menghidupkan sesi lama.
- `allowBackup=false` untuk data aplikasi.

### 10.4 Room dan outbox

- Aktifkan `exportSchema=true`, commit schema JSON, sediakan Migration eksplisit dari v3, larang destructive migration.
- Draf bisnis dan outbox ditulis satu `@Transaction` sebelum UI menyatakan tersimpan.
- `client_object_id` dan `action_id` dibuat sekali sebelum I/O serta tidak berubah saat fallback/retry.
- Sequence memakai counter persisten per device, bukan timestamp.
- Rejected, conflict, quarantined, dan unknown tidak dihapus otomatis.
- Claim batch serta ACK dilakukan atomik. Pull cursor, epoch, changes disimpan satu transaksi.
- Epoch berubah memicu bootstrap ulang tanpa menghapus outbox/print queue.
- UI membersihkan input hanya setelah write lokal atau server terbukti berhasil.
- Worker sync satu thread saat aplikasi operasional aktif. WorkManager belum ditambah karena kebutuhan background di luar sesi belum terbukti.

### 10.5 Printer ECO80BT

- Native Bluetooth RFCOMM SPP dan encoder ESC/POS, tanpa SDK baru.
- Utamakan perangkat paired. Permission runtime mengikuti API 26 sampai 35.
- Room menyimpan PrintJob dan attempts: source, kind, payload snapshot, printer address, state, timestamps, error, original job untuk reprint.
- Success hanya setelah semua byte ditulis/flush dan socket ditutup tanpa error.
- Putus saat write menjadi unknown, tidak auto-reprint.
- Retry/reprint membuat attempt baru; reprint memakai nomor sama dan label CETAK ULANG.
- Manual mencatat alasan, pelaku, penerima, waktu, dan rekonsiliasi.
- Test print tidak terkait transaksi.

## 11. Keamanan

### 11.1 Trust boundary

Semua input browser, Android, waktu perangkat, role payload, nominal, QR token, order ID, dan hasil offline tidak tepercaya. Server mengambil actor/role dari autentikasi dan memvalidasi seluruh state transition.

### 11.2 Staf

- Opaque token acak 256-bit, expiry absolut 8 jam, idle timeout 30 menit, revocation per user/device.
- Login lockout tetap 5 kegagalan/5 menit per username, ditambah bucket per IP/perangkat.
- Menonaktifkan/reset user mencabut seluruh sesi aktif.
- Pesan login tidak membedakan akun tidak ada dan nonaktif.

### 11.3 Pelanggan dan CSRF

- Cookie opaque, HttpOnly, SameSite=Lax, Path customer API, Secure produksi, expiry sesuai akses.
- Mutasi cookie memeriksa Origin dan Sec-Fetch-Site serta CSRF synchronizer token.
- QR token hanya mengidentifikasi meja. Kode order dan antrean bukan credential.
- Foto bukti pembayaran tidak diterima.

### 11.4 Transport dan secret

- Ubuntu production, backend bind loopback, Caddy menyediakan HTTPS TLS 1.2+, HSTS, redirect HTTP, security headers, serta static web same-origin.
- Server memiliki read, write, idle timeout dan max header bytes.
- Android release `usesCleartextTraffic=false`; cleartext hanya debug manifest/network config.
- Secret dari environment/file mode 0600 atau secret store OS, tidak ada di repo, unit file, log, URL, atau crash report.
- `DEV_SEED=1` membuat startup produksi gagal.
- Log meredaksi Authorization, Cookie, password, token, QR token, webhook, dan data pembayaran sensitif.

Rate limit awal konfigurabel:

- login: 5/5 menit per username, 20/5 menit per IP
- customer create/claim: 10/menit per customer session
- staff default: 60/menit per token
- sync: 12 batch/menit per device, maksimum 25 action
- SSE: satu koneksi aktif per device

## 12. Performa dan kapasitas

### 12.1 Server

Target satu toko:

- read p95 <=150 ms, p99 <=400 ms
- mutation p95 <=500 ms, p99 <=1 detik
- 50 order hampir bersamaan terlihat <=2 detik
- 100 sync action selesai <=30 detik
- server error <1% selama 5 menit

Order validation O(I x O), dengan batas awal 50 item/order dan 20 opsi/item. Lookup katalog O(1). Katalog pelanggan dikirim utuh dan di-gzip (±290 byte/menu mentah). Web merender 40 menu pertama per filter lalu "Tampilkan lebih banyak", ditambah `content-visibility: auto`. Terukur 2.000 menu tanpa batas render: 34 ribu node DOM, INP 960 ms; dengan batas: 769 node, INP 72 ms. Batas desain: 2.000 menu per katalog; lebih dari itu pindah ke pagination API. List/history memakai keyset dan indeks, bukan scan/offset.

PostgreSQL pool dibatasi setelah pengukuran pada Ubuntu 2 vCPU/RAM 2 GB. Rekomendasi awal untuk uji: maksimum 20 koneksi API+worker, worker integrasi 2 concurrent. Nilai produksi dipilih dari load/soak, bukan dikunci tanpa bukti.

### 12.1b Android (Galaxy A32, build fast)

Terukur (REPORT.md): Bayar median 34,5 ms, max 50,2 ms; Antrean tab pertama 180 sampai 210 ms; Menu 190 sampai 225 ms; Kas 200 sampai 300 ms; Riwayat 240 sampai 320 ms; cold start 440 sampai 520 ms. Biaya satu kali per tab per proses (measure TextView dingin). Pengecualian diterima: target frame tab pertama <100 ms tidak dikejar; pindah ke daftar canvas/RecyclerView hanya bila pengguna melaporkan lag nyata. Percobaan staged build, ratakan baris, setSingleLine, overlay Bayar sudah dicoba dan direvert.

### 12.2 Web

- LCP p75 <=2,5 detik
- INP p75 <=200 ms
- CLS p75 <=0,1
- JS gzip <=60 KiB
- CSS gzip <=25 KiB
- gambar kartu <=100 KiB, detail <=500 KiB

Filter O(N) diterima sampai 500 item; debounce 150 ms bila dataset melampaui itu.

### 12.3 Android

- cold start p95 <=2 detik
- simpan lokal p95 <=200 ms
- aksi online aman <=2 detik
- sync 100 action <=30 detik
- ANR 0 pada acceptance run
- crash-free session target >=99,9%
- alert bila outbox >100 atau oldest pending >5 menit

Network, Room, parsing, dan printer selalu di thread background. Respons async memakai request ID agar hasil lama tidak menimpa state baru. Semua input pencarian Android memakai debounce 150 ms agar render atau request tidak berjalan pada setiap karakter dan fokus keyboard tetap dipertahankan.

## 13. Observability

### 13.1 Log

JSON terstruktur: UTC time, level, service/version, request ID, route template, method, status, duration, actor ID bila sah, action ID, device hash, error code. Raw URL bertoken tidak dicatat.

Audit append-only untuk login, user/role, opening/closing, verifikasi, refund, koreksi, kas, ekspor, backup, restore, dan print. Audit menyimpan actor, role, objek, action, waktu server, hasil, tanpa secret.

### 13.2 Metrics

- HTTP count/duration/status/route, active request, panic, rejection, rate limit
- login, lockout, auth denial, CSRF/origin rejection
- order, claim, verify, idempotency duplicate/conflict, payment/refund/cash failure
- DB pool/query/transaction/lock duration
- sync outcome/lag, SSE connection
- job/integration outcome, disk/RSS/CPU
- backup age/duration/result dan restore result
- web RUM Core Web Vitals tanpa PII
- Android crash/ANR/startup/sync lag/outbox/print state melalui endpoint telemetry minimal yang disetujui

`/metrics` hanya loopback/admin network.

### 13.3 Health dan alert

- `/healthz`: proses hidup.
- `/readyz`: DB reachable, migration compatible, storage/media writable, worker heartbeat sehat. Integrasi eksternal tidak memengaruhi readiness.
- `/version`: commit dan build time tanpa detail OS/secret.

Monitor eksternal berjalan tiap menit. Alert transisi dan recovery dideduplikasi.

- P1: readiness gagal dua kali, transaction persistence gagal, disk <10%, restore gagal, error transaksi >5%/5 menit.
- P2: backup >26 jam, backup gagal, mutation p99 >1 detik/10 menit, sync oldest >5 menit, TLS <14 hari.
- P3: Sheets/Telegram gagal >30 menit atau CWV melampaui budget dua hari.

## 14. Backup dan restore

- Backup PostgreSQL konsisten harian 00.00 WIB.
- Retensi lokal dan offsite 30 hari, offsite terenkripsi.
- Manifest berisi checksum SHA-256, ukuran, schema version, app version, timestamp.
- Backup sukses hanya bila dapat dibaca ulang, checksum cocok, dan salinan offsite terverifikasi.
- Restore drill bulanan pada DB terisolasi: checksum, restore, migration compatibility, readyz, rekonsiliasi count/uang, login ulang, smoke nonproduksi.
- RPO offsite <=24 jam, RTO <=30 menit.
- Data Android belum sync tidak diklaim sudah dibackup server.
- Restore mengganti sync epoch. Klien bootstrap ulang tanpa menghapus outbox/print queue.
- Payment, refund fisik, work dispatch, dan print tidak direplay otomatis setelah restore.

## 15. Deployment Ubuntu langsung OS

Target: Ubuntu, 2 vCPU, RAM 2 GB, SSD 50 GB.

- systemd untuk Go API dan worker dari kode aplikasi yang sama.
- PostgreSQL lokal dengan backup terjadwal.
- Caddy untuk HTTPS, static web, reverse proxy API.
- Build di lingkungan development/CI, bukan production host.
- Artifact immutable per commit: server, worker, web, checksum, SBOM.
- Symlink `current` diganti atomik.
- Service memakai akun non-login khusus, `WorkingDirectory`, restart policy, resource limits, umask 077, stdout/stderr journal.
- Secret tidak berada pada unit file world-readable.
- Caddy config divalidasi sebelum reload.
- API N dan N-1 dipertahankan minimal satu siklus Android. Android mengirim versi client/API; server memberi error upgrade aman bila terlalu lama.

Manifest systemd, Caddyfile, backup timer, monitor timer, dan prosedur instalasi harus menjadi artefak reproducible tanpa secret sebelum rilis.

## 16. Pengujian dan quality gates

### 16.1 Setiap perubahan

Server:

```bash
gofmt -w <changed-go-files>
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./internal/...
```

Web:

```bash
pnpm typecheck
pnpm test
pnpm build
```

Android:

```bash
./gradlew clean :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
```

Tambahan: secret scan, dependency vulnerability scan, license check, `git diff --check`, migration test.

### 16.2 Server kandidat rilis

- PostgreSQL integration, migration, rollback-compatible binary.
- Restart pada setiap transisi kritis.
- Idempotency, race, auth revoke, CSRF/origin, rate limit, slowloris, body boundary.
- 50 order, 100 sync, dataset 10.000 order, soak 8 jam.
- Backup/restore/reconciliation.

### 16.3 Web kandidat rilis

- Unit aturan cart, opsi, status, persistence, countdown, idempotency.
- Component seluruh state mockup, dialog focus, image fallback, 320/360/390/412 px.
- Integration reload, back/forward, dua tab, ACK hilang, reprice, sold-out, expiry, refund, completed.
- Safari iPhone dan Chrome Android nyata, keyboard, safe area, slow network, offline, Web Vitals.

### 16.4 Android kandidat rilis

- JVM: uang, state, parser, outbox, ESC/POS.
- Instrumented: Room migration/restart, Keystore, layout target, process death, IME, focus, offline.
- HP fisik landscape dan tablet landscape nyata atau perangkat target yang disetujui.
- API 26 dan 35, termasuk permission Bluetooth API 31+.
- ECO80BT nyata: success, fail, unknown, reprint, manual.
- UAT login, opening, POS tunai/QRIS, verifikasi, antrean, Menu, Kas, Riwayat, Setting, stop orders, closing.

Bukti aktual masuk `apps/*/REPORT.md`. Test lama tidak membuktikan perubahan baru.

## 17. Rollout dan rollback

### 17.1 Rollout

1. Seluruh gate hijau, backup+restore drill lulus, disk cukup, secret/HTTPS/manifest siap.
2. Deploy staging menyerupai production, E2E dan soak.
3. Maintenance: stop orders, selesaikan transaksi aktif, backup terverifikasi.
4. Migrasi PostgreSQL dan deploy server dengan fitur baru default off.
5. Smoke read-only, lalu admin internal, satu kasir selama satu sesi.
6. Web UI v2: 10% sesi baru 30 menit, 50% dua jam, lalu 100%; assignment sticky.
7. Android: satu perangkat satu sesi, 25% perangkat satu hari, lalu seluruh perangkat.
8. Observasi 24 jam sebelum menghapus feature flag atau artifact sebelumnya.

Feature/capability flags hanya untuk mematikan pembacaan/UI baru. Tidak membuat jalur mutasi bisnis ganda.

### 17.2 Stop criteria

Hentikan rollout bila ada:

- kehilangan/duplikasi order, payment, antrean, kas, refund, atau print
- selisih rekonsiliasi yang tidak dapat dijelaskan
- migration, persistence, backup, atau restore gagal
- auth bypass, order leakage, CSRF, secret exposure, cleartext production
- readiness gagal >2 menit atau 5xx >1% selama 5 menit
- mutation p99 >1 detik selama 10 menit
- sync oldest >5 menit atau conflict/rejected tidak terduga >1%
- crash/ANR canary atau print unknown tanpa recovery
- CWV melampaui budget >20%

### 17.3 Rollback

1. Stop orders. Jangan menghapus atau mengubah transaksi agar rollback terlihat berhasil.
2. Bila schema kompatibel, alihkan symlink ke binary/web sebelumnya lalu verifikasi readyz, version, count, login, order read, dan total kas.
3. Bila binary lama tidak membaca schema baru, jangan downgrade. Lakukan forward fix.
4. Restore backup hanya sebagai keputusan bencana karena dapat membuang transaksi setelah RPO.
5. Android dihentikan distribusinya dan fitur dimatikan server-side. Downgrade APK hanya bila database dan outbox aman.
6. Setelah rollback, rekonsiliasi order/payment/cash, simpan audit, timeline, root cause, serta bukti tidak ada data hilang.

## 18. Urutan implementasi rekomendasi

1. PostgreSQL foundation, migration, universal idempotency, customer-session isolation, auth/CSRF/HTTPS.
2. Kontrak additive untuk media, customer progress/refund, POS QRIS, user, history, audit, print.
3. Web typed adapter, persistence/routing, design tokens, lalu parity layar per alur.
4. Android Room migration, auth aman, ID retry tetap, typed repositories.
5. Android shell/tokens, POS, Antrean, Menu, Kas, Riwayat, Setting.
6. Printer nyata, observability, deployment, backup/restore, load, UAT.
7. Hapus compatibility adapter, Activity lama, dan runtime JSON setelah seluruh bukti lulus.

Urutan ini mendahulukan risiko data dan keamanan sebelum visual karena UI baru tidak boleh memperluas jalur transaksi yang dapat bocor atau menggandakan efek.

## 19. Pilihan teknis yang dikunci bila dokumen disetujui

- PostgreSQL menjadi runtime produksi; JSON hanya sumber migrasi sementara.
- Backend Go memakai arsitektur acuan `golang-clean-architecture` dengan Fiber, GORM, logrus, viper, validator (§3.1).
- Preact tanpa router/global-state/schema library baru.
- Android XML View dalam satu shell Activity, tanpa Fragment/Compose/Retrofit/DI.
- `HttpURLConnection`, parser manual typed, Room, Android Keystore, Bluetooth RFCOMM native.
- Worker sync aktif saat aplikasi operasional; WorkManager ditunda sampai kebutuhan background terbukti.
- Caddy + systemd pada Ubuntu direct OS.
- Keyset pagination, universal processed action ledger, SSE signal-only.
- Media filesystem content-addressed dengan metadata PostgreSQL.
- Printer fisik dikelola Android; server menyimpan intent dan audit result.

## 20. Gerbang berikutnya

Setelah tech spec disetujui, `tasks.md` ditulis ulang menjadi task implementasi kecil dengan dependency, file/layer tujuan, acceptance criteria, migration/rollback, dan verification command. Implementasi UI mockup belum dimulai sampai tasks disetujui.

## Riwayat perubahan

- 11 November 2026: tambah 7.5 untuk FR120 sampai FR124 (QR meja, notifikasi lokal, identitas pesanan kasir, gambar QRIS, template struk).
- 6 November 2026: arsitektur backend, web, dan Android diperjelas dengan diagram alur, struktur folder target, tanggung jawab layer, ownership state, alur use case, batas dependensi, pengujian, serta aturan review.
- 6 November 2026: draf pertama dari product spec, features, keputusan system design/database/API vault, audit kode backend, web, Android, serta operasi aktual.
- 24 November 2026: §3.1 backend diganti ke arsitektur acuan `golang-clean-architecture` (delivery/usecase/repository/entity/model, Fiber, GORM, logrus, viper, validator); disetujui Wildan.

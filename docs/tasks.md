# Tasks Implementasi The Kujie

Status: **Disetujui Wildan, 6 November 2026**

Revisi: 6 November 2026

Acuan disetujui:

- [product-spec](product-spec.md), 6 November 2026
- [features](features.md), 6 November 2026
- [tech-spec](tech-spec.md), 6 November 2026
- [development-standard](development-standard.md)

Mockup:

- Web: `mockup/kujie-table-flow.html`
- Android: `mockup/kujie-cashier.html`

## 1. Aturan eksekusi

1. Implementasi mengikuti urutan dependency, bukan nomor platform.
2. Backend, web, dan Android boleh paralel hanya setelah kontrak dependency tersedia dan teruji.
3. Setiap task menyebut fitur, layer, sumber state, transaksi/idempotensi bila ada, migration/rollback, dan verification.
4. Kode lama dipertahankan melalui adapter hanya selama migrasi. Tidak membuat jalur mutasi bisnis kedua.
5. Perubahan di luar product spec, features, atau tech spec berhenti untuk keputusan pemilik.
6. Task selesai hanya setelah command verifikasi nyata lulus dan bukti ditulis ke `apps/*/REPORT.md`.
7. Tidak commit, deploy, atau menghapus compatibility path tanpa instruksi pemilik.
8. Reserve, payment gateway otomatis, aplikasi dapur terpisah, akses order lintas browser, dan stok numerik tetap ditunda.

## 2. Quality gates bersama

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

Repo:

```bash
git diff --check
make test
make lint
```

Kandidat rilis menambah integration, migration, restart, security, load, browser nyata, HP/tablet fisik, printer nyata, backup/restore, rollout, dan rollback test sesuai tech spec.

## 3. Milestone M0, baseline dan enforcement arsitektur

### T000. Rekonsiliasi working tree dan baseline

- Area/layer: seluruh platform, tanpa perubahan perilaku.
- Dependensi: dokumen disetujui.
- Pekerjaan: petakan semua perubahan lokal lama terhadap commit terakhir; pisahkan perubahan dokumen, Android lama, mockup, dan artefak; jangan menimpa atau menghapus perubahan pengguna.
- Selesai: baseline test tiap platform dicatat; file yang sudah berubah memiliki pemilik dan tujuan jelas.
- Verifikasi: `git status --short`, quality gates yang dapat dijalankan.
- Rollback: tidak ada mutasi kode pada task ini.

### T001. Selaraskan development standard

- Area/layer: dokumentasi arsitektur.
- Dependensi: T000.
- Pekerjaan: selaraskan `docs/development-standard.md` dengan arsitektur backend `httpapi/application/domain/postgres`, web container/presentational, Android `ui/application/domain/data`, serta aturan ownership dan larangan dependensi.
- Selesai: review checklist dapat dipakai untuk menolak pelanggaran arsitektur.
- Verifikasi: pemeriksaan link, heading, `git diff --check`.
- Rollback: dokumentasi dapat dikembalikan tanpa dampak data.

### T002. Tambah architecture checks minimum

- Area/layer: build/lint.
- Dependensi: T001.
- Pekerjaan: gunakan pemeriksaan native/skrip kecil untuk mencegah import terlarang yang dapat diperiksa deterministik, tanpa framework arsitektur baru.
- Selesai: contoh import UI ke DB/network dan domain ke framework gagal gate; struktur aktual yang sah lulus.
- Verifikasi: `make lint` serta self-test skrip.
- Rollback: hapus gate bila false-positive memblokir kode sah, dokumentasikan penggantinya.

## 4. Milestone M1, fondasi backend PostgreSQL dan keamanan

### T010. Konfigurasi PostgreSQL dan composition root

- Area/layer: server `config`, `cmd/server`, `cmd/worker`.
- Dependensi: T002.
- Pekerjaan: tambah parsing `DATABASE_URL`, pool, lifecycle, readiness dependency, composition root API dan worker. Secret hanya environment/file aman.
- State resmi: PostgreSQL.
- Selesai: startup gagal aman bila konfigurasi produksi tidak lengkap; shutdown graceful; pool tertutup.
- Verifikasi: unit config, startup integration, `go test`, `go vet`.
- Rollback: binary lama tetap dapat memakai JSON selama compatibility window.

### T011. Schema PostgreSQL dan migration runner

- Area/layer: server `postgres/migrations`.
- Dependensi: T010.
- Pekerjaan: buat schema akses, sesi, katalog, customer session, order, payment, fulfillment, cash, refund, print, sync, audit, outbox sesuai tech spec; constraint dan indeks wajib.
- Transaksi: setiap migration atomik bila PostgreSQL mendukung.
- Selesai: fresh migrate dan migrate dari setiap versi didukung lulus; version tercatat.
- Verifikasi: integration migration, constraint tests, query plan untuk indeks jalur panas.
- Rollback: expand-only; rollback binary melalui schema kompatibel, bukan drop fakta.

### T012. Repository ports dan transaction runner

- Area/layer: server `application`, `postgres`.
- Dependensi: T011.
- Pekerjaan: definisikan port I/O minimum berdasarkan use case nyata; transaction runner dan repository adapter per fitur; domain tetap bebas SQL.
- Selesai: application test memakai fake port; integration test memakai PostgreSQL yang sama.
- Verifikasi: unit application, integration repository, architecture check.
- Rollback: adapter JSON lama tetap di belakang port sampai cutover.

### T013. Import JSON ke PostgreSQL dan rekonsiliasi

- Area/layer: server migration/ops.
- Dependensi: T011, T012.
- Pekerjaan: import BackupBundle v1 dengan ID, nominal, antrean, referensi, actor, dan audit tetap; hasilkan laporan count/checksum/selisih.
- Selesai: import fixture aktual idempotent ke DB kosong; import ulang ditolak/aman; selisih nol.
- Verifikasi: migration fixture, checksum uang, session/order/payment/cash reconciliation.
- Rollback: DB target dibuang sebelum cutover; bundle sumber tidak diubah.

### T014. Universal processed action dan change log

- Area/layer: server application, sync, PostgreSQL.
- Dependensi: T012.
- Pekerjaan: simpan scope, action ID, canonical request hash, actor, outcome, response, audit, dan change position dalam transaksi yang sama.
- Idempotensi: duplicate payload sama mengembalikan outcome lama; ID sama payload berbeda ditolak.
- Selesai: seluruh mutasi uang/status utama memakai mekanisme sama.
- Verifikasi: retry, ACK hilang, payload mismatch, race, restart.
- Rollback: endpoint lama diarahkan ke use case sama; tidak ada dual mutation.

### T015. Customer session isolation, cookie, CSRF

- Area/layer: server access/httpapi.
- Dependensi: T012.
- Pekerjaan: session acak per browser, bukan per meja; cookie HttpOnly/SameSite/Secure/TTL; Origin, Sec-Fetch-Site, CSRF token pada mutasi.
- Selesai: dua browser meja sama tidak berbagi order; kode order/antrean tidak membuka akses.
- Verifikasi: ownership, cookie flags, CSRF/origin, expiry, restart tests.
- Rollback: feature flag read compatibility hanya untuk sesi lama; tidak mengendurkan ownership.

### T016. Auth staf, revoke, rate limit, server timeout

- Area/layer: server access/httpapi/config.
- Dependensi: T012.
- Pekerjaan: opaque session, absolute/idle expiry, revoke user/device, lockout, rate limit, body/header/timeouts, redaction.
- Selesai: user nonaktif kehilangan akses; login error aman; `429` memberi `Retry-After`.
- Verifikasi: auth/revoke/rate/slow request/body boundary tests.
- Rollback: limit konfigurabel; kontrol auth tidak boleh dimatikan pada produksi.

### T017. Cutover PostgreSQL development

- Area/layer: server composition/ops.
- Dependensi: T013 sampai T016.
- Pekerjaan: shadow read, maintenance final import, pilih PostgreSQL sebagai runtime development, pertahankan bundle pra-cutover read-only.
- Selesai: restart mempertahankan seluruh fakta; JSON tidak menerima write baru.
- Verifikasi: restart suite, reconciliation, full server gate.
- Rollback: sebelum write PostgreSQL dibuka, kembali ke bundle; setelah write, forward fix kecuali restore disetujui.

## 5. Milestone M2, kontrak backend additive

### T020. Katalog, opsi, setting, media

- Area/layer: server catalog/application/httpapi/postgres/ops.
- Dependensi: T017.
- Pekerjaan: description, display order, image variants, availability, min/max/required, shared fee/rounding settings, media validation/content address.
- Selesai: web/Android membaca katalog sama; server menolak konfigurasi item invalid; kasir/admin role terpisah.
- Verifikasi: catalog contract, media security, image failure, version conflict tests.
- Rollback: field additive; client lama mengabaikan field baru.

### T021. Customer order, submission lookup, progress dan refund summary

- Area/layer: server order/payment/fulfillment/refund/httpapi.
- Dependensi: T014, T015, T020.
- Pekerjaan: customer Idempotency-Key, lookup submission, order detail/list berstatus semantik, receipt, fulfillment summary, refund summary.
- Selesai: retry tidak menggandakan; pelanggan hanya melihat order sesi browsernya.
- Verifikasi: lost response, two tabs, ownership, status mapping, keyset pagination.
- Rollback: endpoint/field additive; adapter lama tetap read-only compatible.

### T022. POS QRIS tanpa customer session

- Area/layer: server order/payment/application.
- Dependensi: T014, T020.
- Pekerjaan: `order.create_qris_sale` membuat order counter, snapshot, checkout QRIS, audit/change secara atomik.
- Selesai: POS QRIS online dapat dibuat tanpa meja; belum lunas tidak mendapat antrean.
- Verifikasi: retry/race/expiry/verify/reference uniqueness tests.
- Rollback: capability flag mematikan create baru; record yang ada tetap terbaca.

### T023. User admin dan session history

- Area/layer: server access/session/history.
- Dependensi: T016, T017.
- Pekerjaan: create/update/deactivate/reset access user, current/historical sessions, opening/closing actor+role, keyset history.
- Selesai: password lama tidak terbaca; deactivate mencabut token; kasir/admin read scope benar.
- Verifikasi: role matrix, revoke, pagination stability, audit tests.
- Rollback: field/endpoint additive; user tidak dihapus permanen.

### T024. Cash, correction, refund, audit history

- Area/layer: server cash/refund/correction/history.
- Dependensi: T014, T017.
- Pekerjaan: ledger append-only, transfer dua sisi, refund umum, correction record, cash count, filter/history stabil.
- Selesai: rekonsiliasi dapat diturunkan dari record; transaksi asal tidak diubah.
- Verifikasi: atomicity, concurrent refund, cumulative limit, closing race, reconciliation.
- Rollback: reversal/forward correction, tidak edit/delete ledger.

### T025. Persistent print intent dan result audit

- Area/layer: server print/application/postgres/httpapi.
- Dependensi: T014, T017.
- Pekerjaan: simpan print intent, result success/failed/unknown/manual/reprint dari Android; tidak mengontrol Bluetooth server-side.
- Selesai: print terpisah dari payment/fulfillment; reprint terkait job asal.
- Verifikasi: idempotency, role, state transition, history tests.
- Rollback: capability flag mematikan submission baru; audit lama dipertahankan.

### T026. Sync pull/push, conflict, SSE signal

- Area/layer: server sync/httpapi/postgres.
- Dependensi: T014, T020 sampai T025.
- Pekerjaan: push batch dependency, action lookup, conflict list, cursor/epoch/change log, SSE sebagai sinyal.
- Selesai: accepted/duplicate/conflict/rejected/blocked/unknown dapat dibedakan; cursor stabil setelah restart.
- Verifikasi: 100 action, partial failure, ACK hilang, epoch reset, SSE reconnect.
- Rollback: API additive N/N-1; client lama tetap memakai kontrak lama selama compatibility window.

## 6. Milestone M3, fondasi web dan parity mockup

### T030. Typed API, route, persistence, polling

- Area/layer: web `lib`, `app.tsx`.
- Dependensi: T021, T020.
- Pekerjaan: DTO parser, error mapping, route parser, versioned sessionStorage, stable request IDs, BroadcastChannel, polling policy.
- State resmi: server; cart/pending identity milik browser.
- Selesai: reload/back/two-tab/lost response aman tanpa raw enum.
- Verifikasi: unit parser/route/persistence/polling/idempotency, typecheck/build.
- Rollback: storage envelope berversi; data invalid dibuang aman tanpa menyentuh order server.

### T031. Web design tokens dan shell responsif

- Area/layer: web styles/components shell.
- Dependensi: T030.
- Pekerjaan: token warna, type, spacing, radius, focus, safe area, loading/error/empty primitives sesuai mockup.
- Selesai: viewport 320 sampai 412 px tanpa overflow; touch/focus/accessibility minimum terpenuhi.
- Verifikasi: component tests, browser viewport matrix, contrast/focus checks.
- Rollback: CSS terisolasi; capability assignment dapat kembali ke UI lama.

### T032. Home, meja, katalog

- Area/layer: web pages/components customer menu.
- Dependensi: T020, T030, T031.
- Pekerjaan: QR/table error, konfirmasi Home satu kali, header, search, category, image/fallback, sold-out, retry.
- Selesai: QR invalid tidak fallback; cart bertahan saat filter; state sesuai mockup.
- Verifikasi: component/integration/browser tests.
- Rollback: UI flag; session/order server tidak berubah.

### T033. Option sheet dan cart

- Area/layer: web cart/domain/components/pages.
- Dependensi: T032.
- Pekerjaan: single/multi option, min/max/required, qty, note 200, merge identity, edit/delete confirmation, service type, official reprice.
- Selesai: seluruh acceptance F05 lulus; tidak menghitung fee resmi dari konstanta UI.
- Verifikasi: unit cart/property cases, component keyboard/modal, integration reprice/sold-out.
- Rollback: cart envelope migrasi; draf lama dapat dibuang dengan pemberitahuan, order server tidak terpengaruh.

### T034. Checkout dan QRIS pelanggan

- Area/layer: web payment page/components.
- Dependensi: T021, T030, T033.
- Pekerjaan: checkout stable ID, amount dominan, QR, save QR, countdown, instructions, claim, unknown result recovery.
- Selesai: klik ganda/reload/dua tab/ACK hilang menghasilkan satu order.
- Verifikasi: integration lost response, expiry, claim, polling, offline, accessibility.
- Rollback: UI flag; pending ID tetap dapat di-lookup lewat UI lama.

### T035. Pesanan Saya dan detail

- Area/layer: web order pages/components.
- Dependensi: T021, T030, T031.
- Pekerjaan: kartu ringkas, semantic labels/actions, receipt, payment/refund/progress summary, reorder review.
- Selesai: tanpa raw enum dan panel dapur/bar; akses browser lain ditolak.
- Verifikasi: state matrix, ownership, reload, completed/refund/reorder tests.
- Rollback: UI flag; endpoint additive tetap kompatibel.

### T036. QA web nyata dan performance gate

- Area/layer: web acceptance.
- Dependensi: T032 sampai T035.
- Pekerjaan: Safari iPhone, Chrome Android, 320/360/390/412 px, keyboard, safe area, slow/offline, LCP/INP/CLS, accessibility.
- Selesai: budget tech spec lulus; bukti masuk `apps/web/REPORT.md`.
- Verifikasi: automated gates plus hasil browser nyata.
- Rollback: tahan rollout pada UI lama.

### T036b. Kesamaan visual web dengan mockup

- Area/layer: web UI.
- Dependensi: T036.
- Pekerjaan: layar pelanggan (katalog, popup opsi, keranjang, QRIS, verifikasi, kedaluwarsa, antrean, Pesanan Saya) memakai markup dan CSS `mockup/kujie-table-flow.html`; aset WebP dan ikon Lucide statis; foto menu dari `image_url` server.
- Skala katalog: server gzip jalur `/customer/catalog`; web batasi render 40 menu + tombol lanjut + `content-visibility`.
- Selesai: ukuran elemen katalog sama dengan mockup di lebar 412 px; JS gzip <=60 KiB, CSS gzip <=25 KiB.
- Verifikasi: tes komponen, screenshot 390 px, perbandingan ukuran elemen; Safari iPhone nyata belum terbukti.
- Rollback: kembali ke commit sebelum T036b.

Bukti frontend (WebKit 26, mesin Safari, 375x635 / 320x568 / 390x844, dine-in dan bawa pulang):
- axe-core (WCAG 2 A/AA, 2.1 AA, best-practice) bersih di 8 layar: konfirmasi meja, katalog, popup opsi, QRIS, Pesanan Saya, verifikasi, kedaluwarsa, antrean.
- Fokus input/textarea: font 16px, `visualViewport.scale` tetap 1 di WebKit.
- `viewport-fit=cover` dipasang; padding `env(safe-area-inset-*)` diuji dengan nilai 47/34px (simulasi): header, tombol, footer tidak tertutup.
- Foto menu 480x360 lewat `image_url`: lazy, CLS 0, tanpa overflow horizontal, popup tetap muat.
- Offline vs server tak terjangkau: dua pesan berbeda tampil.
- Status `not_found`, `late_arrival`, `partial`: tampil, tanpa overflow.
- Simpan QRIS: `qris-<kode>.png`, `image/png`, tanda tangan PNG sah.
- Belum bisa dibuktikan tanpa perangkat: perilaku unduh di Safari iOS, VoiceOver, QRIS asli, notch/home indicator asli.

## 7. Milestone M4, fondasi Android aman dan offline

### T040. Room migration dan durable outbox

- Area/layer: Android data/room/sync/application.
- Dependensi: T000, T026.
- Pekerjaan: schema export, migration dari v3, draft+outbox transaction, stable action/object ID, persistent sequence, ACK/cursor/epoch transaction.
- Selesai: restart/process death tidak menghilangkan draf/outbox/conflict/print queue.
- Verifikasi: JVM+instrumented migration/restart/ACK loss/100 actions.
- Rollback: backup schema lama; tanpa destructive migration; forward migration bila data sudah ditulis.

### T041. Secure auth dan typed API client

- Area/layer: Android data/api/auth/repository.
- Dependensi: T016, T040.
- Pekerjaan: Keystore AES-GCM token, serialized refresh, one ApiClient, DTO/parser typed, unknown-safe enum, timeout/error/result types.
- Selesai: UI tidak menerima JSON; logout/revoke membersihkan token; cleartext release mati.
- Verifikasi: parser, 401 concurrency, Keystore, process restart, manifest tests.
- Rollback: logout paksa bila token format berubah; tidak kembali ke token plaintext.

### T042. Repository per fitur dan screen state contracts

- Area/layer: Android application/domain/data repository.
- Dependensi: T040, T041.
- Pekerjaan: Auth, Session, Catalog, Order, Payment, Fulfillment, Cash, Print, Sync contracts; immutable screen states; controller boundaries.
- Selesai: Activity tidak mengakses DAO/network/JSON; retry memakai ID awal.
- Verifikasi: architecture checks, JVM domain/application tests.
- Rollback: adapter repository dapat membungkus implementasi lama sementara, tanpa dual state authority.

## 8. Milestone M5, Android shell dan halaman mockup

### T050. Design resources, shell, portrait gate

- Area/layer: Android UI/resources.
- Dependensi: T042.
- Pekerjaan: colors/dimens/styles/strings/font, MainActivity shell, header/sidebar/modal host, six destinations, tablet/HP landscape, portrait rotate guidance.
- Selesai: navigasi tidak menumpuk Activity; state/focus destination pulih.
- Verifikasi: JVM state, lint, screenshots/layout checks, HP landscape dan tablet target.
- Rollback: feature flag launcher menuju Activity lama selama transisi.

### T051. Login dan opening dalam arsitektur baru

- Area/layer: Android UI/application access/session.
- Dependensi: T023, T041, T050.
- Pekerjaan: login states, password visibility, opening review, Rp0, discrepancy reason, actor/role, existing session continuation.
- Selesai: login tidak membuka sesi otomatis; admin/kasir actor benar.
- Verifikasi: unit, API integration, restart, concurrent opening, device UAT.
- Rollback: Activity lama tetap adapter ke use case sama sampai parity.

### T052. POS tunai dan QRIS

- Area/layer: Android UI/application order/payment.
- Dependensi: T022, T040 sampai T051.
- Pekerjaan: layout dua panel, catalog/options/cart, cash tender/change, QRIS online, draft/offline label, stable retry ID.
- Selesai: cart dibersihkan hanya setelah local/server write; payment/queue resmi atomik.
- Verifikasi: domain/UI/integration, offline/restart/lost response, HP/tablet UAT.
- Rollback: capability flag per payment method; draf/outbox dipertahankan.

### T053. Antrean dan verifikasi

- Area/layer: Android UI/application payment/fulfillment.
- Dependensi: T026, T042, T050.
- Pekerjaan: queue list/detail/dock, payment verification, produce/deliver per group, semantic local/server state.
- Selesai: retry tidak menggandakan payment/progress; completed hanya setelah seluruh grup diserahkan.
- Verifikasi: state/race/offline/restart/UI tests.
- Rollback: Activity lama membaca use case sama; pending action tidak dihapus.

### T054. Menu

- Area/layer: Android UI/application catalog.
- Dependensi: T020, T026, T042, T050.
- Pekerjaan: cards/filter/detail/editor, availability offline untuk kasir, master/media/version conflict untuk admin.
- Selesai: role benar; snapshot transaksi lama tetap utuh.
- Verifikasi: role, conflict, media, offline sync, UI device tests.
- Rollback: master create/update capability flag; availability outbox tetap diproses.

### T055. Kas

- Area/layer: Android UI/application cash.
- Dependensi: T024, T026, T042, T050.
- Pekerjaan: account balances, ledger, transfer, count, filter, reconciliation, role state.
- Selesai: transfer dua sisi; QRIS tidak disebut saldo aktual tanpa sumber.
- Verifikasi: amount/role/offline/conflict/pagination/device tests.
- Rollback: mutasi baru dimatikan; history tetap read-only.

### T056. Riwayat

- Area/layer: Android UI/application history.
- Dependensi: T023 sampai T025, T042, T050.
- Pekerjaan: session/order/payment/refund/correction/cash/print history, search/filter/keyset/detail/reprint permission.
- Selesai: kasir/admin scope benar; pagination stabil.
- Verifikasi: role, cursor, new-data insertion, device UI tests.
- Rollback: read-only page dapat dimatikan tanpa dampak data.

### T057. Setting

- Area/layer: Android UI/application access/catalog/print/sync.
- Dependensi: T023, T025, T026, T042, T050.
- Pekerjaan: user, category/work group, rounding/fee, printer, sync status/conflict actions.
- Selesai: kasir hanya bagian berizin; conflict tidak hilang otomatis.
- Verifikasi: role matrix, validation, revoke, sync states, device tests.
- Rollback: write capability per section dapat dimatikan; read state tetap tersedia.

### T058. Stop orders dan closing

- Area/layer: Android UI/application session/cash/sync.
- Dependensi: T024, T026, T051 sampai T057.
- Pekerjaan: blockers, stop orders, active bills, count/reason, paper/emergency acknowledgement, offline draft, final online close.
- Selesai: double click/retry menutup sekali; integrasi pendukung tidak memblokir closing sah.
- Verifikasi: blocker matrix, offline/restart, race, admin substitute, device UAT.
- Rollback: final close capability dimatikan bila blocker salah; draf dipertahankan.

### T059. ECO80BT print pipeline

- Area/layer: Android data/printer/application/UI.
- Dependensi: T025, T040, T042, T053.
- Pekerjaan: paired device, permission API 26/35, RFCOMM, ESC/POS, persistent job/attempt, success/failed/unknown/reprint/manual/test print.
- Selesai: unknown tidak auto-reprint; reprint berlabel dan nomor tetap.
- Verifikasi: encoder unit, permission, disconnect-during-write, restart, ECO80BT nyata.
- Rollback: printing dapat dimatikan; manual path tercatat; job tidak dihapus.

### T060. Hapus Activity operasional lama

- Area/layer: Android cleanup.
- Dependensi: T051 sampai T059 lulus parity.
- Pekerjaan: pindahkan seluruh entry point ke shell, hapus adapter/Activity/resource mati, perbarui manifest/tests.
- Selesai: tidak ada dua jalur UI untuk mutasi sama; dead code tidak tersisa.
- Verifikasi: clean build/lint/unit/instrumented/device UAT.
- Rollback: dilakukan hanya setelah artifact shell stabil tersedia; restore artifact sebelumnya, bukan data downgrade.

## 9. Milestone M6, operasi dan observability

### T070. Structured log, metrics, health, alerts

- Area/layer: server operations.
- Dependensi: T017, T026.
- Pekerjaan: JSON log redacted, RED metrics, business/sync/job metrics, healthz/readyz/version, alert transitions.
- Selesai: readiness hanya dependency kritis; metrics loopback/admin; no secret/PII.
- Verifikasi: failure injection, redaction, alert dedup/recovery tests.
- Rollback: telemetry failure tidak memblokir transaksi; endpoint metrics dapat dimatikan.

### T071. Persistent worker dan integrasi

- Area/layer: server worker/ops/outbox.
- Dependensi: T017, T070.
- Pekerjaan: outbox worker untuk media/export/Sheets/Drive/Telegram dengan retry identity dan bounded concurrency.
- Selesai: gangguan integrasi tidak membatalkan transaksi atau closing; retry tidak menggandakan efek.
- Verifikasi: restart/partial failure/idempotency/backoff tests.
- Rollback: worker dapat dihentikan; job tertunda tetap tersimpan.
- Status (14 Nov 2026): **Sebagian.** Worker outbox + retry terbukti di mesin dev dengan endpoint HTTP tiruan (gagal 500, retry, sukses ke-3, payload benar; lihat `ops/DRILL-REPORT.md` bagian 3). Bukan bukti: bot Telegram dan Apps Script/Sheets asli.

### T072. Backup, restore, reconciliation

- Area/layer: operations/PostgreSQL/media.
- Dependensi: T017, T071.
- Pekerjaan: backup harian, manifest/checksum, offsite encrypted, retention, isolated restore, sync epoch, reconciliation.
- Selesai: RPO/RTO tech spec dibuktikan; Android unsynced tidak diklaim terbackup.
- Verifikasi: restore drill dan laporan count/uang/schema.
- Rollback: backup lama tidak dihapus sampai backup baru terverifikasi.
- Status (14 Nov 2026): **Sebagian.** Drill lokal nyata: backup, enkripsi age, offsite rclone `local`, restore ke DB lain, reconcile nol selisih, hitungan + checksum baris sama, media identik, dump rusak ditolak (`ops/DRILL-REPORT.md` bagian 1-2). Bukan bukti: GDrive asli, data produksi, RTO 30 menit pada ukuran produksi (dump drill 150 KB, restore 0,23 dtk), host Ubuntu, WAL/PITR.

### T073. Ubuntu systemd dan Caddy artifacts

- Area/layer: deployment.
- Dependensi: T070 sampai T072.
- Pekerjaan: reproducible API/worker services, timers, Caddy HTTPS/static/proxy, immutable artifacts/checksums/SBOM, resource limits.
- Selesai: install/update/rollback staging dapat diulang tanpa secret repo.
- Verifikasi: config validation, clean host deployment, readyz/version/TLS/rollback smoke.
- Rollback: atomic symlink ke artifact kompatibel; forward fix bila schema tidak kompatibel.
- Status (14 Nov 2026): **Kode ada, belum terbukti.** Artefak (systemd, Caddyfile, install.sh) ada; `caddy` dan `systemd-analyze` tidak ada di mesin ini; host Ubuntu bersih, TLS, timer nyata belum diuji. Blocker: staging Ubuntu dari Wildan.
- Status (16 Nov 2026): **Sebagian, terbukti di host nyata** `43.157.206.189` (Ubuntu 24.04, 2 vCPU / 1,9 GB, host dipakai bersama): `install.sh install` lalu `update` ke rilis kedua, `rollback` ke rilis pertama (versi di `/version` berganti benar), `caddy validate`, `/`, `/readyz`, `/healthz` 200 dari luar lewat Caddy, timer backup/monitor terdaftar, backup manual membuat dump skema 16 (44 tabel) + manifest. Bug ditemukan dan diperbaiki: tarball dibuat di macOS membawa file `._` dan UID 501 sehingga `install.sh` gagal di `rmdir`; Caddyfile gagal di site `http://` karena blok `tls`. TLS terbukti (16 Nov 2026): `kujie.my.id` A record ke host, sertifikat Let's Encrypt terbit (tls-alpn-01, berlaku sampai 14 Feb 2027), HTTPS 200 untuk `/`, `/readyz`, `/healthz`, HSTS dan X-Frame-Options aktif, HTTP redirect 308 ke HTTPS. Admin pertama dibuat lewat `ops create-admin` (`bin/create-admin.sh`, password diketik di terminal server, hanya jalan bila belum ada pengguna; diuji di skema sementara: sukses, kedua kali ditolak, password pendek ditolak, hash bcrypt, audit tercatat). APK `fast` dengan `https://kujie.my.id` dipasang di emulator Android 35: layar login tampil, sandi salah sengaja menghasilkan `Username atau kata sandi salah.` dari server staging (log API mencatat `POST /api/v1/staff/auth/login`), jadi rantai app, TLS, Caddy, API, DB terbukti. Login dengan sandi asli dan alur jual ke staging belum diuji. Belum: `systemd-analyze verify`, enkripsi age dan offsite (kunci dan remote belum disetel), Telegram, Sheets/Drive, host bersih khusus.
- Status (17 Nov 2026): HP SM-A325F login ke `https://kujie.my.id`, buka sesi, pesanan Meja 1 (QRIS terverifikasi) masuk server. Dua lubang ketemu: DB baru tanpa akun kas `drawer`/`cafe` (Buka sesi gagal; `ops create-admin` kini menanamnya) dan penanda sync lama dari server lain ditolak 409 tanpa pemulihan (SyncEngine kini reset dan tarik ulang). Antrean menampilkan A-01 Lunas di HP (screenshot dilihat). Tes `pullStartsOverWhenServerRejectsTheCursor` lulus di emulator (9 tes, 0 gagal, 1 skip LiveServerTest). Rilis `v0.9.0-stg5` (create-admin dengan akun kas) terpasang di staging, `/readyz` 200.

## 10. Milestone M7, acceptance dan rollout

### T080. Server security, race, load, soak

- Area/layer: server QA.
- Dependensi: seluruh M1, M2, M6.
- Pekerjaan: migration/restart/idempotency/auth/CSRF/rate/race, 50 order, 100 sync, 10.000 order, soak delapan jam.
- Selesai: budget, invariant, dan rekonsiliasi lulus; bukti `apps/server/REPORT.md`.
- Rollback: rilis diblokir pada kegagalan.
- Status (16 Nov 2026): **Sebagian.** Emulator Android 35 (arm64, AVD `kujie35`): 7 tes instrumented lulus (Room migrasi 3 ke 4, outbox 100 aksi, token store terenkripsi, parser sync, debounce pencarian); `LiveServerTest` dilewati karena butuh argumen `liveServer` dan `livePassword`. Soak 8 jam lokal dimulai 16 Nov 09:00 WIB, log `~/.hermes/cache/scratch/soak8h.log`. Belum: soak 8 jam di staging Ubuntu 2 vCPU / 2 GB.

### T081. Cross-platform E2E

- Area/layer: server, web, Android.
- Dependensi: T036, T060, T080.
- Pekerjaan: jalankan 10 skenario F20, termasuk restart/offline, ACK hilang, concurrency, revoked user, changed master, backup restore.
- Selesai: satu sumber state resmi; tidak ada efek ganda atau status palsu.
- Verifikasi: automated where possible, physical UAT for browser/device/printer.
- Rollback: rilis diblokir pada kegagalan.
- Status (14 Nov 2026): **Sebagian.** Otomatis web+server tanpa HP: `apps/web/e2e/run.sh` hijau 2x berurutan (47 cek, termasuk restart server di tengah sesi, ACK aksi hilang idempoten, backup-restore-reconcile). Belum: UAT fisik browser/HP/printer, skenario Android (revoked user, changed master di perangkat), mode offline Android. Bukti: `ops/DRILL-REPORT.md` bagian 4.

### T082. Rollout canary

- Area/layer: operasi/rilis.
- Dependensi: T081.
- Pekerjaan: staging, backup, migration, internal admin, satu kasir, web 10/50/100%, Android satu perangkat/25%/100%, observasi.
- Selesai: seluruh stop criteria tech spec tetap nol atau dalam budget.
- Verifikasi: dashboard, reconciliation, readiness, logs, staff sign-off.
- Rollback: stop orders, capability flag, compatible artifact rollback atau forward fix sesuai tech spec.
- Status (14 Nov 2026): **Belum.** Tanpa staging, tanpa mekanisme persentase 10/50/100% di repo. Checklist `ops/CANARY.md` diberi status nyata; opsi canary satu toko menunggu keputusan Wildan.

### T083. Hapus compatibility path

- Area/layer: server/web/Android cleanup.
- Dependensi: T082 dan satu compatibility cycle selesai.
- Pekerjaan: hapus JSON runtime, endpoint/adapters/UI lama, feature flag sementara, dead code; pertahankan migration/audit yang dibutuhkan.
- Selesai: satu jalur produksi per use case; full gate dan restore tetap lulus.
- Verifikasi: repo search, clean builds, E2E, restart/restore.
- Rollback: hanya dilakukan setelah artifact sebelumnya dan data compatibility diverifikasi.
- Status (14 Nov 2026): **Belum.** Syarat: T082 selesai, satu siklus kompatibilitas Android berjalan bersih (N dan N-1), sign-off Wildan, lalu full gate, E2E, dan restore drill ulang setelah penghapusan.

## 10b. Milestone M8, Setting admin dan notifikasi (FR120 sampai FR124)

Acuan: tech-spec 7.5. Dependensi bersama: T020, T023, T057, T059. Urutan: T090, T091, T092, T093, T094, T095.

### T090. Identitas pesanan kasir

- Area/layer: server order/httpapi/postgres, Android POS.
- Dependensi: T052.
- Pekerjaan: migration `0010` kolom `customer_label`; validasi wajib 1 sampai 60 karakter pada `order.create_cash_sale` dan `order.create_qris_sale`; tampil di antrean, riwayat, search, receipt; field wajib di POS dengan label meja (dine in) atau nama (takeaway); outbox lama tanpa field tidak ditolak.
- Selesai: pesanan kasir tanpa label ditolak server dan klien; label tampil di semua daftar.
- Verifikasi: DB test validasi, search riwayat, parser Android, test outbox lama.
- Rollback: kolom additive dengan default kosong; validasi wajib dapat dimatikan lewat flag server.

### T091. Daftar dan kelola QR meja

- Area/layer: server tables/httpapi/postgres, Android Setting.
- Dependensi: T057.
- Pekerjaan: `qr_token` pada `cafe_tables`; `GET /staff/tables`; action `table.set_active` dan `table.regenerate_qr` admin saja dengan audit; bagian QR meja di Setting dengan daftar, status, cetak/unduh; tombol admin tambah meja dan ubah nama (`table.upsert`, create tanpa id/code, rename tidak mengganti QR); web menolak QR nonaktif atau lama.
- Selesai: kasir hanya melihat; regenerasi membuat QR lama tidak berlaku.
- Verifikasi: role matrix 403, regenerasi, web lookup QR lama, optimistic version, audit.
- Rollback: kolom additive; bagian UI dapat disembunyikan, QR lama tetap berlaku.

### T092. Gambar QRIS oleh admin

- Area/layer: server settings/media/httpapi, Android Setting, web checkout.
- Dependensi: T020, T057.
- Pekerjaan: `qris_settings`; upload multipart admin saja lewat validasi media; checkout web dan POS memakai gambar aktif; fallback env sampai migrasi selesai; hubungi kasir bila kosong.
- Selesai: admin ganti gambar, order baru memakai gambar baru, kasir 403.
- Verifikasi: media security (MIME palsu, pixel bomb), role matrix, audit, checkout membaca gambar aktif.
- Rollback: fallback ke env; gambar lama orphan dengan retensi.

### T093. Template struk oleh admin

- Area/layer: server settings/httpapi, Android Setting dan print renderer.
- Dependensi: T059, T057.
- Pekerjaan: `receipt_template` tervalidasi; GET/PUT dengan `expected_revision` admin saja; form terstruktur dan pratinjau memakai renderer printer yang sama; 58/80 mm; logo dibatasi.
- Selesai: admin ubah template, struk berikutnya mengikuti, kasir tidak dapat mengubah.
- Verifikasi: validasi batas, konflik revision, test renderer dua lebar, cetak ECO80BT nyata.
- Rollback: template default bawaan dipakai bila baris dihapus atau tidak valid.

### T094. Notifikasi lokal pesanan masuk

- Area/layer: Android service/sync/UI.
- Dependensi: T026, T053.
- Pekerjaan: foreground service dengan channel `new_orders`; pemicu dari sync pull untuk order meja baru dan klaim bayar; dedup per order di Room; izin `POST_NOTIFICATIONS`; ketuk membuka Antrean/Verifikasi; catatan batas tanpa push saat aplikasi mati.
- Selesai: pesanan web baru memunculkan satu notifikasi di HP kasir saat aplikasi hidup.
- Verifikasi: JVM test dedup dan pemicu; HP fisik dengan pesanan web nyata; izin ditolak tidak crash.
- Rollback: service dapat dimatikan lewat Setting; sync tidak terpengaruh.

### T096. Template tiket per kelompok kerja

- Area/layer: server branding/postgres, Android Setting dan print.
- Dependensi: T093.
- Pekerjaan: migration `0014` `ticket_template` 1:1 ke group; `group.ticket_update` admin saja; `GET /staff/settings/tickets`; sync ke kasir; Room v8; form Tiket di Setting > Kelompok kerja dengan pratinjau; renderer tiket memakai judul dan footer group.
- Selesai: admin ubah judul/footer per group, tiket dapur dan bar mengikuti, kasir tidak dapat mengubah; struk pelanggan tidak berubah.
- Verifikasi: DB test role/konflik/cascade, JVM test renderer dan parser.
- Rollback: tabel additive; tanpa template tiket memakai header lama.

### T095. Pembersihan dan acceptance FR120 sampai FR124

- Area/layer: server ops, docs.
- Dependensi: T090 sampai T094.
- Pekerjaan: fallback env QRIS dipertahankan sampai produksi mengunggah gambar (hapus sesudahnya); E2E lima alur; sinkronkan docs dan graph.
- Selesai: satu jalur produksi tiap fitur; gate penuh lulus.
- Verifikasi: `make test`, `make lint`, E2E admin vs kasir.
- Rollback: kembalikan fallback env bila gambar QRIS belum diunggah di produksi.
- Status (14 Nov 2026): **Sebagian.** Acceptance server FR120..FR123 ada dan lulus (`TestM8Acceptance*`, `TestQRIS*` pada `thekujie_test`); jalur admin unggah `POST /staff/settings/qris` ada. Fallback env `QRIS_IMAGE_FILE` tetap: tabel `qris_settings` di dev 0 baris, produksi tidak diketahui. Belum: E2E admin vs kasir lewat UI, bukti Android. Opsi pensiun: `ops/DRILL-REPORT.md` bagian 5.

## 10c. Milestone M9, rombak backend ke arsitektur acuan

Status: **Disetujui Wildan, 24 November 2026** (keputusan terbuka §3.1.8 memakai rekomendasi).

Acuan: tech-spec §3.1. Strategi: satu branch `refactor/backend-clean-architecture`, semua fitur pindah. Perilaku, kontrak API, skema, dan migrasi 0001 sampai 0016 tidak berubah. Test kontrak yang ada menjadi pagar: assert tidak boleh dilemahkan.

Aturan khusus M9: tidak ada perubahan perilaku bersama refactor; satu task satu commit; gate penuh `make test` dan `make lint` hijau di akhir tiap task; migrasi yang sudah terapan tidak diedit (checksum).

### T100. Fondasi: dependensi, config, Bootstrap, migrasi

- Area/layer: `config`, `cmd/web`, `db/migrations`.
- Dependensi: keputusan terbuka tech-spec §3.1.8 dijawab.
- Pekerjaan: tambah fiber, gorm (+driver postgres), logrus, viper, validator; `viper.go`, `logrus.go`, `gorm.go`, `fiber.go`, `validator.go`, `app.go` (Bootstrap kosong), runner migrasi checksum memakai SQL di `db/migrations`; error handler Fiber ke problem+json; `Repository[T]` generik; `cmd/web/main.go` dengan graceful shutdown.
- Selesai: `cmd/web` start, `/healthz` 200, migrasi di DB kosong dan DB dev tanpa checksum mismatch.
- Verifikasi: go vet, test DB migrasi, start nyata terhadap `thekujie_dev` (salinan).
- Rollback: revert branch; `cmd/server` lama masih ada sampai T109.
- Status (24 Nov 2026): **Selesai.** Bukti: `apps/server/REPORT.md` bagian T100; `make test` dan `make lint` hijau.

### T101. Architecture check baru

- Area/layer: build/lint.
- Dependensi: T100.
- Pekerjaan: ubah `scripts/architecture_check.py` dan self-test: `entity`/`model` tidak mengimpor `usecase`/`delivery`/`repository`; `usecase` tidak mengimpor `fiber`; `delivery` tidak mengimpor `repository`/`gorm`; `repository` tidak memanggil `Begin(`; nama file bukan fase.
- Selesai: contoh pelanggaran gagal, struktur sah lulus.
- Verifikasi: `make lint`, self-test.
- Rollback: kembalikan skrip lama.
- Status (24 Nov 2026): **Selesai.** Aturan baru di `scripts/architecture_check.py` + self-test (6 test); `make lint` hijau.

### T102. Fitur access, useradmin, customersession, operationalsession

- Area/layer: entity, model, converter, repository, usecase, controller, middleware auth/CSRF/rate limit.
- Dependensi: T100.
- Pekerjaan: pindahkan ke pola acuan; middleware auth staf, idle timeout, revoke, CSRF, cookie customer tetap setara.
- Selesai: seluruh test auth, session, CSRF lama lulus di route baru.
- Verifikasi: `go test -p 1` paket terkait pada `thekujie_test`, curl login 200 dan 401.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai.** Bukti: `apps/server/REPORT.md` bagian T102.

### T103. Fitur catalog, catalogadmin, branding, media, settings

- Dependensi: T102.
- Pekerjaan: pindahkan; media filesystem ke `gateway/media`; gzip hanya `GET /customer/catalog`, SSE tidak dibuffer.
- Selesai: test katalog, branding, media, setting lulus; polling tidak memakai kunci baca (`LockSettings`).
- Verifikasi: test paket, EXPLAIN query katalog sama dengan baseline.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai.** Bukti: `apps/server/REPORT.md` bagian T103. Alerts ditunda ke T107.

### T104. Fitur order, customer order, cashsale, payment, dispatch, fulfillment

- Dependensi: T103.
- Pekerjaan: pindahkan; transaksi tunggal lintas fitur, idempotensi action id, versi optimistik.
- Selesai: test uang (konservasi payments minus refunds, closing barrier, paper number) lulus tanpa edit assert.
- Verifikasi: `go test -race -p 1`, test konkurensi satu pemenang.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai** (tahap 1 sampai 3). Bukti: `apps/server/REPORT.md` bagian T104. Test yang bergantung T105/T106 ditunda, alasannya di REPORT.

### T105. Fitur cash, cashrecap, refund, correction, quarantine, print

- Dependensi: T104.
- Pekerjaan: pindahkan dengan aturan invariant yang sama.
- Selesai: test kas, refund, koreksi, print lulus.
- Verifikasi: test paket, rekonsiliasi saldo drawer dan cafe pada data uji.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai** (tahap 1 dan 2). Bukti: `apps/server/REPORT.md` bagian T105. Sisa ke T106/T107: siklus sesi (stop/close/count-final), arsip karantina dari sync push, stats/report.

### T106. Fitur sync, outbox, query, stats, action ledger

- Dependensi: T105.
- Pekerjaan: pindahkan processed action, change log, cursor, SSE signal, keyset query; `delivery/job` untuk outbox.
- Selesai: test sync, cursor ditolak server, conflict lulus; kontrak Android tidak berubah.
- Verifikasi: test paket, `LiveServerTest` hanya di emulator, bukan HP.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai** (tahap 1 dan 2). Bukti: `apps/server/REPORT.md` bagian T106. Sisa ke T107: outbox, worker, readyz, ops/status, backups. `LiveServerTest` Android belum dijalankan (emulator saja, belum dilakukan).

### T107. Gateway ops, worker, backup, telemetry, CLI ops

- Dependensi: T106.
- Pekerjaan: pindahkan `ops` ke `gateway/*`; `cmd/worker` memakai Bootstrap; `cmd/ops` (create-admin, backup, restore) memakai GORM dan config baru; telemetry Prometheus dan alert tetap.
- Selesai: backup verify, restore faithful, drill lokal lulus.
- Verifikasi: test backup, `ops/DRILL-REPORT.md` diulang.
- Rollback: revert commit.
- Status (24 Nov 2026): **Selesai**. Bukti: `apps/server/REPORT.md` bagian T107. Restore ke DB sementara via `cmd/ops` tidak bisa di DB test (role tanpa CREATE DATABASE), diganti `TestRestoreDrill`. Rujukan `cmd/server` di `ops/ubuntu` dicatat untuk T109.

### T108. Contract test penuh dan pengukuran performa

- Dependensi: T107.
- Pekerjaan: pindahkan test integration ke `test/`; jalankan suite penuh dan soak singkat; ukur ulang jalur panas (katalog, sync pull, create order) dibanding baseline; `govulncheck`.
- Selesai: tidak ada regresi lebih dari ambang NFR; gate hijau.
- Verifikasi: `make test`, `make lint`, `go test -race -timeout 30m -p 1 ./...`, angka sebelum dan sesudah di REPORT.
- Rollback: tahan merge.

### T110. Uji beban k6 di staging (batas throughput dan latency)

- Dependensi: T108. Dikerjakan sebelum T109 (cutover).
- Pekerjaan: skrip k6 di `apps/server/loadtest/` (JS, tanpa dependensi lain). Skenario baca + tulis: katalog publik, tracking order customer, submit order customer (Idempotency-Key unik per iterasi), sync pull staf. Profil `ramping-arrival-rate` naik bertahap sampai ambang gagal (p95 > 500 ms atau error > 1 persen), lalu soak 10 menit di 70 persen beban puncak. Target dan kredensial dari env (`BASE_URL`, akun staf uji dari vault, bukan di repo). Data uji ditandai (label customer berawalan `LOADTEST`) dan dibersihkan lewat skrip setelah uji. Metrik: RPS tercapai, p50/p95/p99 per endpoint, error rate, plus CPU, memori, koneksi DB server (pg_stat_activity) saat uji.
- Selesai: laporan di REPORT dengan RPS maksimum yang lolos ambang, latency per endpoint, titik jenuh (CPU, pool DB, atau lock), dan perbandingan dengan backend lama bila bisa dijalankan di staging yang sama.
- Verifikasi: jalan di staging dengan izin Wildan, data uji bersih setelahnya, `make lint` hijau.
- Rollback: hapus folder `loadtest`.
- Status (25 Nov 2026): **Selesai**. Soak 10 menit 337 req/s, error 0%, p95 di bawah 500 ms semua endpoint. Bukti: `apps/server/REPORT.md` bagian T110.

### T109. Cutover dan pembersihan

- Dependensi: T108 dan persetujuan Wildan.
- Pekerjaan: hapus `cmd/server` dan paket lama (`httpapi`, `application`, `postgres`, `domain`, `ops`, `store`); update Makefile, `ops/`, DEPLOY, systemd, skrip dev; update graphify; README dan REPORT server.
- Selesai: satu jalur runtime, tidak ada kode mati, docs sinkron.
- Verifikasi: build `cmd/web`, `cmd/worker`, `cmd/ops`; smoke di dev; deploy staging setelah izin.
- Rollback: tag sebelum penghapusan.
- Status (24 Nov 2026): **Selesai**. Bukti: `apps/server/REPORT.md` bagian T109. Impor backup bundle dibuang (tanpa pemanggil), perbedaan lain dicatat di REPORT.

### T111. Kerapian kode backend: komentar dan format

- Dependensi: T109. Dikerjakan sebelum merge `refactor/backend-clean-architecture`.
- Latar: hasil T100 sampai T109 ditulis agen dengan banyak komentar yang mengulang kode, blok panjang tanpa baris kosong, dan struct literal dibungkus tak teratur. Wildan tidak suka gaya ini. Acuan `golang-clean-architecture` hampir tanpa komentar (sekitar 0,6 persen baris).
- Pekerjaan (tanpa mengubah perilaku, satu kelompok fitur per commit):
  1. Hapus komentar yang hanya menjelaskan apa yang sudah jelas dari nama fungsi atau kode (`// openSession locks ...`, `// lama: ...` di test, komentar "ponytail:" yang tidak menyangkut batas nyata). Tinggalkan hanya komentar alasan (kenapa, bukan apa): invarian bisnis, `Raw/Exec` wajib alasan, urutan kunci, workaround bug. Target: komentar di kode produksi di bawah 1 persen baris; test hanya komentar alasan.
  2. Rapikan struktur fungsi: baris kosong antar tahap logika (validasi, baca, hitung, tulis, kembalikan), satu baris kosong sebelum `return` akhir bila blok panjang, tidak ada blok lebih dari sekitar 25 baris tanpa jeda. Pecah fungsi yang lebih dari sekitar 60 baris menjadi fungsi bernama bila tetap jelas, jangan memecah paksa.
  3. Struct literal dan pemanggilan dengan banyak argumen ditulis satu field per baris bila lebih dari satu baris, bukan dibungkus di tengah (`order := entity.OrderView{ID: ..., \n\t\tStatus: ...}`). Gabung argumen pendek ke satu baris.
  4. Urutan tetap per berkas: import, const/var, tipe, constructor, method publik, method privat. Satu baris kosong antar deklarasi, tidak lebih.
  5. Tambah aturan ini ke `docs/development-standard.md` bagian Backend Go dan ke `shared-rules.md` agen, lalu tambah cek otomatis di `scripts/architecture_check.py` (rasio komentar per paket, blok tanpa baris kosong lebih dari 40 baris) agar tidak kambuh.
- Selesai: `gofmt -l` kosong, rasio komentar kode produksi di bawah 1 persen, tidak ada blok lebih dari 40 baris tanpa baris kosong, diff hanya komentar dan whitespace (cek: AST kedua versi sama, misal `go vet` plus `go build` plus tes penuh hijau dan `git diff -w --stat` hanya menunjukkan baris komentar dan pembungkus).
- Verifikasi: `make test`, `make lint`, `go test -race -p 1 ./test ./internal/...` jumlah PASS sama dengan sebelum, tinjau sampel tiap paket oleh Wildan.
- Rollback: revert commit T111 (hanya format dan komentar).
- Status (25 Nov 2026): **Selesai**. Bukti: `apps/server/REPORT.md` bagian T111. Komentar 5% menjadi 0,99%, AST sama, 252 PASS.

## 11. Dependency paralel

Setelah M2 kontrak terkait tersedia:

- T030 sampai T036 dapat berjalan paralel dengan T040 sampai T060.
- T020 menjadi blocker katalog web/Android.
- T021 menjadi blocker checkout dan Pesanan Saya web.
- T022 menjadi blocker POS QRIS Android.
- T023 menjadi blocker login/opening, user, riwayat, setting.
- T024 menjadi blocker Kas dan closing.
- T025 menjadi blocker printer audit.
- T026 menjadi blocker offline/sync seluruh Android.
- T070 sampai T073 dapat berjalan paralel dengan UI setelah PostgreSQL cutover stabil.

Tidak boleh memulai task turunan memakai kontrak tebakan. Contract test server menjadi bukti dependency siap.

## 12. Gerbang implementasi

Implementasi dimulai setelah Wildan menyetujui dokumen ini. Task pertama adalah T000, bukan langsung UI, karena working tree berisi perubahan Android lama yang wajib direkonsiliasi agar tidak tertimpa.

## Riwayat perubahan

- 14 November 2026: Redesign B Android (celah A, ikon satu keluarga, Antrean sederhana, urutan menu otomatis, tombol foto di preview); bukti di `apps/android/REPORT.md` bagian Redesign B.
- 14 November 2026: tambah baris Status T071 sampai T073, T081 sampai T083, T095 berdasarkan drill lokal; bukti di `ops/DRILL-REPORT.md`.
- 11 November 2026: tambah milestone M8 (T090 sampai T095) untuk FR120 sampai FR124; menunggu persetujuan Wildan.
- 6 November 2026: daftar lama diganti dengan task implementasi berdasarkan product spec, features, dan tech spec yang disetujui; task diurutkan dari arsitektur/data/security menuju kontrak, web, Android, operasi, QA, dan rollout.
- 14 November 2026: Redesign D Android (Antrean padat, keranjang, dialog+keyboard, header GONE tidak makan tinggi); bukti `apps/android/REPORT.md` bagian Redesign D.

- [x] 15 November 2026: Android V6: Catatan POS 1.3 diperbaiki (ellipsize hint), Bayar/Pembayaran ganda/Kas/Refund/Catat masalah/Grup opsi/Periksa catatan diuji ulang di 1.0 dan 1.3, kontras dihitung, keranjang 1.3 diperbaiki; bukti `apps/android/REPORT.md` bagian Redesign V6.
- [ ] Android V6 sisa: uji ulang Kategori dan Grup opsi tanpa keyboard 1.0, Catat masalah Antrean 1.0.
- 24 November 2026: tambah milestone M9 (T100 sampai T109) rombak backend ke arsitektur acuan `golang-clean-architecture`; menunggu persetujuan Wildan.
- [x] 25 Desember 2026: T120 Antrean Android disederhanakan: default kartu (kartu besar SEKARANG + grid), toggle daftar, detail jadi popup, tap notifikasi buka detail, pull to refresh di body. Spec: features F11, tech-spec 7.6. Gate: `testDebugUnitTest`, `lintDebug` hijau; bukti di HP (popup, kartu, indikator tarik). Belum diuji: Antrean saat online dengan order baru masuk, mode daftar, layar sempit.

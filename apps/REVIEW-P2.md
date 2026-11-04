# Review P2

## Temuan dan perubahan

- Kerangka PostgreSQL berisi implementasi bertanda build tag yang tidak dipakai aplikasi. Implementasi dihapus; DDL dipertahankan sebagai `apps/server/internal/store/schema.sql` dan dependensi PostgreSQL dibersihkan dari modul Go.
- Sumber data Android berupa stub lokal, sedangkan server sudah menyediakan endpoint staf. Implementasi diganti dengan `HttpURLConnection` untuk login, identitas staf, sesi berjalan, dan pengiriman aksi. Payload pembukaan sesi kini mengikuti `session.open` dan nilai rupiah dikirim sebagai bilangan bulat.
- Kunci gabungan keranjang menghapus spasi tepi catatan, sehingga catatan yang berbeda dapat tergabung. Kunci kini memakai teks catatan persis; tes menutup kasus ini.
- Server sudah menolak `session.open` kedua selama sesi aktif melalui `MemoryStore` dan memberi 403 untuk `catalog.*` serta `table.upsert` oleh kasir. Tes yang ada mencakup kedua aturan tersebut.
- Tidak ditemukan komentar kode pada berkas non-test yang ditinjau. Bentuk paling sederhana dipertahankan; tidak ditambahkan pattern karena belum ada variasi perilaku yang memerlukan abstraksi.

## Verifikasi

- `cd apps/server && go build ./... && go vet ./... && go test ./...`: lulus.
- `cd apps/web && pnpm typecheck && pnpm test && pnpm build`: lulus.
- `cd apps/android && ./gradlew testDebugUnitTest --offline`: belum dapat berjalan karena plugin `com.android.application:8.7.3` tidak tersedia di cache Gradle lokal.

## Batasan

Token Android disimpan selama proses aplikasi aktif. Saat proses aplikasi baru dimulai, staf masuk kembali. Pengujian Android perlu dijalankan di lingkungan dengan plugin Android Gradle tersedia.

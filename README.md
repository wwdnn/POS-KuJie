# The Kujie

Tahap saat ini: **penyusunan spesifikasi produk**, belum implementasi aplikasi.

Fokus pertama adalah pelanggan memesan dari meja. Reserve ditunda. Semua teks pengguna berbahasa Indonesia.

- [Product spec — usulan untuk review](docs/product-spec.md).
- [Referensi mockup terakhir](docs/references/customer-table/README.md).

Urutan dokumen menurut SOP: `docs/product-spec.md`, `docs/features.md`, `docs/tech-spec.md`, `docs/tasks.md`. Setiap dokumen perlu persetujuan sebelum lanjut. `features.md` dan `tech-spec.md` belum disusun. `tasks.md` tersedia sebagai draf perencanaan atas permintaan pemilik; belum menggantikan gerbang persetujuan dokumen pendahulu.

Arah teknis yang sudah disepakati dalam catatan proyek: modular monolith Go/PostgreSQL, web pelanggan Preact/TypeScript statis, Android kasir/admin Kotlin/Room, REST dengan SSE sebagai sinyal perubahan. Versi dan detail implementasi belum ditetapkan di folder ini.

Referensi mockup adalah sumber visual, bukan aplikasi produksi atau kontrak transaksi. Harga, timer dan status simulasi tidak boleh langsung dijadikan logika aplikasi.

## Persiapan lintas platform

- [Standar dokumentasi](docs/documentation-standard.md) — satu struktur dan istilah; perbedaan web/Android dijelaskan.
- [Roadmap dan inventaris pekerjaan keseluruhan](docs/implementation-roadmap-draft.md) — usulan fase, dependensi, hasil dan peta cakupan.
- [Acuan kasir](docs/cashier-product-brief.md) — Android kasir/admin.

Pernyataan fokus pelanggan meja di atas berlaku untuk spesifikasi tahap tersebut. Produk lengkap tetap meliputi Android dan reserve; roadmap bukan persetujuan mengubah prioritas atau mulai kode.

## Rencana lintas platform

- [Phase implementasi — usulan](docs/implementation-phases.md).
- [Task implementasi — draf](docs/tasks.md).
- [Acuan produk kasir/admin — pendamping product spec](docs/cashier-product-brief.md).

Web untuk pelanggan, Android untuk kasir/admin, server bersama sebagai sumber resmi. Prioritas pelanggan meja dan penundaan reserve tetap berlaku. Tidak ada persetujuan implementasi yang disimpulkan dari penulisan rencana ini.

# Laporan validasi fondasi Android

- Wrapper Gradle 8.10.2 tersedia dan `./gradlew --version` berhasil.
- `./gradlew help --offline --no-daemon --console=plain` dihentikan setelah 45 detik karena tidak menghasilkan keluaran sesudah pesan awal daemon. Karena itu konfigurasi proyek dan unit test belum terbukti berhasil.
- Mesin ini hanya memiliki JDK 23; Android SDK tidak ditemukan di lokasi standar dan Android Gradle Plugin 8.7.3 serta Kotlin Android plugin 2.0.21 tidak ditemukan di cache Gradle. Tidak ada SDK atau distribusi besar yang diunduh.

## Langkah validasi berikutnya

1. Pasang JDK 17 dan Android SDK Platform 35 melalui Android Studio.
2. Buka `apps/android`, atur Gradle JDK ke JDK 17, lalu jalankan sinkronisasi dengan akses ke repositori plugin.
3. Jalankan `./gradlew help`, `./gradlew :app:testDebugUnitTest`, dan `./gradlew :app:assembleDebug` dari folder ini.

## P2 — Login, status dan pembukaan sesi, data master lokal

File implementasi:

- `app/src/main/java/com/thekujie/pos/domain/SessionRules.kt`: validasi login, status sesi, izin membuka sesi, selisih kas, dan kontrak `ActionEnvelope`.
- `app/src/main/java/com/thekujie/pos/data/PosDatabase.kt`: delapan entity, DAO, dan Room database versi 2.
- `app/src/main/java/com/thekujie/pos/data/StaffRepository.kt`: kontrak remote, stub login/sesi/action, dan repository penyimpan staf serta sesi.
- `app/src/main/java/com/thekujie/pos/data/PosServices.kt`: penyedia database/repository aplikasi.
- `app/src/main/java/com/thekujie/pos/LoginActivity.kt`, `MainActivity.kt`, layout XML, dan manifest: login dan layar sesi landscape.
- `app/src/test/java/com/thekujie/pos/domain/SessionRulesTest.kt`: unit test JVM tanpa Android runtime.
- `build.gradle.kts` dan `app/build.gradle.kts`: plugin kapt dan Room 2.6.1.

Belum terverifikasi: sinkronisasi Gradle, kompilasi Kotlin/Room, unit test, build APK, dan perilaku perangkat karena Android SDK belum tersedia. Stub menerima akun demo `kasir`/`kasir`; belum terhubung ke API atau sinkronisasi master. Stub hanya menyimpan sesi dalam proses aplikasi; saldo closing terakhir belum tersedia sampai alur closing dan sinkronisasi server diimplementasikan. Database versi 2 dibuat sebagai skema baru; jika ada database versi 1 di perangkat nyata, migrasinya harus disediakan sebelum rilis.

Sesudah Android SDK Platform 35 dan JDK 17 tersedia: buka `apps/android` di Android Studio dan sync; jalankan `./gradlew :app:testDebugUnitTest :app:assembleDebug`; lalu uji login, kelima label status, kas awal Rp0, alasan selisih, dan respons pembukaan sesi bersamaan pada perangkat/emulator landscape. Uji migrasi database dengan data versi 1 bila versi tersebut pernah dipakai di perangkat.

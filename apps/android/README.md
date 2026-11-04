# The Kujie POS Android

Fondasi aplikasi kasir/admin untuk tablet Android dalam orientasi lanskap. Antarmuka awal memakai Android View dan XML.

## Persyaratan

- Android Studio dengan Android SDK Platform 35 dan Android SDK Build Tools yang sesuai.
- JDK 17 untuk Gradle dan Android Gradle Plugin.
- Akses ke Google Maven, Maven Central, dan Gradle Plugin Portal saat pertama kali mengunduh plugin.

## Menjalankan

1. Buka folder `apps/android` sebagai proyek di Android Studio.
2. Pilih JDK 17 sebagai Gradle JDK dan sinkronkan proyek.
3. Pilih perangkat tablet Android, lalu jalankan konfigurasi `app`.

Untuk terminal, dari folder ini jalankan `./gradlew :app:assembleDebug` atau `./gradlew :app:testDebugUnitTest`. Android Studio biasanya membuat `local.properties` yang menunjuk ke Android SDK; jika perlu, set `ANDROID_HOME` sendiri.

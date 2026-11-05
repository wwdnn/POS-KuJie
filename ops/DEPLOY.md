# Deployment The Kujie (T071)

Target: Mac mini / laptop toko, langsung di OS (launchd), tanpa container.

## 1. Build
```sh
cd apps/server
CGO_ENABLED=0 go build -o /usr/local/bin/thekujie-server ./cmd/server
```
Versi: `git describe --tags` dicatat di log deploy. Rollback = jalankan biner lama
(binaris disimpan per versi di `/var/lib/thekujie/versions/`).

## 2. Env layanan (LaunchDaemon)
`/Library/LaunchDaemons/com.thekujie.server.plist`:
- `STATE_FILE=/var/lib/thekujie/state.json` — persistensi file; tiap mutasi
  di-ack hanya setelah fsync (temp+rename). Restart = load otomatis.
- `BACKUP_DIR=/var/lib/thekujie/backups`
- `SHEETS_WEBHOOK_URL`, `TELEGRAM_BOT_URL`, `TELEGRAM_CHAT_ID` (opsional;
  kosong = fitur mati, transaksi tetap jalan).
- `PORT=8080` (default).

```sh
sudo launchctl load -w /Library/LaunchDaemons/com.thekujie.server.plist
```

## 3. HTTPS
Caddy reverse proxy di depan (auto-TLS Let's Encrypt, domain toko):
```
pos.thekujie.example {
  reverse_proxy 127.0.0.1:8080
}
```
Tablet/HP pakai `https://pos.…`; server LAN tetap bisa HTTP internal.

## 4. Backup 00:00 WIB (T072)
`ops/backup.sh` via launchd `com.thekujie.backup.plist` (StartCalendarInterval
00:00 Asia/Jakarta). Salinan ke Google Drive via rclone bila `RCLONE_REMOTE`
diset. Retensi 30 hari dihapus otomatis oleh server (prune BackupManager).

Restore teruji: `TestP7StateSurvivesRestart` + `TestBackupRoundTripAndFreshCursorEpoch`
(bundle v1; sinkron tablet re-bootstrap via epoch baru, CURSOR_EXPIRED).

## 5. Pemantauan eksternal (T073)
`ops/monitor.sh` tiap 5 menit via launchd; cek `/readyz` dari luar proses;
alert Telegram hanya saat transisi mati/pulih (no spam).

## Batas sumber daya
MemoryStore + file state: ok untuk 1 toko (riwayat terbatas). Bila data
menumpuk > ratusan ribu order, naik ke Postgres (schema.sql sudah disiapkan).

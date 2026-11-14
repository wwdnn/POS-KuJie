package com.thekujie.pos.alerts

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.RingtoneManager
import android.os.Build
import android.os.IBinder
import com.thekujie.pos.R
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.data.SseParser
import com.thekujie.pos.domain.AlertNotifier
import com.thekujie.pos.domain.OrderAlert
import com.thekujie.pos.domain.OrderAlertKind
import com.thekujie.pos.ui.MainActivity

/** FR121 on/off, default on. */
class AlertPrefs(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("order_alerts", Context.MODE_PRIVATE)
    var enabled: Boolean get() = prefs.getBoolean("enabled", true); set(v) { prefs.edit().putBoolean("enabled", v).apply() }
    /** Ask for POST_NOTIFICATIONS once per install; after a denial Pengaturan explains instead of nagging. */
    var asked: Boolean get() = prefs.getBoolean("asked", false); set(v) { prefs.edit().putBoolean("asked", v).apply() }
}

const val CHANNEL_ORDERS = "new_orders"
private const val CHANNEL_WATCH = "order_watch"

/** Entry points for the UI: permission after login, start/stop of the watcher. */
object OrderWatch {
    const val REQUEST_CODE = 4760
    const val EXTRA_OPEN = "open_destination"
    const val EXTRA_ORDER = "open_order_id"

    fun permissionGranted(context: Context) =
        Build.VERSION.SDK_INT < 33 || context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    /** Call once the user is signed in. Denied permission only leaves the feature off; nothing throws. */
    fun start(activity: Activity) {
        val prefs = AlertPrefs(activity)
        if (!prefs.enabled) { stop(activity); return }
        if (!permissionGranted(activity)) {
            if (!prefs.asked) { prefs.asked = true; activity.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQUEST_CODE) }
            return
        }
        runCatching { activity.startForegroundService(Intent(activity, OrderWatchService::class.java)) }
    }

    fun stop(context: Context) { runCatching { context.stopService(Intent(context, OrderWatchService::class.java)) } }

    fun ensureChannels(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        val sound = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION)
        manager.createNotificationChannel(NotificationChannel(CHANNEL_ORDERS, "Pesanan masuk", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Pesanan baru dari meja dan pembayaran yang menunggu verifikasi"
            enableVibration(true); vibrationPattern = longArrayOf(0, 300, 150, 300)
            setSound(sound, AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION).build())
        })
        manager.createNotificationChannel(NotificationChannel(CHANNEL_WATCH, "Pemantau pesanan", NotificationManager.IMPORTANCE_LOW).apply { setShowBadge(false) })
    }
}

/** Posts the local notification; false (no permission, platform error) keeps the alert pending in the ledger. */
class OrderNotifier(private val context: Context) : AlertNotifier {
    override fun show(alert: OrderAlert): Boolean {
        if (!OrderWatch.permissionGranted(context)) return false
        OrderWatch.ensureChannels(context)
        val summary = alert.count > 1
        val claim = !summary && alert.kind == OrderAlertKind.PAYMENT_CLAIM
        // Tap opens that order (payment popup, kitchen confirm dialog, or selected row); summary has no single order: Antrean only.
        val target = Intent(context, MainActivity::class.java).putExtra(OrderWatch.EXTRA_OPEN, "QUEUE").apply { if (!summary) putExtra(OrderWatch.EXTRA_ORDER, alert.orderId) }
        target.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        val id = (alert.orderId + alert.kind.key).hashCode()
        val tap = PendingIntent.getActivity(context, id, target, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val where = alert.tableName?.let { " · $it" }.orEmpty()
        val title = if (claim) "Pembayaran menunggu verifikasi" else if (!summary && alert.kind == OrderAlertKind.KITCHEN_RESERVE) "Reserve menunggu dapur" else if (summary) "Pesanan masuk" else "Pesanan baru dari meja"
        val notification = Notification.Builder(context, CHANNEL_ORDERS)
            .setSmallIcon(R.drawable.ic_receipt_text).setContentTitle(title).setContentText("${alert.code}$where")
            .setCategory(Notification.CATEGORY_MESSAGE).setAutoCancel(true).setContentIntent(tap).build()
        return runCatching { context.getSystemService(NotificationManager::class.java).notify(id, notification) }.isSuccess
    }
}

/**
 * Holds the one SSE connection (signal only) and pulls on every `changes_available`/`ready`.
 * No polling: the server pushes; reconnect backs off 2s..60s. Stops itself on sign-out (401) or when disabled.
 */
class OrderWatchService : Service() {
    @Volatile private var running = false
    private var worker: Thread? = null
    @Volatile private var connection: java.net.HttpURLConnection? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        // STICKY restart arrives with a null intent, possibly after logout, toggle off or permission loss.
        if (!PosServices.repositories(this).remote.client.hasToken || !AlertPrefs(this).enabled || !OrderWatch.permissionGranted(this)) { stopSelf(); return START_NOT_STICKY }
        OrderWatch.ensureChannels(this)
        val ongoing = Notification.Builder(this, CHANNEL_WATCH).setSmallIcon(R.drawable.ic_receipt_text)
            .setContentTitle("Memantau pesanan masuk").setOngoing(true).setCategory(Notification.CATEGORY_SERVICE).build()
        try { if (Build.VERSION.SDK_INT >= 34) startForeground(1, ongoing, android.content.pm.ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE) else startForeground(1, ongoing) } catch (e: Exception) { stopSelf(); return START_NOT_STICKY }
        if (!running) { running = true; worker = Thread(::loop, "order-watch").apply { isDaemon = true; start() } }
        return START_STICKY
    }

    private fun loop() {
        val repositories = PosServices.repositories(this)
        var delay = 2_000L
        while (running) {
            var healthy = false
            try {
                val conn = repositories.remote.client.openStream("/api/v1/staff/events", 45_000)
                if (conn == null) { if (!repositories.remote.client.hasToken) break; Thread.sleep(delay); continue }
                connection = conn
                if (!running) { conn.disconnect(); break }
                if (conn.responseCode in 200..299) {
                    healthy = true
                    val parser = SseParser { event, _ -> if (event == "ready" || event == "changes_available") runCatching { repositories.sync.pull() } }
                    conn.inputStream.bufferedReader().use { reader -> while (running) parser.line(reader.readLine() ?: break) }
                }
                conn.disconnect()
            } catch (e: InterruptedException) { break } catch (e: Exception) { /* offline: retry below */ }
            if (running) try { Thread.sleep(delay) } catch (e: InterruptedException) { break }
            delay = if (healthy) 2_000L else minOf(delay * 2, 60_000L)
        }
        stopSelf()
    }

    override fun onDestroy() {
        running = false
        connection?.disconnect(); worker?.interrupt()
        super.onDestroy()
    }
}

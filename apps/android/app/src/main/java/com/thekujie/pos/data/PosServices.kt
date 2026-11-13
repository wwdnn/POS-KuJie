package com.thekujie.pos.data

import android.content.Context
import android.bluetooth.BluetoothManager
import androidx.room.Room
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.application.PrintController
import com.thekujie.pos.data.printer.BluetoothPrinterTransportFactory
import com.thekujie.pos.data.printer.PrintJobStore
import com.thekujie.pos.data.printer.PrinterDevice
import com.thekujie.pos.data.printer.PrinterPermissions
import java.io.File
import java.util.UUID
import java.util.concurrent.Executors
import com.thekujie.pos.BuildConfig
import com.thekujie.pos.application.AuthRepository
import com.thekujie.pos.application.CashBookRepository
import com.thekujie.pos.application.CashRepository
import com.thekujie.pos.application.CatalogRepository
import com.thekujie.pos.application.FulfillmentRepository
import com.thekujie.pos.application.HistoryRepository
import com.thekujie.pos.application.OrderRepository
import com.thekujie.pos.application.PaymentRepository
import com.thekujie.pos.application.PrintRepository
import com.thekujie.pos.application.SessionRepository
import com.thekujie.pos.application.SettingsAdminRepository
import com.thekujie.pos.application.SyncRepository
import com.thekujie.pos.data.repository.AuthRepositoryImpl
import com.thekujie.pos.data.repository.CashBookRepositoryImpl
import com.thekujie.pos.data.repository.CashRepositoryImpl
import com.thekujie.pos.data.repository.CatalogRepositoryImpl
import com.thekujie.pos.data.repository.FulfillmentRepositoryImpl
import com.thekujie.pos.data.repository.HistoryRepositoryImpl
import com.thekujie.pos.data.repository.OrderRepositoryImpl
import com.thekujie.pos.data.repository.PaymentRepositoryImpl
import com.thekujie.pos.data.repository.PrintRepositoryImpl
import com.thekujie.pos.data.repository.SessionRepositoryImpl
import com.thekujie.pos.data.repository.SettingsAdminRepositoryImpl
import com.thekujie.pos.data.repository.SyncRepositoryImpl

class Repositories(val remote: StaffRemoteDataSource, database: PosDatabase, alerts: com.thekujie.pos.domain.OrderAlertPipeline? = null, templateCache: TemplateCache = object : TemplateCache { var v: String? = null; override fun get() = v; override fun put(json: String) { v = json }; override fun clear() { v = null } }) {
    private val engine = SyncEngine(remote, database, alerts)
    val auth: AuthRepository = AuthRepositoryImpl(remote, database)
    val session: SessionRepository = SessionRepositoryImpl(remote, database)
    val catalog: CatalogRepository = CatalogRepositoryImpl(remote, engine)
    val orders: OrderRepository = OrderRepositoryImpl(remote)
    val payments: PaymentRepository = PaymentRepositoryImpl(remote)
    val fulfillment: FulfillmentRepository = FulfillmentRepositoryImpl(engine, database, remote)
    val cash: CashRepository = CashRepositoryImpl(remote, engine, database)
    val cashBook: CashBookRepository = CashBookRepositoryImpl(remote, engine)
    val history: HistoryRepository = HistoryRepositoryImpl(remote, engine)
    val print: PrintRepository = PrintRepositoryImpl(database)
    val settingsAdmin: SettingsAdminRepository = SettingsAdminRepositoryImpl(remote, database, engine)
    val sync: SyncRepository = SyncRepositoryImpl(engine)
    val quarantine: com.thekujie.pos.application.QuarantineRepository = com.thekujie.pos.data.repository.QuarantineRepositoryImpl(remote, engine)
    val branding: com.thekujie.pos.application.BrandingRepository = BrandingRepositoryImpl(remote, com.thekujie.pos.data.MenuAdminRemote(remote), templateCache)
    val menuAdmin: com.thekujie.pos.application.MenuAdminRepository = com.thekujie.pos.data.repository.MenuAdminRepositoryImpl(remote)
}

/** One print pipeline per process: jobs and the single printer worker outlive Activity recreation. */
class Printing(val controller: PrintController, val device: PrinterDevice)

object PosServices {
    /** Local cash path: one serial thread, so cash actions keep order and never queue behind the network. */
    val local: java.util.concurrent.ExecutorService by lazy { Executors.newSingleThreadExecutor { r -> Thread(r, "local").apply { isDaemon = true } } }

    /** Network/sync calls: small pool so one slow request cannot stall the rest. */
    val network: java.util.concurrent.ExecutorService by lazy { Executors.newFixedThreadPool(3) { r -> Thread(r, "network").apply { isDaemon = true } } }

    @Volatile private var printing: Printing? = null

    fun printing(context: Context): Printing = printing ?: synchronized(this) {
        printing ?: run {
            val app = context.applicationContext
            val adapter = app.getSystemService(BluetoothManager::class.java)?.adapter
            val granted = { PrinterPermissions.granted(app) }
            // One daemon thread: all printer I/O and job-store writes stay serialized and off the UI thread.
            val worker = Executors.newSingleThreadExecutor { r -> Thread(r, "printer").apply { isDaemon = true } }
            val controller = PrintController(PrintJobStore(File(app.filesDir, "print-jobs.jsonl")), BluetoothPrinterTransportFactory(adapter, granted),
                IdGenerator { UUID.randomUUID().toString() }, runner = { worker.execute(it) }, images = com.thekujie.pos.data.printer.PrintImages(app)::resolve)
            Printing(controller, PrinterDevice(adapter, granted))
        }.also { printing = it }
    }

    @Volatile private var repositories: Repositories? = null

    fun repositories(context: Context): Repositories = repositories ?: synchronized(this) {
        val cache = PrefsTemplateCache(context)
        // Every sign-out path (logout, 401 on a call, 401 on the SSE stream) ends here: stop the watcher, drop the receipt template.
        val onSignedOut = { com.thekujie.pos.alerts.OrderWatch.stop(context.applicationContext); runCatching { cache.clear() }; Unit }
        repositories ?: Repositories(
            StaffRemoteDataSource(ApiClient(BuildConfig.API_BASE_URL, SecureTokenStore(context), onSignedOut)),
            Room.databaseBuilder(context.applicationContext, PosDatabase::class.java, "the-kujie-pos.db")
                .addMigrations(PosDatabase.MIGRATION_3_4, PosDatabase.MIGRATION_4_5, PosDatabase.MIGRATION_5_6, PosDatabase.MIGRATION_6_7, PosDatabase.MIGRATION_7_8).build(),
            com.thekujie.pos.domain.OrderAlertPipeline(com.thekujie.pos.alerts.OrderNotifier(context.applicationContext)) { com.thekujie.pos.alerts.AlertPrefs(context).enabled },
            cache,
        ).also { repositories = it }
    }
}

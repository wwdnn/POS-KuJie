package com.thekujie.pos.ui

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.widget.Button
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.alerts.OrderWatch
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.application.Controller
import com.thekujie.pos.application.MainController
import com.thekujie.pos.application.MainState
import com.thekujie.pos.application.PosCashController
import com.thekujie.pos.application.CashController
import com.thekujie.pos.application.HistoryController
import com.thekujie.pos.application.SettingsController
import com.thekujie.pos.application.BrandingController
import com.thekujie.pos.application.SettingsSection
import com.thekujie.pos.application.MenuController
import com.thekujie.pos.application.WorkQueueController
import com.thekujie.pos.application.PrintActions
import com.thekujie.pos.application.PrintController
import com.thekujie.pos.data.printer.PrinterPermissions
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.PrinterStatus
import java.time.LocalTime
import java.time.format.DateTimeFormatter
import com.thekujie.pos.domain.SessionStatus
import android.widget.FrameLayout
import com.thekujie.pos.application.ShellController
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.Destination
import com.thekujie.pos.domain.ShellState
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.SessionRules
import java.text.NumberFormat
import java.util.Locale
import java.util.UUID

/** One shell Activity: sidebar swaps the content panel, never stacks Activities. */
class MainActivity : Activity() {
    private val executor = PosServices.network
    private val local = PosServices.local
    private lateinit var controller: ShellController
    private lateinit var session: MainController
    private var pos: PosPanel? = null
    private var posController: PosCashController? = null
    private var queue: QueuePanel? = null
    private var queueController: WorkQueueController? = null
    private var pendingOrder: String? = null
    private var menu: MenuPanel? = null
    private var menuController: MenuController? = null
    private var cash: CashPanel? = null
    private var cashController: CashController? = null
    private var history: HistoryPanel? = null
    private var historyController: HistoryController? = null
    private var settings: SettingsPanel? = null
    private var settingsController: SettingsController? = null
    private var brandingController: BrandingController? = null
    private var printing: com.thekujie.pos.data.Printing? = null
    private var printActions: PrintActions? = null
    private var unsubscribePrint: () -> Unit = {}
    private var printSeq = 0
    private var printState = PrintController.ScreenState()
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))

    private val nav = mapOf(
        Destination.POS to R.id.nav_pos, Destination.QUEUE to R.id.nav_queue, Destination.MENU to R.id.nav_menu,
        Destination.CASH to R.id.nav_cash, Destination.HISTORY to R.id.nav_history, Destination.SETTINGS to R.id.nav_settings,
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        setTheme(R.style.Theme_Kujie)
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        // Portrait layout is only the rotate guidance: nothing to wire.
        if (findViewById<View>(R.id.shell_root) == null) return
        fullHeightRail()
        val start = savedInstanceState?.getString(KEY_DESTINATION)?.let { runCatching { Destination.valueOf(it) }.getOrNull() }
            ?: intent?.getStringExtra(OrderWatch.EXTRA_OPEN)?.let { runCatching { Destination.valueOf(it) }.getOrNull() }
        val repositories = PosServices.repositories(this)
        quarantineRepo = repositories.quarantine
        installOfflineBanner()
        // Print pipeline lives in PosServices (one per process); recoverInterrupted runs on its worker at creation.
        val services = PosServices.printing(this).also { printing = it }
        printActions = PrintActions(services.controller, services.device, repositories.orders, executor.runner(), { repositories.branding.cachedTemplate() }, { controller.state.staff?.name.orEmpty() }, { id -> repositories.settingsAdmin.cachedTicketTemplate(id) }).also { it.openBluetoothSettings = { startActivity(Intent(android.provider.Settings.ACTION_BLUETOOTH_SETTINGS)) } }
        executor.execute { runCatching { repositories.branding.receiptTemplate() } } // warm the printing template cache; offline keeps the last one
        printSeq = services.controller.state.value.outcomeSeq
        unsubscribePrint = services.controller.state.collect { next -> runOnUiThread { if (!isFinishing && !isDestroyed) onPrint(next) } }
        controller = ShellController(repositories.auth, repositories.sync, start ?: Destination.POS, executor.runner())
        nav.forEach { (destination, id) -> findViewById<View>(id).setOnClickListener { controller.select(destination) } }
        val dialogs = SessionDialogs(this, { posController?.startClosing() }, { controller.logout() }, { posController?.confirmSwitch() })
        findViewById<View>(R.id.user_button).setOnClickListener { view -> dialogs.popover(view, posController?.state, session.state.status, session.state.canOpen, ::openSession, reviewOpen) }
        findViewById<View>(R.id.sync_chip).setOnClickListener { openSync = true; settingsController?.section(SettingsSection.SYNC); controller.select(Destination.SETTINGS) }
        session = MainController(repositories.auth, repositories.session, IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        bind(controller, ::render)
        session.onState = { state -> runOnUiThread { if (!isFinishing && !isDestroyed) renderSession(state) } }
        refresh()
    }

    private var watching = false
    private var quarantineRepo: com.thekujie.pos.application.QuarantineRepository? = null
    private var quarantineController: com.thekujie.pos.application.QuarantineController? = null
    private var offlineBanner: TextView? = null

    /** FR94: thin bar above every screen while the server is unreachable. Fed by real requests (NetworkStatus), no polling. */
    private fun installOfflineBanner() {
        val root = findViewById<android.widget.LinearLayout>(R.id.shell_root)
        val column = if (root.orientation == android.widget.LinearLayout.VERTICAL) root else root.getChildAt(1) as android.widget.LinearLayout
        val ui = PosUi(this)
        val bar = ui.text("Offline. Perubahan disimpan dan dikirim saat tersambung.", 11, R.color.pos_attention_text, 800, Gravity.CENTER_VERTICAL).apply {
            background = ui.shape(R.color.pos_attention_bg); minimumHeight = ui.px(28); setPadding(ui.px(22), ui.px(5), ui.px(22), ui.px(5))
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE; visibility = if (com.thekujie.pos.data.NetworkStatus.online) View.GONE else View.VISIBLE
        }
        column.addView(bar, 0, android.widget.LinearLayout.LayoutParams(-1, -2))
        offlineBanner = bar
        com.thekujie.pos.data.NetworkStatus.onChange = { up -> runOnUiThread { bar.visibility = if (up) View.GONE else View.VISIBLE } }
        beat.run()
    }

    /** Heartbeat: one cheap GET every 5 s feeds NetworkStatus even when no panel is polling. */
    private val beat = object : Runnable {
        override fun run() {
            if (isFinishing || isDestroyed) return
            if (PosServices.repositories(this@MainActivity).remote.client.hasToken) executor.execute { runCatching { PosServices.repositories(this@MainActivity).remote.client.call("GET", "/api/v1/staff/me") { } } }
            window.decorView.postDelayed(this, 5_000)
        }
    }

    /** FR96: admin-only entry point; count comes from the server, so it only updates while online. */
    private var reviewOpen: (() -> Unit)? = null

    private fun renderReview(state: ShellState) {
        val chip = findViewById<TextView>(R.id.review_chip)
        if (state.staff?.role != StaffRole.ADMIN) { chip.visibility = View.GONE; reviewOpen = null; return }
        val repo = quarantineRepo ?: return
        val qc = quarantineController ?: com.thekujie.pos.application.QuarantineController(repo, executor.runner()).also { quarantineController = it }
        reviewOpen = { QuarantineDialog(this, qc).show() }
        val label = { s: com.thekujie.pos.application.QuarantineState -> com.thekujie.pos.domain.reviewLabel(s.items?.size) }
        // Visual 32dp chip inside the 48dp tap row: smaller than the content, still a full touch target. Amber only when something waits.
        val look = { s: com.thekujie.pos.application.QuarantineState -> chip.background = android.graphics.drawable.InsetDrawable(if ((s.items?.size ?: 0) > 0) PosUi(this).shape(R.color.pos_attention_bg, R.color.pos_amber_line, 12) else PosUi(this).shape(R.color.paper, R.color.pos_outline_line, 12), 0, PosUi(this).px(8), 0, PosUi(this).px(8)); chip.setPadding(PosUi(this).px(12), 0, PosUi(this).px(12), 0) }
        // Hidden at 0 (nothing to do); reachable anyway from the account menu ("Perlu diperiksa").
        val show = { s: com.thekujie.pos.application.QuarantineState -> chip.visibility = if ((s.items?.size ?: 0) > 0) View.VISIBLE else View.GONE }
        chip.text = label(qc.state); show(qc.state)
        look(qc.state)
        chip.contentDescription = chip.text
        qc.onState = { s -> runOnUiThread { chip.text = label(s); show(s); chip.contentDescription = chip.text; look(s) } }
        if (qc.state.items == null) qc.load()
        chip.setOnClickListener { QuarantineDialog(this, qc).show() }
    }

    /** FR121: tapping a notification while the shell is open jumps to the right panel. */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        intent.getStringExtra(OrderWatch.EXTRA_ORDER)?.let { id -> queueController?.focus(id) ?: run { pendingOrder = id } }
        if (::controller.isInitialized) intent.getStringExtra(OrderWatch.EXTRA_OPEN)?.let { runCatching { Destination.valueOf(it) }.getOrNull() }?.let(controller::select)
    }

    /** Short phones: the rail spans the full height (beside the header, not under it) so all six 48dp items fit without scrolling. */
    private fun fullHeightRail() {
        val dm = resources.displayMetrics
        if (dm.heightPixels / dm.density >= 480f) return
        val root = findViewById<android.widget.LinearLayout>(R.id.shell_root)
        val header = root.getChildAt(0)
        val content = root.getChildAt(1) as android.widget.LinearLayout
        val rail = content.getChildAt(0)
        root.removeAllViews(); content.removeView(rail)
        val right = android.widget.LinearLayout(this).apply { orientation = android.widget.LinearLayout.VERTICAL; addView(header); addView(content, android.widget.LinearLayout.LayoutParams(-1, 0, 1f)) }
        root.orientation = android.widget.LinearLayout.HORIZONTAL
        root.addView(rail, android.widget.LinearLayout.LayoutParams((72 * dm.density).toInt(), -1))
        root.addView(right, android.widget.LinearLayout.LayoutParams(0, -1, 1f))
    }

    /** Job results reach the visible panels; a new outcome message becomes one toast. */
    private fun onPrint(next: PrintController.ScreenState) {
        printState = next
        if (next.outcomeSeq != printSeq) {
            printSeq = next.outcomeSeq
            if (next.lastOutcome.isNotBlank()) PosToast.show(this, next.lastOutcome)
        }
        queue?.renderPrint(next)
        settings?.refreshPrinter()
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == MenuEditors.PICK_PHOTO && resultCode == RESULT_OK) menu?.onPhoto(data?.data)
        if (requestCode == SettingsPanel.PICK_QRIS || requestCode == SettingsPanel.PICK_LOGO) { if (resultCode == RESULT_OK) settings?.onPicked(requestCode, data?.data) }
        if (requestCode == SettingsPanel.SAVE_QR) settings?.onSaveTarget(if (resultCode == RESULT_OK) data?.data else null)
        if (requestCode == SettingsPanel.SAVE_QR_ALL) settings?.onSaveSheetTarget(if (resultCode == RESULT_OK) data?.data else null)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == PrinterPermissions.REQUEST_CODE) settings?.refreshPrinter()
        if (requestCode == OrderWatch.REQUEST_CODE) { OrderWatch.start(this); settings?.refreshPrinter(); settings?.refreshAlerts() }
    }

    /** Failed/unknown tickets still open at closing, labeled by queue number and group. */
    private fun unresolvedTickets(): List<String> = (printing?.controller?.state?.value?.jobs ?: emptyList()).let { jobs ->
        PrintJobRules.unresolved(jobs).map { j ->
            val head = j.queueNumber?.let { "ANTREAN $it" } ?: j.lines.firstOrNull { !it.contains("CETAK ULANG") }.orEmpty()
            "$head · ${com.thekujie.pos.domain.QueueRules.label(j.groupId.orEmpty())} · " + if (j.state == com.thekujie.pos.domain.PrintJobState.UNKNOWN) "cek kertas" else "gagal cetak"
        }
    }

    private fun refresh() { controller.refresh(); session.refresh() }

    // Panels are built once and only hidden: re-entering shows the last render at once, then refreshes behind it.
    private val live = HashSet<String>()
    private val rendered = HashMap<String, Any>()
    /** Renders only while shown and only when the state changed: a refresh returning the same data rebuilds nothing. */
    private fun <S : Any> bindLive(name: String, c: Controller<S>, render: (S) -> Unit, key: String = name) {
        val draw = { s: S -> if (name in live && rendered[key] != s) { rendered[key] = s; render(s) } }
        bind(c) { draw(it) }
        drawers[key] = { draw(c.state) }
    }
    private val drawers = HashMap<String, () -> Unit>()
    /** True when [name] was already built and is now shown again: paint latest state, caller refreshes data. */
    private fun reshow(name: String): Boolean {
        if (!live.add(name)) return false
        drawers.filterKeys { it == name || (name == "settings" && it == "branding") }.values.forEach { it() }
        return true
    }
    private fun hide(name: String, dismiss: (() -> Unit)?) { if (live.remove(name)) dismiss?.invoke() }

    private var lastStatus: SessionStatus? = null
    private var lastPosKey: Triple<Any?, SessionStatus, Boolean>? = null
    private var lastToast = ""
    private var openSync = false

    private fun renderSession(state: MainState) {
        val onPos = controller.state.destination == Destination.POS && controller.state.hasAccess
        findViewById<View>(R.id.pos_host).visibility = if (onPos) View.VISIBLE else View.GONE
        val onQueue = controller.state.destination == Destination.QUEUE && controller.state.hasAccess
        findViewById<View>(R.id.queue_host).visibility = if (onQueue) View.VISIBLE else View.GONE
        val onMenu = controller.state.destination == Destination.MENU && controller.state.hasAccess
        findViewById<View>(R.id.menu_host).visibility = if (onMenu) View.VISIBLE else View.GONE
        val onCash = controller.state.destination == Destination.CASH && controller.state.hasAccess
        findViewById<View>(R.id.cash_host).visibility = if (onCash) View.VISIBLE else View.GONE
        val onHistory = controller.state.destination == Destination.HISTORY && controller.state.hasAccess
        findViewById<View>(R.id.history_host).visibility = if (onHistory) View.VISIBLE else View.GONE
        val onSettings = controller.state.destination == Destination.SETTINGS && controller.state.hasAccess
        findViewById<View>(R.id.settings_host).visibility = if (onSettings) View.VISIBLE else View.GONE
        findViewById<View>(R.id.panel_scroll).visibility = if (onPos || onQueue || onMenu || onCash || onHistory || onSettings) View.GONE else View.VISIBLE
        if (onPos) startPos() else stopPos()
        if (onQueue) startQueue() else stopQueue()
        if (onMenu) startMenu() else stopMenu()
        if (onCash) startCash() else stopCash()
        if (onHistory) startHistory() else stopHistory()
        if (onSettings) startSettings() else stopSettings()
        if (onPos) pos?.let { panel ->
            panel.status = state.status
            panel.canOpen = state.canOpen
            if (lastStatus != state.status) { lastStatus = state.status; posController?.load() }
            val key = Triple(posController?.state, state.status, state.canOpen)
            if (key != lastPosKey) { lastPosKey = key; posController?.state?.let(panel::render) }
        }
        if (onPos && state.message.isNotEmpty() && state.message != lastToast) PosToast.show(this, state.message)
        lastToast = state.message
    }

    /** Cashier workspace only while the session accepts orders; its controller lives as long as the workspace. */
    private fun startPos() {
        if (pos != null) return reshow("pos").let { if (it) posController?.load() }
        live.add("pos")
        val repositories = PosServices.repositories(this)
        val posController = PosCashController(repositories.catalog, repositories.cash, repositories.session,
            IdGenerator { UUID.randomUUID().toString() }, local.runner())
        lastPosKey = null
        val panel = PosPanel(this, posController, findViewById<FrameLayout>(R.id.pos_host))
        this.posController = posController; pos = panel
        panel.qrisPreview = com.thekujie.pos.application.QrisPreviewController(repositories.branding, executor.runner())
        panel.onGoQueue = { controller.select(Destination.QUEUE) }
        panel.printActions = printActions
        panel.unresolvedTickets = ::unresolvedTickets
        panel.onSessionChanged = { session.refresh() }
        posController.onStopped = { session.refresh() }
        panel.onOpen = ::openSession
        panel.status = session.state.status; panel.canOpen = session.state.canOpen
        bindLive("pos", posController, panel::render)
        posController.load()
    }

    /** Mockup `opening`: a new opening needs the server, so offline only explains why. */
    private fun openSession() {
        if (!controller.state.online) return PosToast.show(this, "Opening memerlukan koneksi.")
        OpeningDialog(this, controller.state.staff?.name.orEmpty(), session.state.previousClosingCash) { cash, reason -> session.confirmOpening(cash.toString(), reason) }.show()
    }

    private fun startQueue() {
        if (queue != null) return reshow("queue").let { if (it) queue?.start() }
        live.add("queue")
        val repositories = PosServices.repositories(this)
        val clock = DateTimeFormatter.ofPattern("HH:mm")
        val queueController = WorkQueueController(repositories.fulfillment, repositories.orders, repositories.payments, { LocalTime.now().format(clock) }, executor.runner())
        val services = printing ?: return
        val panel = QueuePanel(this, queueController, findViewById<FrameLayout>(R.id.queue_host), services.controller, printActions ?: return, { controller.state.staff?.name.orEmpty() }, { id, name -> ImageSizing.photoUrl(posController?.state?.catalog?.items.orEmpty(), id, name) })
        panel.renderPrint(printState)
        this.queueController = queueController; queue = panel
        (pendingOrder ?: intent?.getStringExtra(OrderWatch.EXTRA_ORDER))?.let { pendingOrder = null; queueController.focus(it) }
        bindLive("queue", queueController, panel::render)
        panel.start()
    }

    private fun startMenu() {
        if (menu != null) return reshow("menu").let { if (it) menu?.start() }
        live.add("menu")
        val repositories = PosServices.repositories(this)
        val admin = controller.state.staff?.role == StaffRole.ADMIN
        val menuController = MenuController(repositories.catalog, repositories.sync, admin, executor.runner(), repositories.menuAdmin)
        val panel = MenuPanel(this, menuController, findViewById<FrameLayout>(R.id.menu_host))
        this.menuController = menuController; menu = panel
        bindLive("menu", menuController, panel::render)
        panel.start()
    }

    private fun startCash() {
        if (cash != null) return reshow("cash").let { if (it) cash?.start() }
        live.add("cash")
        val repositories = PosServices.repositories(this)
        val cashController = CashController(repositories.cashBook, repositories.session, repositories.sync, executor.runner())
        val panel = CashPanel(this, cashController, findViewById<FrameLayout>(R.id.cash_host),
            { controller.state.staff?.let { it.name to getString(roleLabel(it.role)) } ?: ("" to "") }, { controller.state.staff?.role == StaffRole.ADMIN })
        this.cashController = cashController; cash = panel
        bindLive("cash", cashController, panel::render)
        panel.start()
    }

    private fun startHistory() {
        if (history != null) return reshow("history").let { if (it) history?.start() }
        live.add("history")
        val historyController = HistoryController(PosServices.repositories(this).history, executor.runner())
        val panel = HistoryPanel(this, historyController, findViewById<FrameLayout>(R.id.history_host), printActions ?: return, { printState.jobs }, { controller.state.staff?.role == StaffRole.ADMIN }, { id -> ImageSizing.photoUrl(posController?.state?.catalog?.items.orEmpty(), id) })
        this.historyController = historyController; history = panel
        bindLive("history", historyController, panel::render)
        panel.start()
    }

    private fun startSettings() {
        if (settings != null) return reshow("settings").let { if (it) { openSync = false; settings?.start() } }
        live.add("settings")
        val repositories = PosServices.repositories(this)
        val settingsController = SettingsController(repositories.catalog, repositories.sync, repositories.settingsAdmin, controller.state.staff?.role == StaffRole.ADMIN, executor.runner())
        val services = printing ?: return
        val hooks = PrinterHooks(
            snapshot = services.device::snapshot,
            requestPermission = { if (PrinterPermissions.required(this).isNotEmpty()) requestPermissions(PrinterPermissions.required(this), PrinterPermissions.REQUEST_CODE) },
            testPrint = { printActions?.testPrint() },
            openBluetoothSettings = { startActivity(Intent(android.provider.Settings.ACTION_BLUETOOTH_SETTINGS)) },
            lastOutcome = { printState.lastOutcome },
            busy = { printState.busy },
            printTableQr = { name, url -> printActions?.tableQr(name, url) },
        )
        val brandingController = BrandingController(repositories.branding, controller.state.staff?.role == StaffRole.ADMIN, executor.runner())
        val panel = SettingsPanel(this, settingsController, findViewById<FrameLayout>(R.id.settings_host), hooks, brandingController)
        this.brandingController = brandingController
        this.settingsController = settingsController; settings = panel
        settingsController.online(controller.state.online)
        if (openSync) { openSync = false; settingsController.section(SettingsSection.SYNC) }
        bindLive("settings", settingsController, panel::render)
        bindLive("settings", brandingController, panel::renderBranding, "branding")
        panel.start()
    }

    private fun stopSettings() {
        hide("settings") { settings?.dismiss() }
    }

    private fun stopHistory() {
        hide("history") { history?.stop() }
    }

    private fun stopCash() {
        hide("cash") { cash?.stop() }
    }

    private fun stopMenu() {
        hide("menu") { menu?.dismiss() }
    }

    private fun stopQueue() {
        hide("queue") { queue?.dismiss() }
    }

    private fun stopPos() {
        hide("pos") { pos?.dismiss() }
    }

    override fun onResume() {
        super.onResume()
        if (::controller.isInitialized) refresh()
        printing?.controller?.refresh()
        settings?.refreshPrinter() // user may have paired / enabled Bluetooth while away
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::controller.isInitialized) outState.putString(KEY_DESTINATION, controller.state.destination.name)
    }

    private fun render(state: ShellState) {
        if (state.signedOut) { OrderWatch.stop(this); startActivity(Intent(this, LoginActivity::class.java)); finish(); return }
        nav.forEach { (destination, id) -> findViewById<View>(id).isSelected = destination == state.destination }
        renderChip(state)
        renderReview(state)
        if (state.staff != null && !watching) { watching = true; OrderWatch.start(this) } // FR121: permission prompt + watcher only once signed in
        findViewById<TextView>(R.id.user_avatar).text = state.staff?.name?.take(1)?.uppercase().orEmpty()
        findViewById<TextView>(R.id.user_name).text = state.staff?.name.orEmpty()
        findViewById<TextView>(R.id.user_role).text = state.staff?.let { getString(roleLabel(it.role)) }.orEmpty()
        val title = findViewById<TextView>(R.id.panel_title)
        val body = findViewById<TextView>(R.id.panel_body)
        val action = findViewById<Button>(R.id.panel_action)
        title.setText(titleOf(state.destination))
        action.visibility = View.GONE
        val action2 = findViewById<Button>(R.id.panel_action2)
        action2.visibility = View.GONE
        renderSession(session.state)
        if (!state.hasAccess) { body.setText(R.string.no_access); return }
        when (state.destination) {
            Destination.POS -> body.setText(R.string.pos_body)
            Destination.QUEUE -> Unit
            else -> body.setText(R.string.soon)
        }
    }

    /** FR94/FR96: offline or unsent data is always visible in the header; tap opens Pengaturan > Sinkronisasi. */
    private fun renderChip(state: ShellState) {
        val chip = findViewById<TextView>(R.id.sync_chip)
        val text = when {
            !state.online && state.pendingSync > 0 -> "Sedang offline · ${state.pendingSync} tersimpan"
            !state.online -> "Sedang offline"
            state.pendingSync > 0 -> "${state.pendingSync} data siap dikirim"
            else -> ""
        }
        chip.text = text
        chip.contentDescription = text
        chip.visibility = if (text.isEmpty()) View.GONE else View.VISIBLE
        settingsController?.online(state.online)
    }

    private fun showAction(button: Button, label: Int, target: Class<*>) {
        button.setText(label)
        button.visibility = View.VISIBLE
        button.setOnClickListener { startActivity(Intent(this, target)) }
    }

    private fun titleOf(destination: Destination) = when (destination) {
        Destination.POS -> R.string.nav_pos
        Destination.QUEUE -> R.string.nav_queue
        Destination.MENU -> R.string.nav_menu
        Destination.CASH -> R.string.nav_cash
        Destination.HISTORY -> R.string.nav_history
        Destination.SETTINGS -> R.string.nav_settings
    }

    private fun roleLabel(role: StaffRole) = when (role) {
        StaffRole.ADMIN -> R.string.role_admin
        StaffRole.KASIR -> R.string.role_cashier
        StaffRole.LAINNYA -> R.string.role_other
    }

    override fun onDestroy() {
        window.decorView.removeCallbacks(beat)
        com.thekujie.pos.data.NetworkStatus.onChange = {}
        unsubscribePrint()
        stopPos(); stopQueue(); stopMenu(); stopCash(); stopHistory(); stopSettings()
        super.onDestroy()
    }

    private companion object { const val KEY_DESTINATION = "destination" }
}

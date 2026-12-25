package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.LayerDrawable
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import com.thekujie.pos.R
import com.thekujie.pos.application.PrintActions
import com.thekujie.pos.application.PrintController
import com.thekujie.pos.application.PrintStatus
import com.thekujie.pos.application.QueueState
import com.thekujie.pos.domain.Handover
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.TicketAction
import com.thekujie.pos.application.WorkQueueController
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QueueEntry
import com.thekujie.pos.domain.QueueGroup
import com.thekujie.pos.domain.QueueRules
import android.view.ViewGroup
import android.content.Context
import android.view.MotionEvent
import android.view.ViewConfiguration
import android.widget.TextView

/**
 * Antrean page: header (title, count, shortcut chips, card/list toggle) over ONE scrolling body that refreshes on pull-down.
 * Card view (default): the first order is the big "Sekarang" card, the rest a grid. List view: one row per order.
 * Incoming payment checks are cards/rows in the same body; tapping any order opens its detail as a popup.
 * Pure renderer: every tap goes to [controller]; progress is whatever the server last said.
 */
class QueuePanel(
    private val activity: Activity,
    private val controller: WorkQueueController,
    private val host: FrameLayout,
    private val print: PrintController,
    private val actions: PrintActions,
    private val staffName: () -> String,
    private val photoOf: (String, String) -> String = { _, _ -> "" },
) {
    private val ui = PosUi(activity)
    private val handler = Handler(Looper.getMainLooper())
    private val prefs = activity.getSharedPreferences("queue_ui", Activity.MODE_PRIVATE)
    private var built = false
    private var handoffDialog: Dialog? = null
    private var finishDialog: Dialog? = null
    private var problemDialog: Dialog? = null
    private var manualDialog: Dialog? = null
    private var detailDialog: Dialog? = null
    private var groupsHost = FrameLayout(activity)
    private var footHost = FrameLayout(activity)
    private var detailKey: Any? = null
    private var printState = PrintController.ScreenState()
    private var problemError: android.widget.TextView? = null
    private var lastMessage = ""
    private var widthDp = 0f
    private var side = 22

    private val poll = object : Runnable {
        override fun run() { controller.refresh(); handler.postDelayed(this, POLL_MS) }
    }

    fun start() { handler.removeCallbacks(poll); poll.run() }
    fun dismiss() { handler.removeCallbacks(poll); detailDialog?.dismiss(); detailDialog = null; manualDialog?.dismiss(); manualDialog = null; handoffDialog?.dismiss(); finishDialog?.dismiss(); problemDialog?.dismiss(); verifyDialog?.dismiss(); missingDialog?.dismiss(); closedDialog?.dismiss(); lateDialog?.dismiss(); reserveDialog?.dismiss(); reserveRowsDlg?.dismiss(); checkRowsDlg?.dismiss() }

    private var last = QueueState()
    private val headHost = FrameLayout(activity)
    private val bodyHost = FrameLayout(activity)
    private val keys = arrayOfNulls<Any>(2)
    private var verifyShown: QrisOrder? = null
    private var missingShown: QrisOrder? = null
    private var reserveShown: QrisOrder? = null
    private var verifyDialog: Dialog? = null
    private var missingDialog: Dialog? = null
    private var reserveDialog: Dialog? = null
    private var reserveRowsDlg: Dialog? = null
    private var checkRowsDlg: Dialog? = null
    private var formError: android.widget.TextView? = null

    /** Print jobs changed (a job finished, was recorded manual): only the detail popup follows the job. */
    fun renderPrint(next: PrintController.ScreenState) {
        if (next.jobs == printState.jobs && next.busy == printState.busy) return
        printState = next
        if (built) render(last)
    }

    private fun build() {
        built = true
        val dm = activity.resources.displayMetrics
        widthDp = dm.widthPixels / dm.density
        side = if (widthDp <= 900f) 15 else 22
        controller.setList(prefs.getBoolean(PREF_LIST, false))
        val pull = TextView(activity).apply {
            gravity = Gravity.CENTER; textSize = ui.sp(12); typeface = ui.font(700); setTextColor(ui.color(R.color.muted)); visibility = View.GONE
            layoutParams = LinearLayout.LayoutParams(-1, 0)
        }
        val scroll = PullScroll(activity, pull, ui.px(56)) { controller.refresh(true) }.apply {
            isVerticalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER; isFillViewport = true
            addView(bodyHost, FrameLayout.LayoutParams(-1, -2))
        }
        host.removeAllViews()
        host.addView(ui.column(headHost, pull, scroll.also { it.layoutParams = ui.lp(-1, 0, weight = 1f) }), FrameLayout.LayoutParams(-1, -1))
    }

    /** Each part is rebuilt only when its own inputs changed; a poll with the same data redraws nothing. */
    fun render(state: QueueState) {
        if (!built) build()
        last = state
        val headKey = listOf(state.entries.size, state.incoming.size, state.reserves.size, state.lateCount, state.list)
        // ponytail: rebuilds the whole body on any change; fine for tens of orders per session, add per-card diffing beyond ~100.
        val bodyKey = listOf(state.entries, state.incoming, state.created, state.minute, state.list, state.loaded, state.total, state.shown)
        if (keys[0] != headKey) { keys[0] = headKey; headHost.removeAllViews(); headHost.addView(head(state)) }
        if (keys[1] != bodyKey) { keys[1] = bodyKey; bodyHost.removeAllViews(); bodyHost.addView(body(state)) }
        dialogs(state)
        if (state.message.isNotEmpty() && state.message != lastMessage) { PosToast.show(activity, state.message); controller.clearMessage() }
        lastMessage = state.message
    }

    // ---------- header + body

    private fun head(state: QueueState): View {
        // Count 0 = dim (muted text, hairline, no fill); count > 0 = loud (soft fill, leaf stroke, ink text). 48dp tap area around a 22dp look.
        fun chip(label: String, desc: String, count: Int?, click: () -> Unit): View = ui.tall(ui.text(label, 11, if (QueueRules.dim(count)) R.color.muted else R.color.kq_sel_ident, if (QueueRules.dim(count)) 600 else 900, Gravity.CENTER).apply {
            background = if (QueueRules.dim(count)) ui.shape(R.color.kq_dock_bg, R.color.kq_dock_line, 12) else ui.shape(R.color.soft, R.color.leaf, 12, 1.5f); setPadding(ui.px(10), 0, ui.px(10), 0)
            contentDescription = desc; setOnClickListener { click() }; layoutParams = ui.lp(-2, ui.px(22))
        }, minWidth = 0).also { it.layoutParams = ui.lp(-2, ui.px(48), start = 6) }
        val toggle = ui.row(ui.icon(if (state.list) R.drawable.ic_layout_grid else R.drawable.ic_list_ordered, R.color.leaf, 21), gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.kq_icon_btn_bg, R.color.kq_icon_btn_line, 12); isClickable = true; isFocusable = true
            contentDescription = if (state.list) "Tampilan kartu" else "Tampilan daftar"
            setOnClickListener { val on = !last.list; prefs.edit().putBoolean(PREF_LIST, on).apply(); controller.setList(on) }
            layoutParams = ui.lp(ui.px(48), ui.px(48), start = 8)
        }
        val late = if (widthDp < 700f) "Terlambat" else "Pembayaran terlambat"
        return ui.row(ui.text("Antrean", 21, R.color.ink, 900, lh = 1.2f), ui.text("${maxOf(state.total, state.entries.size)} berjalan", 12, R.color.muted, 700).also { it.layoutParams = ui.lp(-2, -2, start = 10) }, ui.spacer(),
            chip("Perlu dicek (${state.incoming.size})", "Daftar pesanan yang perlu dicek pembayarannya, ${state.incoming.size} pesanan", state.incoming.size) { controller.openCheckRows() },
            chip("Reserve (${state.reserves.size})", "Daftar reserve, ${state.reserves.size} pesanan", state.reserves.size) { controller.openReserveRows() },
            chip(late + (state.lateCount?.let { " ($it)" } ?: ""), "Pesanan kedaluwarsa atau batal: terima pembayaran terlambat", state.lateCount) { controller.openClosedList() },
            toggle).apply { setPadding(ui.px(side), ui.px(8), ui.px(side), ui.px(4)) }
    }

    private fun body(state: QueueState): View {
        val col = ui.column().apply { setPadding(ui.px(side), ui.px(4), ui.px(side), ui.px(16)) }
        if (!state.loaded && state.entries.isEmpty()) return col.also { it.addView(ui.skeleton(4, 96)) }
        if (state.entries.isEmpty() && state.incoming.isEmpty()) return col.also { it.addView(empty(R.drawable.ic_check_circle, "Antrean kosong", "Pesanan siap dikerjakan akan tampil di sini. Tarik ke bawah untuk menyegarkan.", leaf = true), ui.lp(-1, ui.px(220))) }
        if (state.list) {
            state.incoming.forEach { o -> col.addView(directRow(o).apply { background = ui.shape(R.color.paper, R.color.kq_row_line, 15); setPadding(ui.px(12), 0, ui.px(10), 0) }, ui.lp(-1, ui.px(52), top = 8)) }
            state.entries.forEachIndexed { i, e -> col.addView(row(i, e, state), ui.lp(-1, -2, top = 8)) }
            moreButton(state)?.let { col.addView(it, ui.lp(-1, ui.px(48), top = 12)) }
            return col
        }
        // The biggest card is what needs staff first: a payment to check, else the oldest order to make.
        val hero = state.incoming.firstOrNull()?.let { incomingCard(it, big = true) } ?: state.entries.firstOrNull()?.let { entryCard(it, state, big = true) }
        hero?.let { col.addView(it, ui.lp(-1, -2)) }
        val cards = state.incoming.drop(1).map { incomingCard(it, big = false) } + state.entries.drop(if (state.incoming.isEmpty()) 1 else 0).map { entryCard(it, state, big = false) }
        if (cards.isNotEmpty()) col.addView(grid(cards, (widthDp / 280f).toInt().coerceIn(1, 4)), ui.lp(-1, -2, top = 12))
        moreButton(state)?.let { col.addView(it, ui.lp(-1, ui.px(48), top = 12)) }
        return col
    }

    private fun moreButton(state: QueueState): View? = (state.total - state.shown).takeIf { it > 0 }?.let { outline("Muat lebih banyak ($it lagi)") { controller.more() } }

    private fun grid(cards: List<View>, cols: Int): View = ui.column().also { g ->
        cards.chunked(cols).forEachIndexed { r, chunk ->
            val line = ui.row(gravity = Gravity.TOP)
            repeat(cols) { i -> line.addView(chunk.getOrNull(i) ?: View(activity), ui.lp(0, -1, start = if (i == 0) 0 else 12, weight = 1f)) }
            g.addView(line, ui.lp(-1, -2, top = if (r == 0) 0 else 12))
        }
    }

    private fun one(t: String, sp: Int, c: Int, w: Int) = ui.text(t, sp, c, w, lh = 1.2f).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END }

    /** One queued order. Big = the order to make now; only its button is filled, so exactly one primary action sits on the page. */
    private fun entryCard(entry: QueueEntry, state: QueueState, big: Boolean): View {
        val lines = entry.groups.flatMap { it.items }
        val first = lines.firstOrNull()
        val tile = if (big) 52 else 40
        val thumb = first?.let { ui.photoTile(photoOf(it.menuId, it.name), it.name, tile, tile, 12).also { v -> v.layoutParams = ui.lp(ui.px(tile), ui.px(tile)) } }
        val wait = QueueRules.waitLabel(QueueRules.waitMinutes(state.created[entry.order.id], state.minute * 60_000))
        val ident = ui.column(*listOfNotNull(if (big) one("SEKARANG", 10, R.color.leaf, 900) else null, one(entry.code, if (big) 28 else 20, R.color.ink, 900).apply { letterSpacing = -0.03f }, one(entry.place, 12, R.color.muted, 700)).toTypedArray())
        val head = ui.row(*listOfNotNull(thumb, ident.also { it.layoutParams = ui.lp(0, -2, start = if (thumb == null) 0 else 10, weight = 1f) },
            if (wait.isEmpty()) null else one(wait, 13, R.color.ink, 900).apply { contentDescription = "Menunggu $wait" }.also { it.layoutParams = ui.lp(-2, -2, start = 8) }).toTypedArray())
        val shown = lines.take(if (big) 5 else 3)
        val items = ui.column(*(shown.map { one("${it.quantity}× ${it.name}", 12, R.color.ink, 500).also { v -> v.layoutParams = ui.lp(-1, -2, top = 4) } } +
            listOfNotNull(if (lines.size > shown.size) one("+${lines.size - shown.size} lagi", 11, R.color.muted, 700).also { it.layoutParams = ui.lp(-1, -2, top = 4) } else null)).toTypedArray())
        // Chip only for the exception (ready to hand over); the default "making" state is silence.
        val foot = ui.row(one(entry.summary, 11, R.color.muted, 700).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            *listOfNotNull(if (entry.ready) pill(entry.statusLabel, R.color.kq_ready_pill_bg, R.color.kq_ready_pill_text, null).also { it.layoutParams = ui.lp(-2, -2, start = 6) } else null).toTypedArray())
        val open = { controller.select(entry.order.id) }
        val btn = (if (big) ui.button("Detail", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { open() }
            else ui.button("Detail", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { open() })
            .apply { minimumHeight = ui.px(48); contentDescription = "Detail antrean ${entry.code}, ${entry.place}" }
        return ui.column(head, items.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, foot.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, btn.also { it.layoutParams = ui.lp(-1, -2, top = 12) }).apply {
            background = if (big) ui.shape(R.color.paper, R.color.leaf, 18, 2) else ui.shape(R.color.paper, R.color.kq_row_line, 18, 1.5f); setPadding(ui.px(14), ui.px(14), ui.px(14), ui.px(14))
            isClickable = true; isFocusable = true; setOnClickListener { open() }
            contentDescription = "Antrean ${entry.code}, ${entry.place}, ${entry.statusLabel}" + (if (wait.isEmpty()) "" else ", menunggu $wait")
        }
    }

    /** A new order waiting for its payment check: same card grid, the amber chip says what is missing. */
    private fun incomingCard(order: QrisOrder, big: Boolean = false): View {
        val wait = waitOf(order)
        val head = ui.row(ui.column(*listOfNotNull(if (big) one("PERLU DIPERIKSA", 10, R.color.pos_attention_text, 900) else null, one(order.displayName, if (big) 28 else 20, R.color.ink, 900), one(order.code, 11, R.color.muted, 600)).toTypedArray()).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            *listOfNotNull(if (wait.isEmpty()) null else one(wait, 13, R.color.ink, 900).also { it.layoutParams = ui.lp(-2, -2, start = 8) }).toTypedArray())
        val items = ui.text(summary(order), 12, R.color.ink, 500, lh = 1.2f).apply { maxLines = 3; ellipsize = android.text.TextUtils.TruncateAt.END }
        val foot = ui.row(pill(directStatus(order), R.color.pos_attention_bg, R.color.pos_attention_text, null), ui.spacer(),
            one(ui.rupiah(order.remainingDueRp.takeIf { it > 0 } ?: order.totalDueRp), 13, R.color.ink, 900))
        val open = { controller.openVerify(order) }
        val btn = (if (big) ui.button("Periksa", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { open() }
            else ui.button("Periksa", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { open() })
            .apply { minimumHeight = ui.px(48); contentDescription = "Periksa ${order.displayName} ${order.code}, ${directStatus(order)}" }
        return ui.column(head, items.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, foot.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, btn.also { it.layoutParams = ui.lp(-1, -2, top = 12) }).apply {
            background = ui.shape(R.color.paper, R.color.pos_amber_line, 18, if (big) 2f else 1.5f); setPadding(ui.px(14), ui.px(14), ui.px(14), ui.px(14))
            isClickable = true; isFocusable = true; setOnClickListener { open() }
        }
    }

    /** List view row: one line per order, tap opens the same detail popup. */
    private fun row(index: Int, entry: QueueEntry, state: QueueState): View {
        val rank = ui.text((index + 1).toString(), 11, R.color.muted, 800, Gravity.CENTER)
        val first = entry.groups.flatMap { it.items }.firstOrNull()
        val thumb = if (first == null) null else ui.photoTile(photoOf(first.menuId, first.name), first.name, 34, 34, 10).also { it.layoutParams = ui.lp(ui.px(34), ui.px(34), start = 10) }
        val items = QueueRules.itemSummary(entry.groups.flatMap { g -> g.items.map { it.quantity to it.name } })
        val identity = ui.column(
            ui.row(*listOfNotNull(one(entry.code, 17, R.color.ink, 900).apply { letterSpacing = -0.03f },
                one(entry.place, 11, R.color.muted, 700).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) },
                QueueRules.moreLabel(entry.groups.sumOf { it.items.size }).takeIf { it.isNotEmpty() }?.let { m -> one(m, 11, R.color.ink, 900).also { it.layoutParams = ui.lp(-2, -2, start = 6) } }).toTypedArray()),
            one(items, 11, R.color.ink, 500).also { it.layoutParams = ui.lp(-1, -2) })
        // Chip only for the exception (ready to hand over). Waiting time is the loud part.
        val chip = if (entry.ready) pill(entry.statusLabel, R.color.kq_ready_pill_bg, R.color.kq_ready_pill_text, null) else null
        val wait = QueueRules.waitLabel(QueueRules.waitMinutes(state.created[entry.order.id], state.minute * 60_000))
        val status = ui.column(*listOfNotNull(chip?.also { it.layoutParams = LinearLayout.LayoutParams(-2, -2).apply { gravity = Gravity.END } },
            if (wait.isEmpty()) null else one(wait, 13, R.color.ink, 900).apply { gravity = Gravity.END; contentDescription = "Menunggu $wait" }.also { it.layoutParams = ui.lp(-1, -2, top = if (chip == null) 0 else 3) }).toTypedArray())
        val chevron = ui.icon(R.drawable.ic_chevron_right, R.color.kq_chev, 17).apply { layoutParams = ui.lp(ui.px(13), ui.px(17), start = 10) }
        return ui.row(*listOfNotNull(rank.also { it.layoutParams = ui.lp(ui.px(18), ui.px(29)) }, thumb,
            identity.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, status.also { it.layoutParams = ui.lp(-2, -2, start = 10) }, chevron).toTypedArray()).apply {
            minimumHeight = ui.px(52); setPadding(ui.px(12), ui.px(2), ui.px(10), ui.px(2)); background = ui.shape(R.color.paper, R.color.kq_row_line, 15)
            isClickable = true; isFocusable = true; setOnClickListener { controller.select(entry.order.id) }
            contentDescription = "Antrean ${entry.code}, ${entry.place}, ${entry.statusLabel}" + (if (wait.isEmpty()) "" else ", menunggu $wait")
        }
    }

    // ---------- detail popup

    private fun detailDialog(state: QueueState): Dialog {
        val entry = state.current ?: error("no current order")
        groupsHost = FrameLayout(activity); footHost = FrameLayout(activity); detailKey = null
        val place = ui.text(entry.place, 12, R.color.ink, 700, Gravity.CENTER).apply { background = ui.shape(R.color.soft, radius = 8); setPadding(ui.px(8), ui.px(6), ui.px(8), ui.px(6)) }
        val title = ui.row(ui.text(entry.code, 22, R.color.ink, 900, lh = 1.12f).apply { letterSpacing = -0.022f }, place.also { it.layoutParams = ui.lp(-2, -2, start = 8) })
        val card = ui.card(ui.modalHeader(title) { controller.closeDetail() }, groupsHost.also { it.layoutParams = ui.lp(-1, -2, top = 8) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(card, 640, pinned = footHost).apply { setOnCancelListener { controller.closeDetail() } }
    }

    /** The popup follows the order: groups and footer are refilled in place when the order or its print jobs change. */
    private fun fillDetail(state: QueueState) {
        val entry = state.current ?: return
        val key = listOf(entry, printState.jobs, printState.busy)
        if (key == detailKey) return
        detailKey = key
        groupsHost.removeAllViews(); groupsHost.addView(ui.column().also { g -> entry.groups.forEach { g.addView(group(entry, it), ui.lp(-1, -2, top = 4).apply { bottomMargin = ui.px(4) }) } }, FrameLayout.LayoutParams(-1, -2))
        footHost.removeAllViews(); footHost.addView(detailFooter(entry), FrameLayout.LayoutParams(-1, -2))
    }

    private fun detailFooter(entry: QueueEntry): View {
        // Light secondary: small text link-button (no outline), the 48dp hit area stays.
        val problem = ui.text("Catat masalah", 11, R.color.muted, 700, Gravity.CENTER).apply {
            paintFlags = paintFlags or android.graphics.Paint.UNDERLINE_TEXT_FLAG; setPadding(ui.px(10), 0, ui.px(10), 0); minimumHeight = ui.px(48)
            isClickable = true; isFocusable = true; contentDescription = "Catat masalah pesanan ${entry.code}"; setOnClickListener { controller.openProblem() }
        }
        val receiptAction = PrintJobRules.ticketAction(printState.jobs, entry.order.id, null)
        val blockedNotice = PrintStatus.blocked(actions.printer())
        val receiptBtn = PrintStatus.button(if (receiptAction == TicketAction.REPRINT) "CETAK ULANG struk" else "Cetak struk", blockedNotice, receiptAction == TicketAction.BUSY)
        // Printer not ready: the banner carries the message and the "Pasangkan" link; the receipt button stays a plain, disabled secondary.
        val canPrint = receiptBtn.enabled && !receiptBtn.pair
        val receipt = ui.button(if (receiptBtn.pair) "Cetak struk" else receiptBtn.label, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 12, padH = 14, padV = 10) {
            if (canPrint) actions.receipt(entry.order.id, entry.order.code, "")
        }.apply { minimumHeight = ui.px(48); contentDescription = "Cetak struk pelanggan ${entry.code}"; isEnabled = canPrint; alpha = if (canPrint) 1f else .6f }
        val banner: View? = blockedNotice?.let { n ->
            val short1 = n.text.substringBefore(". ").trimEnd('.')
            ui.row(ui.icon(R.drawable.ic_alert, R.color.pos_attention_text, 16),
                ui.text(short1, 11, R.color.pos_attention_text, 700, lh = 1.2f).apply { maxLines = 2; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(0, -2, start = 6, weight = 1f) },
                *(if (!n.bluetoothFix) emptyArray() else arrayOf(ui.tall(ui.button(if (n.text.startsWith("Bluetooth mati")) "Nyalakan" else "Pasangkan", 11, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 10, padH = 12, padV = 0) { actions.openBluetoothSettings() }
                    .apply { contentDescription = "Buka pengaturan Bluetooth untuk printer"; layoutParams = ui.lp(-2, ui.px(34)) }, minWidth = 48).also { it.layoutParams = ui.lp(-2, ui.px(48), start = 6) }))).apply { background = ui.shape(R.color.pos_attention_bg, radius = 10); setPadding(ui.px(10), ui.px(2), ui.px(6), ui.px(2)); gravity = Gravity.CENTER_VERTICAL }
        }
        return ui.row(problem, *(if (banner != null) arrayOf(banner.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }) else arrayOf(ui.spacer(), receipt.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }))).apply {
            background = ui.shape(R.color.paper); setPadding(ui.px(24), ui.px(4), ui.px(24), ui.px(12))
        }
    }


    private fun group(entry: QueueEntry, g: QueueGroup): View {
        val handoff = g.done && !g.delivered
        val name = g.name
        val head = ui.row(
            ui.icon(if (g.progress.groupId == "bar") R.drawable.ic_coffee else R.drawable.ic_cooking_pot, R.color.kq_group_icon, 17),
            ui.text(name, 13, R.color.ink, 900).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, ui.spacer(),
            when { g.delivered -> pill("Diantar", R.color.kq_deliv_pill_bg, R.color.kq_deliv_text, R.drawable.ic_check_check)
                g.done -> pill("Siap", R.color.kq_ready_pill_bg, R.color.kq_ready_pill_text, R.drawable.ic_hand_platter)
                // Main action of a group, in its header (on screen without scrolling): labelled, strongest button here.
                else -> ui.row(ui.icon(R.drawable.ic_check_circle, R.color.paper, 19), ui.text(if (g.progress.totalQty > 1) "Selesai semua" else "Selesai dibuat", 12, R.color.paper, 900).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
                    background = ui.shape(R.color.leaf, radius = 13); setPadding(ui.px(12), 0, ui.px(14), 0); isClickable = true; isFocusable = true
                    contentDescription = "Semua ${name.lowercase()} selesai dibuat"; setOnClickListener { controller.askFinish(entry.order.id, g.progress.groupId) }
                }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) } }.also { if (g.delivered || g.done) it.layoutParams = ui.lp(-2, -2, start = 7) })
        val col = ui.column(head.also { it.layoutParams = ui.lp(-1, -2) })
        ticketControls(entry, g)?.let { col.addView(it, ui.lp(-1, -2, top = 8)) }
        g.items.forEachIndexed { idx, item ->
            if (idx > 0 || !g.delivered && !g.done) col.addView(View(activity).apply { setBackgroundColor(ui.color(R.color.kq_group_line)) }, ui.lp(-1, 1, top = if (idx == 0) 6 else 0))
            val text = ui.column(ui.text("${item.quantity}× ${item.name}", 12, R.color.ink, 700, lh = 1.4f), ui.text(item.note, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) })
            // Thumbnail = the menu photo (matched by menu_id); no id or no photo falls back to the soft initial block.
            val thumb = ui.photoTile(photoOf(item.menuId, item.name), item.name, 36, 36, 10).also { it.layoutParams = ui.lp(ui.px(36), ui.px(36)) }
            val line = ui.row(thumb, text.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, gravity = Gravity.CENTER_VERTICAL).apply { setPadding(0, ui.px(1), 0, ui.px(1)) }
            // ponytail: per-item "dibuat n/total" and "Tandai 1" hidden for now; the group button "Selesai dibuat/semua" is the only way to mark progress. Bring back: per item a "dibuat ${item.made}/${item.quantity}" text and, when g.progress.totalQty > 1, a 56dp "Tandai 1" button calling controller.make(order, group); controller.make is still there.
            col.addView(line, ui.lp(-1, -2))
        }
        if (g.delivered) col.addView(ui.row(ui.icon(R.drawable.ic_check_check, R.color.kq_deliv_text, 15), ui.text("Diterima", 11, R.color.kq_deliv_text).also { it.layoutParams = ui.lp(-2, -2, start = 5) }), ui.lp(-1, -2, top = 2))
        else if (handoff) col.addView(ui.row(ui.icon(R.drawable.ic_hand_platter, R.color.paper, 17), ui.text("Sudah diantar", 12, R.color.paper, 800).also { it.layoutParams = ui.lp(-2, -2, start = 7) }, gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.leaf, radius = 13); minimumHeight = ui.px(52); isClickable = true; isFocusable = true
            setOnClickListener { controller.askHandoff(entry.order.id, g.progress.groupId) }
        }, ui.lp(-1, -2, top = 8))
        return col.apply {
            setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(4))
            background = when { handoff -> barred(R.color.kq_ready_bg, R.color.kq_ready_line, 13, R.color.kq_ready_bar, 3); g.delivered -> ui.shape(R.color.kq_deliv_bg, R.color.kq_group_line, 13); else -> ui.shape(R.color.paper, R.color.kq_group_line, 13) }
            if (g.delivered) alpha = 0.8f
        }
    }

    // ---------- tiket kerja (FR46-FR49, FR74)

    /** Handover status comes ONLY from the stored job: printed, manual, check-paper or failed. Never auto-reprints. */
    private fun ticketControls(entry: QueueEntry, g: QueueGroup): View? {
        val jobs = printState.jobs
        val id = g.progress.groupId
        val handover = PrintJobRules.handover(jobs, entry.order.id, id)
        val blocked = PrintStatus.blocked(actions.printer()).takeIf { handover == Handover.NONE || handover == Handover.FAILED }
        val manual = PrintJobRules.manualJob(jobs, entry.order.id, id)
        val (text, color) = when (handover) {
            Handover.SENT -> "Sudah diserahkan ke ${g.name}" to R.color.leaf
            Handover.MANUAL -> "Diserahkan manual ke ${g.name}" + (manual?.let { " · ${it.manualReceiver} · ${it.manualStaff} · ${clock(it.manualAt ?: it.updatedAt)}" } ?: "") to R.color.leaf
            Handover.PRINTING -> "Mencetak tiket ${g.name}…" to R.color.muted
            Handover.CHECK_PAPER -> "Cek kertas: hasil cetak tiket ${g.name} belum pasti. Belum tentu diserahkan." to R.color.pos_red_text
            Handover.FAILED -> "Tiket ${g.name} gagal tercetak. Belum diserahkan ke ${g.name}." to R.color.pos_red_text
            Handover.NONE -> (blocked?.text ?: "Tiket ${g.name} belum dicetak") to (if (blocked != null) R.color.pos_red_text else R.color.muted)
        }
        val action = PrintJobRules.ticketAction(jobs, entry.order.id, id)
        val btn = PrintStatus.button(if (action == TicketAction.REPRINT) "CETAK ULANG tiket ${g.name}" else "Cetak tiket ${g.name}", blocked, action == TicketAction.BUSY)
        val printButton = ui.button(btn.label, 12, R.color.leaf, R.color.paper, R.color.kq_icon_btn_line, radius = 12, padH = 12, padV = 10) {
            if (btn.pair) actions.openBluetoothSettings() else actions.ticket(entry.order, id)
        }.apply { minimumHeight = ui.px(48); isEnabled = btn.enabled; alpha = if (isEnabled) 1f else .6f; contentDescription = if (btn.pair) "Pasangkan printer di pengaturan Bluetooth" else btn.label }
        val open = PrintJobRules.openJob(jobs, entry.order.id, id)
        val note = ui.text(text, 11, color, 700)
        if (open != null && (handover == Handover.FAILED || handover == Handover.CHECK_PAPER)) {
            val buttons = ui.row(printButton.also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, gravity = Gravity.CENTER)
            buttons.addView(ui.button("Disampaikan manual", 12, R.color.paper, R.color.leaf, radius = 12, padH = 12, padV = 10) { manualDialog(open.id, g.name) }
                .apply { minimumHeight = ui.px(48) }.also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) })
            return ui.column(note.also { it.layoutParams = ui.lp(-1, -2) }, buttons.also { it.layoutParams = ui.lp(-1, -2, top = 6) })
        }
        // Printer not paired: the footer carries the one message and the one "Pasangkan printer" button, so the group stays short.
        if (btn.pair && handover == Handover.NONE) return null
        // One row: status text left, print button right; saves a line of height in the short detail panel.
        return ui.row(note.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, printButton.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) })
    }

    private fun clock(millis: Long) = java.time.Instant.ofEpochMilli(millis).atZone(java.time.ZoneId.of("Asia/Jakarta")).format(java.time.format.DateTimeFormatter.ofPattern("HH:mm"))

    /** FR74: record who received the work order by hand, who handed it over, and when. Saved with the job. */
    private fun manualDialog(jobId: String, groupName: String) {
        manualDialog?.dismiss()
        fun field(hint: String, desc: String, initial: String = "") = EditText(activity).apply {
            this.hint = hint; contentDescription = desc; setText(initial); setSingleLine(); includeFontPadding = false; textSize = ui.sp(16); typeface = ui.font(800)
            setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint)); background = ui.shape(R.color.paper, R.color.line, 12)
            setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        }
        val receiver = field("Nama penerima di $groupName", "Penerima tiket")
        val staff = field("Nama petugas", "Petugas", staffName())
        val error = ui.text("", 11, R.color.pos_red_text, 700).also { it.layoutParams = ui.lp(-1, -2, top = 8) }
        val cancel = ui.button("Batal", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { manualDialog?.dismiss(); manualDialog = null }
        val save = ui.button("Simpan penyerahan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) {
            val problem = PrintJobRules.manualError(receiver.text.toString(), staff.text.toString())
            if (problem != null) error.text = problem
            else { print.markManual(jobId, receiver.text.toString(), staff.text.toString()); manualDialog?.dismiss(); manualDialog = null }
        }
        val body = ui.card(
            ui.modalHeader(ui.text("Disampaikan manual", 22, R.color.ink, 900)) { manualDialog?.dismiss(); manualDialog = null },
            ui.text("Pakai hanya bila tiket $groupName sudah diserahkan langsung di luar printer. Catatan ini tersimpan dan tiket tidak dicetak lagi saat printer pulih.", 12, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 4) },
            ui.text("Penerima", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            receiver.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            ui.text("Petugas yang menyerahkan", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            staff.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            ui.text("Waktu dicatat otomatis saat disimpan (${clock(System.currentTimeMillis())} WIB).", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        ).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)) }
        val footer = ui.row(ui.spacer(), cancel.also { it.layoutParams = ui.lp(-2, ui.px(48)) }, save.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 9) })
            .apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }
        manualDialog = ui.dialog(body, 520, pinned = ui.column(error.also { it.setPadding(ui.px(24), 0, ui.px(24), 0) }, footer)).also { it.show() }
    }

    private fun directStatus(order: QrisOrder) = when { order.paymentStatus == "not_found" -> "Uang belum ditemukan"; order.paidRp > 0 -> "Lunasi selisih"; else -> "Menunggu QRIS" }
    private fun summary(order: QrisOrder) = QueueRules.itemSummary(order.items.map { it.quantity to it.name })

    /** One line: name, items, status, total, one main action. */
    private fun directRow(order: QrisOrder): View = orderLine(order.displayName, order.code, summary(order), directStatus(order), order.remainingDueRp.takeIf { it > 0 } ?: order.totalDueRp, "Periksa", dense = true, wait = waitOf(order)) { controller.openVerify(order) }
    private fun waitOf(order: QrisOrder) = QueueRules.waitLabel(QueueRules.waitMinutes(order.createdAt, last.minute * 60_000))

    private fun orderLine(name: String, code: String, items: String, status: String, total: Long, action: String, dense: Boolean = false, wait: String = "", click: () -> Unit): View {
        val txt = { t: String, sp: Int, c: Int, w: Int -> ui.text(t, sp, c, w, lh = 1.2f).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END } }
        // Columns (weights add up, so no wide gap): place + code | items | status | total | action.
        val ident = if (dense) ui.row(txt(name, 13, R.color.ink, 900), txt(code, 11, R.color.muted, 600).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
            else ui.column(txt(name, 14, R.color.ink, 900), txt(code, 10, R.color.muted, 600))
        // Secondary (outline): the queue's own "Selesai dibuat" is the one filled action on this page.
        val btn = (if (dense) ui.button(action, 11, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 10, padH = 12, padV = 3) { click() }
            else ui.button(action, 11, R.color.paper, R.color.leaf, radius = 12, padH = 12, padV = 8) { click() })
            .apply { contentDescription = "$action $name $code, $status" + (if (wait.isEmpty()) "" else ", menunggu $wait") }
        val h = if (dense) 36 else 38
        val act: View = ui.tall(btn.also { it.layoutParams = ui.lp(-1, ui.px(h)) }, fillWidth = true).also { it.layoutParams = ui.lp(ui.px(if (dense) 88 else 96), ui.px(48), start = if (dense) 10 else 12) }
        // Name+code take their size, the item summary takes ALL the width left, then status / total / action stay flush right (no empty gap).
        val statusCol = ui.column(txt(status, 11, R.color.muted, 700).apply { gravity = Gravity.END }.also { it.layoutParams = ui.lp(-1, -2) },
            *(if (wait.isEmpty()) emptyArray() else arrayOf(txt(wait, 10, R.color.muted, 600).apply { gravity = Gravity.END }.also { it.layoutParams = ui.lp(-1, -2) })))
        return ui.row(ident.also { it.layoutParams = ui.lp(-2, -2) },
            txt(items, 12, R.color.ink, 500).also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) },
            statusCol.also { it.layoutParams = ui.lp(ui.px(if (dense) 150 else 130), -2, start = 10) },
            txt(ui.rupiah(total), 13, R.color.ink, 900).apply { gravity = Gravity.END }.also { it.layoutParams = ui.lp(ui.px(if (dense) 84 else 96), -2, start = 8) },
            act, gravity = Gravity.CENTER_VERTICAL).apply { if (dense) { isClickable = true; isFocusable = true; setOnClickListener { click() } } }
    }

    /** "Perlu dicek" popup: every direct order waiting for a payment check, oldest first; Periksa opens the verify popup. */
    private fun checkRowsDialog(state: QueueState): Dialog {
        var dlg: Dialog? = null
        val lines = state.incoming.map { o ->
            orderLine(o.displayName, o.code, summary(o), directStatus(o), o.remainingDueRp.takeIf { it > 0 } ?: o.totalDueRp, "Periksa", wait = waitOf(o)) { dlg?.dismiss(); controller.closeCheckRows(); controller.openVerify(o) }
                .also { it.layoutParams = ui.lp(-1, -2, top = 8) }
        }
        val card = ui.card(ui.modalHeader(ui.text("Perlu dicek (${state.incoming.size})", 22, R.color.ink, 900)) { controller.closeCheckRows() },
            *(if (lines.isEmpty()) arrayOf<View>(ui.text("Tidak ada pesanan yang perlu dicek.", 13, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 12) }) else lines.toTypedArray())
        ).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        val close = ui.row(ui.spacer(), outline("Tutup") { controller.closeCheckRows() }, gravity = Gravity.END or Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }
        return ui.dialog(card, 760, pinned = close).apply { setOnCancelListener { controller.closeCheckRows() } }.also { dlg = it }
    }

    /** Reserve list popup: every reserve, same actions as before (confirm with kitchen, release, verify). */
    private fun reserveRowsDialog(state: QueueState): Dialog {
        var dlg: Dialog? = null
        fun act(o: QrisOrder) {
            dlg?.dismiss(); controller.closeReserveRows()
            if (o.orderStatus == "awaiting_verification") controller.openVerify(o) else controller.openReserve(o)
        }
        val lines = state.reserves.map { o ->
            val paid = o.orderStatus == "reserve_paid"
            val status = if (paid) "Lunas" else when (o.orderStatus) { "awaiting_kitchen" -> "Tunggu dapur"; "awaiting_verification" -> "Periksa bayar"; else -> "Belum bayar" }
            val action = if (paid) "Lepas" else if (o.orderStatus == "awaiting_verification") "Periksa" else "Buka"
            orderLine(o.displayName, o.code, summary(o), status, o.totalDueRp, action, wait = waitOf(o)) { act(o) }.also { it.layoutParams = ui.lp(-1, -2, top = 8) }
        }
        val card = ui.card(ui.modalHeader(ui.text("Reserve (${state.reserves.size})", 22, R.color.ink, 900)) { controller.closeReserveRows() },
            *(if (lines.isEmpty()) arrayOf<View>(ui.text("Belum ada reserve.", 13, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 12) }) else lines.toTypedArray())
        ).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(card, 760, pinned = confirmFooter({ controller.closeReserveRows() }, "Tutup", "Reserve lunas") { controller.closeReserveRows(); controller.openReserveList() })
            .apply { setOnCancelListener { controller.closeReserveRows() } }.also { dlg = it }
    }

    private fun pageButton(icon: Int, enabled: Boolean, label: String, kind: String, click: () -> Unit) = ui.row(ui.icon(icon, R.color.leaf, 18), gravity = Gravity.CENTER).apply {
        minimumWidth = ui.px(48); minimumHeight = ui.px(48); alpha = if (enabled) 1f else 0.35f
        isClickable = enabled; contentDescription = "Pesanan $kind $label"; layoutParams = ui.lp(ui.px(48), ui.px(48)); if (enabled) setOnClickListener { click() }
    }

    // ---------- dialogs (mockup show(): 520dp card)

    private fun dialogs(state: QueueState) {
        val detailOpen = state.detail && state.current != null
        if (detailOpen && detailDialog == null) detailDialog = detailDialog(state).also { it.show() }
        if (!detailOpen) { detailDialog?.dismiss(); detailDialog = null }
        if (detailOpen) fillDetail(state)
        val handoff = state.handoff
        if (handoff != null && handoffDialog == null) handoffDialog = handoffDialog(handoff, state.handoffGroup.orEmpty()).also { it.show() }
        if (handoff == null) { handoffDialog?.dismiss(); handoffDialog = null }
        val finish = state.finish
        if (finish != null && finishDialog == null) finishDialog = finishDialog(finish, state.finishGroup.orEmpty()).also { it.show() }
        if (finish == null) { finishDialog?.dismiss(); finishDialog = null }
        if (handoff != null || finish != null) showBusy(state.busy)
        if (state.problem && problemDialog == null) problemDialog = problemDialog(state).also { it.show() }
        if (!state.problem) { problemDialog?.dismiss(); problemDialog = null }
        problemError?.apply { text = state.problemError; visibility = if (state.problemError.isEmpty()) View.GONE else View.VISIBLE }
        popup(state.verify, verifyShown, { verifyShown = it }, { verifyDialog }, { verifyDialog = it }, ::verifyDialog)
        popup(state.missing, missingShown, { missingShown = it }, { missingDialog }, { missingDialog = it }, ::missingDialog)
        popup(state.reserve, reserveShown, { reserveShown = it }, { reserveDialog }, { reserveDialog = it }, ::reserveDialog)
        if (state.closedList && closedDialog == null) closedDialog = closedDialog().also { it.show() }
        if (!state.closedList) { closedDialog?.dismiss(); closedDialog = null; closedHost = null }
        if (state.closedList) fillClosed(state)
        popup(state.late, lateShown, { lateShown = it }, { lateDialog }, { lateDialog = it }, ::lateDialog)
        if (state.reserveRowsOpen && reserveRowsDlg == null) reserveRowsDlg = reserveRowsDialog(state).also { it.show() }
        if (!state.reserveRowsOpen) { reserveRowsDlg?.dismiss(); reserveRowsDlg = null }
        if (state.checkRowsOpen && checkRowsDlg == null) checkRowsDlg = checkRowsDialog(state).also { it.show() }
        if (!state.checkRowsOpen) { checkRowsDlg?.dismiss(); checkRowsDlg = null }
        if (state.reserveList && reserveListDialog == null) reserveListDialog = reserveListDialog(state).also { it.show() }
        if (!state.reserveList) { reserveListDialog?.dismiss(); reserveListDialog = null; reserveListHost = null }
        if (state.reserveList) fillReserveList(state)
        formError?.apply { text = state.formError; visibility = if (state.formError.isEmpty()) View.GONE else View.VISIBLE }
    }

    /** Shows [make] while [order] is set (and again when it changes, e.g. after a partial payment); closes when cleared. */
    private fun popup(order: QrisOrder?, shown: QrisOrder?, setShown: (QrisOrder?) -> Unit, get: () -> Dialog?, set: (Dialog?) -> Unit, make: (QrisOrder) -> Dialog) {
        if (order == shown) return
        get()?.dismiss(); set(null); setShown(order)
        if (order != null) set(make(order).also { it.show() })
    }

    private fun field(hint: String, desc: String, lines: Int = 1) = EditText(activity).apply {
        this.hint = hint; contentDescription = desc; includeFontPadding = false; textSize = ui.sp(14); typeface = ui.font(800)
        setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint)); background = ui.shape(R.color.paper, R.color.pos_field_line, 12)
        setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); minimumHeight = ui.px(48)
        if (lines > 1) { minLines = lines; gravity = Gravity.TOP; inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE } else { setSingleLine(); inputType = InputType.TYPE_CLASS_TEXT }
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    private fun label(text: String) = ui.text(text, 11, R.color.muted, 800).also { it.layoutParams = ui.lp(-1, -2, top = 12) }

    /** Footer right-aligned: secondary left, primary right (mockup `.ko-modalactions`). */
    private fun footer(secondary: View?, primary: View): View {
        val error = ui.text("", 12, R.color.error, 700).apply { visibility = View.GONE; setPadding(ui.px(24), 0, ui.px(24), ui.px(8)) }.also { formError = it }
        // Short landscape: the error shares the button row (a stacked error + 24dp bottom padding left ~40dp of body above the keyboard, fields cut).
        if (activity.resources.displayMetrics.let { it.heightPixels / it.density < 480f }) {
            error.setPadding(0, 0, ui.px(8), 0); error.layoutParams = ui.lp(0, -2, weight = 1f)
            return ui.row(error, *listOfNotNull(secondary, primary).toTypedArray(), gravity = Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(24), ui.px(6), ui.px(24), ui.px(10)) }
        }
        val actions = ui.row(ui.spacer(), *listOfNotNull(secondary, primary).toTypedArray()).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }
        return ui.column(error, actions)
    }

    /** Confirm dialogs: Batal then main action, both flush right and pinned (mockup `.ko-modalactions`). */
    private var confirmOk: TextView? = null
    private var confirmOkLabel = ""
    private var confirmCancel: View? = null
    private var confirmBar: android.widget.ProgressBar? = null

    /** While [QueueState.busy] the main button shows a spinner and both buttons are off, so a slow save never looks like "nothing happened". */
    private fun confirmFooter(onCancel: () -> Unit, cancel: String, ok: String, onOk: () -> Unit): View {
        val no = outline(cancel, onCancel).also { confirmCancel = it }
        val yes = primary(ok, onOk).also { confirmOk = it; confirmOkLabel = ok }
        val bar = android.widget.ProgressBar(activity).apply {
            isIndeterminate = true; visibility = View.GONE; indeterminateTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf))
            contentDescription = "Menyimpan"
        }.also { confirmBar = it }
        return ui.row(bar.also { it.layoutParams = ui.lp(ui.px(24), ui.px(24)) }, ui.spacer(), no, yes, gravity = Gravity.END or Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }
    }

    private fun showBusy(busy: Boolean) {
        confirmBar?.visibility = if (busy) View.VISIBLE else View.GONE
        confirmOk?.apply { text = if (busy) "Menyimpan…" else confirmOkLabel; isEnabled = !busy; alpha = if (busy) .7f else 1f }
        confirmCancel?.apply { isEnabled = !busy; alpha = if (busy) .5f else 1f }
    }

    private fun primary(text: String, click: () -> Unit) = ui.button(text, 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { click() }.apply { minimumHeight = ui.px(48); layoutParams = ui.lp(-2, ui.px(48), start = 9) }
    private fun outline(text: String, click: () -> Unit) = ui.button(text, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { click() }.apply { minimumHeight = ui.px(48); layoutParams = ui.lp(-2, ui.px(48)) }

    /** Mockup verifyOrder(): QRIS check; the amount, reference and tick are all required (FR66-FR68). */
    private fun verifyDialog(order: QrisOrder): Dialog {
        val paid = order.paidRp
        val hero = ui.column(ui.text(order.code, 12, R.color.muted), ui.money(ui.rupiah(order.remainingDueRp.coerceAtLeast(0)), 31, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
            ui.money(if (paid > 0) "Sisa pembayaran · sudah diterima ${ui.rupiah(paid)}" else "Total tagihan", 11, R.color.kq_hero_small, 400).also { it.layoutParams = ui.lp(-2, -2, top = 4) }).apply {
            background = ui.shape(R.color.kq_made_bg, R.color.kq_hero_line, 17); setPadding(ui.px(18), ui.px(16), ui.px(18), ui.px(16))
        }
        val notice = ui.row(ui.icon(R.drawable.ic_shield_check, R.color.pos_attention_text, 17), ui.text("Cocokkan nominal, waktu, dan referensi dengan penerimaan ShopeePay.", 10, R.color.pos_attention_text).also { it.layoutParams = ui.lp(0, -2, start = 7, weight = 1f) }, gravity = Gravity.TOP).apply {
            background = ui.shape(R.color.pos_attention_bg, R.color.pos_amber_line, 13); setPadding(ui.px(9), ui.px(9), ui.px(9), ui.px(9))
        }
        val reference = field("Referensi transaksi masuk", "Referensi penerimaan")
        val (amountBox, amount) = ui.moneyInput("Nominal uang masuk")
        val matched = android.widget.CheckBox(activity).apply { text = "Transaksi penerimaan sudah cocok."; textSize = ui.sp(12); typeface = ui.font(400); setTextColor(ui.color(R.color.kq_confirm_text)); minHeight = ui.px(48); minimumHeight = ui.px(48)
            background = ui.shape(R.color.kq_confirm_bg, radius = 12); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); buttonTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf)) }
        val short = activity.resources.displayMetrics.let { it.heightPixels / it.density < 480f }
        // Short landscape: code + amount on one row, Referensi | Nominal side by side right under it, so both fields show without scrolling; the hint note drops below the tick.
        val refCol = ui.column(label("Referensi penerimaan").also { (it.layoutParams as android.widget.LinearLayout.LayoutParams).topMargin = 0 }, reference.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 4) })
        val amountCol = ui.column(label("Nominal uang masuk").also { (it.layoutParams as android.widget.LinearLayout.LayoutParams).topMargin = 0 }, amountBox.also { it.layoutParams = ui.lp(-1, -2, top = 4); it.minimumHeight = ui.px(48) })
        if (short) { amount.textSize = ui.sp(22); amount.setPadding(ui.px(11), ui.px(8), ui.px(11), ui.px(8)) }   // 28sp digits in a 48dp box clip the top of the zero
        val compactHero = ui.row(ui.column(ui.text(order.code, 12, R.color.muted), ui.money(if (paid > 0) "Sisa · sudah diterima ${ui.rupiah(paid)}" else "Total tagihan", 11, R.color.kq_hero_small, 400)).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.money(ui.rupiah(order.remainingDueRp.coerceAtLeast(0)), 26, R.color.ink, 900, gravity = Gravity.END, lh = 1.1f).also { it.layoutParams = ui.lp(-2, -2, start = 12) }).apply {
            background = ui.shape(R.color.kq_made_bg, R.color.kq_hero_line, 17); setPadding(ui.px(18), ui.px(6), ui.px(18), ui.px(6))
        }
        val body = if (short) arrayOf(compactHero.also { it.layoutParams = ui.lp(-1, -2, top = 0) },
            ui.row(refCol.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, amountCol.also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) }, gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2, top = 8) },   // side by side even at large font: stacked they push Nominal under the footer
            matched.also { it.text = "Cocok dengan penerimaan ShopeePay: nominal, waktu, referensi."; it.layoutParams = ui.lp(-1, -2, top = 8) })   // the amber note folds into the tick text on a short screen
        else arrayOf(hero.also { it.layoutParams = ui.lp(-1, -2, top = 8) }, notice.also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            label("Referensi penerimaan"), reference.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            label("Nominal uang masuk"), amountBox.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            matched.also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        val card = ui.card(ui.modalHeader(ui.text("QRIS · ${order.displayName}", 22, R.color.ink, 900)) { controller.closePopups() }, *body).apply { setPadding(ui.px(24), ui.px(if (short) 8 else 24), ui.px(24), ui.px(8)); background = null }   // short: 8dp under the header so fields + tick fit above the footer without a scroll
        ui.focusOnTap(amountBox, amount)
        val save = primary("Catat penerimaan") {
            val amountRp = amount.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0L
            controller.verify(reference.text.toString(), amountRp, matched.isChecked)
            // The server-side/validation error sits in the footer: bring the offending field into view.
            when { reference.text.isBlank() -> ui.reveal(reference); amountRp == 0L -> ui.reveal(amount); !matched.isChecked -> ui.reveal(matched); else -> {} }
        }
        val missing = outline("Tidak ditemukan") { controller.claimMissing() }
        return ui.dialog(card, 520, pinned = footer(missing, save)).apply { setOnCancelListener { controller.closePopups() } }
    }

    /** Mockup claimmissing() (FR70): keep the order for another check, or cancel it with a reason. */
    private fun missingDialog(order: QrisOrder): Dialog {
        val note = field("Nominal, waktu, dan detail yang sudah diperiksa", "Catatan pemeriksaan", lines = 2)
        val card = ui.card(ui.modalHeader(ui.text("Pembayaran belum ditemukan", 22, R.color.ink, 900)) { controller.closePopups() },
            ui.text("${order.code} · Belum masuk antrean", 12, R.color.muted),
            label("Catatan pemeriksaan"), note.also { it.layoutParams = ui.lp(-1, -2, top = 6) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        val keep = primary("Simpan untuk diperiksa lagi") { controller.saveMissing(note.text.toString()) }
        val cancel = outline("Batal pesanan") { controller.cancelMissing(note.text.toString()) }
        return ui.dialog(card, 520, pinned = footer(cancel, keep)).apply { setOnCancelListener { controller.closePopups() } }
    }

    /** Mockup reserve popup: paid reserve gets "Lepas ke antrean"; unpaid waits for the kitchen to confirm stock (FR24, FR25). */
    private fun reserveDialog(order: QrisOrder): Dialog {
        val paid = order.orderStatus == "reserve_paid"
        val notice = ui.text(if (paid) "Belum memiliki nomor antrean. Pastikan pelanggan segera tiba sebelum melepas pesanan." else "Ketersediaan diperiksa dapur sebelum pelanggan diminta membayar.", 11, R.color.muted).apply {
            background = ui.shape(R.color.kq_dock_bg, radius = 12); setPadding(ui.px(12), ui.px(12), ui.px(12), ui.px(12))
        }
        val info = ui.column(ui.money(ui.rupiah(order.totalDueRp), 16, R.color.ink, 900), ui.text(order.code, 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 8) }).apply {
            background = ui.shape(R.color.paper, R.color.line, 19); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16))
        }
        val card = ui.card(ui.modalHeader(ui.text("Reserve · ${order.code}", 22, R.color.ink, 900)) { controller.closePopups() },
            ui.text("${order.code} · ${if (paid) "Lunas, menunggu dilepas" else "Menunggu pembayaran pelanggan"}", 12, R.color.muted),
            notice.also { it.layoutParams = ui.lp(-1, -2, top = 14) }, info.also { it.layoutParams = ui.lp(-1, -2) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        if (order.orderStatus == "awaiting_kitchen") return kitchenDialog(order)
        val action = if (paid) primary("Lepas ke antrean") { controller.releaseReserve() } else outline("Tutup permintaan") { controller.closePopups() }
        return ui.dialog(card, 520, pinned = footer(null, action)).apply { setOnCancelListener { controller.closePopups() } }
    }

    /** FR20: kitchen ticks the lines it cannot make, then confirms. Batal left, Konfirmasi right. */
    private fun kitchenDialog(order: QrisOrder): Dialog {
        val boxes = order.items.map { item ->
            android.widget.CheckBox(activity).apply {
                text = "Tidak tersedia"; textSize = ui.sp(12); typeface = ui.font(600); setTextColor(ui.color(R.color.kq_confirm_text)); minHeight = ui.px(48); minimumHeight = ui.px(48)
                buttonTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf)); contentDescription = "Tidak tersedia: ${item.name}"
            } to item
        }
        val lines = ui.column(*boxes.mapIndexed { i, (box, item) ->
            ui.row(ui.column(ui.text("${item.quantity}× ${item.name}", 13, R.color.ink, 800), *(if (item.notes.isBlank()) emptyArray() else arrayOf(ui.text(item.notes, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) }))).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, box,
                gravity = Gravity.CENTER_VERTICAL).apply { setPadding(0, ui.px(6), 0, ui.px(6)); layoutParams = ui.lp(-1, -2, top = if (i == 0) 0 else 2) }
        }.toTypedArray())
        val card = ui.card(ui.modalHeader(ui.text("Konfirmasi dapur · ${order.code}", 22, R.color.ink, 900)) { controller.closePopups() },
            ui.text("Menunggu konfirmasi dapur · ${ui.rupiah(order.totalDueRp)}", 12, R.color.muted),
            ui.text("Centang item yang tidak bisa dibuat. Pelanggan baru diminta membayar setelah ini.", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            lines.also { it.layoutParams = ui.lp(-1, -2, top = 8) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        val ok = primary("Konfirmasi") { controller.confirmReserve(boxes.filter { it.first.isChecked }.map { it.second.id }) }
        return ui.dialog(card, 520, pinned = footer(outline("Batal") { controller.closePopups() }, ok)).apply { setOnCancelListener { controller.closePopups() } }
    }

    /** FR25: paid reserves not yet released, server search, load-more by keyset cursor. */
    private fun reserveListDialog(state: QueueState): Dialog {
        val q = field("Cari kode pesanan", "Cari reserve")
        q.setText(state.reserveQuery); q.imeOptions = android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH or android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        q.setOnEditorActionListener { _, _, _ -> controller.searchReserves(q.text.toString()); true }
        reserveListHost = FrameLayout(activity)
        val card = ui.card(ui.modalHeader(ui.text("Reserve lunas", 22, R.color.ink, 900)) { controller.closeReserveList() },
            ui.text("Belum dilepas ke antrean", 12, R.color.muted),
            ui.row(q.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, outline("Cari") { controller.searchReserves(q.text.toString()) }.also { (it.layoutParams as android.widget.LinearLayout.LayoutParams).marginStart = ui.px(8) }).also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            reserveListHost!!.also { it.layoutParams = ui.lp(-1, -2, top = 10) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(card, 560, pinned = confirmFooter({ controller.closeReserveList() }, "Tutup", "Segarkan") { controller.searchReserves(q.text.toString()) }).apply { setOnCancelListener { controller.closeReserveList() } }
    }

    private fun fillReserveList(state: QueueState) {
        val host = reserveListHost ?: return
        host.removeAllViews()
        val rows = state.reserveRows
        host.addView(when {
            rows == null -> ui.skeleton(2)
            rows.isEmpty() -> ui.emptyState(R.drawable.ic_calendar_clock, if (state.reserveQuery.isEmpty()) "Belum ada reserve lunas" else "Tidak ada hasil", if (state.reserveQuery.isEmpty()) "Reserve yang sudah dibayar akan tampil di sini." else "Coba kode pesanan lain.", 0, small = true).also { it.setPadding(0, ui.px(24), 0, ui.px(24)) }
            else -> ui.column(*rows.map { o -> ui.row(ui.column(ui.text(o.code, 13, R.color.ink, 900), ui.text("Lunas · ${ui.rupiah(o.totalDueRp)}", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                outline("Lepas") { controller.closeReserveList(); controller.openReserve(o) }).apply { setPadding(0, ui.px(6), 0, ui.px(6)) } }.toTypedArray(),
                *(if (state.reserveNext == null) emptyArray() else arrayOf(outline("Muat lebih banyak") { controller.searchReserves(state.reserveQuery, more = true) })))
        }, android.widget.FrameLayout.LayoutParams(-1, -2))
    }

    private var closedHost: FrameLayout? = null
    private var closedDialog: Dialog? = null
    private var lateShown: QrisOrder? = null
    private var lateDialog: Dialog? = null

    /** Expired or written-off orders; money that still arrives for one of them is recorded here and owed back. */
    private fun closedDialog(): Dialog {
        closedHost = FrameLayout(activity)
        val card = ui.card(ui.modalHeader(ui.text("Pembayaran terlambat", 22, R.color.ink, 900)) { controller.closeClosedList() },
            ui.text("Pesanan kedaluwarsa atau dibatalkan karena uang tidak ditemukan", 12, R.color.muted),
            closedHost!!.also { it.layoutParams = ui.lp(-1, -2, top = 10) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(card, 560, pinned = confirmFooter({ controller.closeClosedList() }, "Tutup", "Segarkan") { controller.loadClosed() }).apply { setOnCancelListener { controller.closeClosedList() } }
    }

    private fun fillClosed(state: QueueState) {
        val host = closedHost ?: return
        host.removeAllViews()
        val rows = state.closedRows
        host.addView(when {
            rows == null -> ui.skeleton(2)
            rows.isEmpty() -> ui.emptyState(R.drawable.ic_calendar_clock, "Tidak ada pesanan", "Belum ada pesanan kedaluwarsa atau batal.", 0, small = true).also { it.setPadding(0, ui.px(24), 0, ui.px(24)) }
            else -> ui.column(*rows.map { o -> ui.row(ui.column(ui.text(o.code, 13, R.color.ink, 900), ui.text("${o.tableName ?: "Takeaway"} · ${ui.rupiah(o.totalDueRp)}", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                outline("Terima bayar") { controller.openLate(o) }).apply { setPadding(0, ui.px(6), 0, ui.px(6)) } }.toTypedArray())
        }, FrameLayout.LayoutParams(-1, -2))
    }

    private fun lateDialog(order: QrisOrder): Dialog {
        val reference = field("Referensi transaksi masuk", "Referensi penerimaan")
        val (amountBox, amount) = ui.moneyInput("Nominal uang masuk")
        val card = ui.card(ui.modalHeader(ui.text("Pembayaran terlambat · ${order.code}", 22, R.color.ink, 900)) { controller.closeLate() },
            ui.text("Seluruh uang yang masuk dicatat sebagai refund menunggu pengembalian. Pesanan tidak dibuka lagi.", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 8) },
            label("Referensi penerimaan"), reference.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            label("Nominal uang masuk"), amountBox.also { it.layoutParams = ui.lp(-1, -2, top = 6) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        ui.focusOnTap(amountBox, amount)
        val save = primary("Catat penerimaan") { controller.latePayment(reference.text.toString(), amount.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0L) }
        return ui.dialog(card, 520, pinned = footer(outline("Batal") { controller.closeLate() }, save)).apply { setOnCancelListener { controller.closeLate() } }
    }

    private var reserveListHost: FrameLayout? = null
    private var reserveListDialog: Dialog? = null

    private fun handoffDialog(entry: QueueEntry, groupId: String): Dialog {
        val g = entry.groups.firstOrNull { it.progress.groupId == groupId }
        val identity = ui.column(ui.text(entry.code, 36, R.color.ink, 900, lh = 1.2f), ui.text("${entry.place} · ${g?.name.orEmpty()}", 13, R.color.muted)).apply {
            background = ui.shape(R.color.kq_made_bg, radius = 16); setPadding(ui.px(15), ui.px(15), ui.px(15), ui.px(15))
        }
        val footer = confirmFooter({ controller.cancelHandoff() }, "Belum", "Ya, sudah diterima") { controller.confirmHandoff() }
        val root = ui.card(ui.modalHeader(ui.text("Sudah diantar?", 22, R.color.ink, 900)) { controller.cancelHandoff() }, identity.also { it.layoutParams = ui.lp(-1, -2) },
            ui.text("Pastikan seluruh pesanan ${g?.name.orEmpty().lowercase()} sudah diterima pelanggan.", 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 15) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(root, 520, pinned = footer).apply { setOnCancelListener { controller.cancelHandoff() } }
    }

    private fun finishDialog(entry: QueueEntry, groupId: String): Dialog {
        val g = entry.groups.firstOrNull { it.progress.groupId == groupId }
        val name = g?.name.orEmpty()
        val identity = ui.column(ui.text(entry.code, 36, R.color.pos_blue, 900, lh = 1.2f), ui.text("${entry.place} · $name", 13, R.color.pos_blue)).apply {
            background = ui.shape(R.color.kq_made_bg, radius = 16); setPadding(ui.px(15), ui.px(15), ui.px(15), ui.px(15))
        }
        val footer = confirmFooter({ controller.cancelFinish() }, "Belum", "Ya, semua selesai") { controller.confirmFinish() }
        val root = ui.card(ui.modalHeader(ui.text("Semua ${name.lowercase()} selesai?", 22, R.color.ink, 900)) { controller.cancelFinish() }, identity.also { it.layoutParams = ui.lp(-1, -2) },
            ui.text("Seluruh item ${name.lowercase()} akan ditandai selesai dibuat dan siap diantar.", 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 15) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(root, 520, pinned = footer).apply { setOnCancelListener { controller.cancelFinish() } }
    }

    private fun problemDialog(state: QueueState): Dialog {
        val field = EditText(activity).apply {
            hint = "Item yang bermasalah dan pilihan pelanggan"; minLines = 3; gravity = Gravity.TOP; textSize = ui.sp(14); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
            typeface = ui.font(800); background = ui.shape(R.color.paper, R.color.pos_field_line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE; contentDescription = "Masalah"
        }
        val warn = ui.row(ui.icon(R.drawable.ic_user_round_cog, R.color.pos_attention_text, 17), ui.text("Panggil admin untuk koreksi item atau pembayaran.", 12, R.color.pos_attention_text).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            background = ui.shape(R.color.pos_attention_bg, R.color.pos_amber_line, 13); setPadding(ui.px(9), ui.px(9), ui.px(9), ui.px(9))
        }
        val error = ui.text("", 12, R.color.error).apply { visibility = View.GONE }.also { problemError = it }
        val save = ui.button("Simpan masalah", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.saveProblem(field.text.toString()) }
        val root = ui.card(ui.modalHeader(ui.text("Catat masalah", 22, R.color.ink, 900)) { controller.closeProblem() },
            ui.text(state.current?.code.orEmpty(), 12, R.color.muted),
            ui.column(ui.text("Masalah / pilihan pelanggan", 11, R.color.muted, 800), field.also { it.layoutParams = ui.lp(-1, -2, top = 6) }).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            warn.also { it.layoutParams = ui.lp(-1, -2, top = 12) }, error.also { it.layoutParams = ui.lp(-2, -2, top = 8) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        return ui.dialog(root, 520, pinned = ui.row(ui.spacer(), save.also { it.layoutParams = ui.lp(-2, ui.px(48)) }).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }).apply { setOnCancelListener { controller.closeProblem() } }
    }

    // ---------- shared bits

    private fun pill(label: String, bg: Int, fg: Int, icon: Int?, radius: Int = 7, padH: Int = 7): View {
        // No icon (every queue row): the label itself carries bg+padding, one view instead of row+text.
        if (icon == null) return ui.text(label, 10, fg, 800, Gravity.CENTER, lh = 1.5f).apply {
            background = ui.shape(bg, radius = radius); setPadding(ui.px(padH), ui.px(5), ui.px(padH), ui.px(5))
        }
        return ui.row(gravity = Gravity.CENTER).apply {
            background = ui.shape(bg, radius = radius); setPadding(ui.px(padH), ui.px(5), ui.px(padH), ui.px(5))
            addView(ui.icon(icon, fg, 14).also { it.layoutParams = ui.lp(ui.px(14), ui.px(14)) })
            addView(ui.text(label, 10, fg, 800, lh = 1.5f).also { it.layoutParams = ui.lp(-2, -2, start = 5) })
        }
    }

    private fun iconButton(icon: Int, label: String, click: () -> Unit) = ui.row(ui.icon(icon, R.color.leaf, 21), gravity = Gravity.CENTER).apply {
        background = ui.shape(R.color.kq_icon_btn_bg, R.color.kq_icon_btn_line, 12); minimumWidth = ui.px(48); minimumHeight = ui.px(48)
        isClickable = true; isFocusable = true; contentDescription = label; setOnClickListener { click() }; layoutParams = ui.lp(ui.px(48), ui.px(48))
    }

    private fun empty(icon: Int, heading: String, message: String, leaf: Boolean) = ui.column(
        ui.icon(icon, if (leaf) R.color.leaf else R.color.pos_session_text, 30).apply { background = ui.shape(R.color.pos_chip_bg, radius = 32); setPadding(ui.px(17), ui.px(17), ui.px(17), ui.px(17)); layoutParams = ui.lp(ui.px(64), ui.px(64)) },
        ui.text(heading, 16, R.color.ink, 900, Gravity.CENTER).also { it.layoutParams = ui.lp(-2, -2, top = 12) },
        ui.text(message, 12, R.color.muted, 400, Gravity.CENTER).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
    ).apply { gravity = Gravity.CENTER; setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)); background = ui.shape(R.color.paper, R.color.line, 17) }

    /** Rounded card with a solid accent bar on the left, like the mockup's inset box-shadow. */
    private fun barred(fill: Int, line: Int, radius: Int, bar: Int, barDp: Int) = LayerDrawable(arrayOf(ui.shape(fill, line, radius), ui.shape(bar, radius = 0))).apply {
        setLayerInset(1, 0, ui.px(radius / 2 + 2), ui.px(1000), ui.px(radius / 2 + 2)); setLayerWidth(1, ui.px(barDp)); setLayerGravity(1, Gravity.START or Gravity.CENTER_VERTICAL)
    }

    private fun outline(radius: Int) = object : android.view.ViewOutlineProvider() {
        override fun getOutline(view: View, outline: android.graphics.Outline) { outline.setRoundRect(0, 0, view.width, view.height, ui.px(radius).toFloat()) }
    }

    @Suppress("FunctionName")
    private fun Spacer(dp: Int) = View(activity).apply { layoutParams = ui.lp(ui.px(dp), 1) }

    private companion object { const val POLL_MS = 5000L; const val PREF_LIST = "list" }
}

/** ScrollView with pull-to-refresh: a downward drag from the top grows [label]; releasing past [threshold] px calls [onPull]. Nothing else moves. */
private class PullScroll(ctx: Context, private val label: TextView, private val threshold: Int, private val onPull: () -> Unit) : ScrollView(ctx) {
    private val slop = ViewConfiguration.get(ctx).scaledTouchSlop
    private var startY = 0f
    private var pulling = false
    private var pull = 0

    private fun show(h: Int) {
        label.layoutParams.height = h; label.visibility = if (h == 0) View.GONE else View.VISIBLE
        label.text = if (h >= threshold) "Lepaskan untuk menyegarkan" else "Tarik untuk menyegarkan"; label.requestLayout()
    }

    override fun onInterceptTouchEvent(e: MotionEvent): Boolean {
        val scrolling = super.onInterceptTouchEvent(e)
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> { startY = e.y; pulling = false }
            MotionEvent.ACTION_MOVE -> if (!pulling && scrollY == 0 && e.y - startY > slop) pulling = true
        }
        return scrolling || pulling
    }

    override fun onTouchEvent(e: MotionEvent): Boolean {
        if (!pulling) return super.onTouchEvent(e)
        when (e.actionMasked) {
            MotionEvent.ACTION_MOVE -> { pull = ((e.y - startY) / 2).toInt().coerceIn(0, threshold); show(pull) }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                val fire = e.actionMasked == MotionEvent.ACTION_UP && pull >= threshold
                pulling = false; pull = 0
                if (fire) { show(threshold); label.text = "Menyegarkan…"; onPull(); label.postDelayed({ show(0) }, 700) } else show(0)
            }
        }
        return true
    }
}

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

/**
 * Antrean page, 1:1 with mockup `.kq-*`: board (list), detail (groups, handoff), dock (incoming).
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
    private val body = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val handler = Handler(Looper.getMainLooper())
    private var built = false
    private var handoffDialog: Dialog? = null
    private var finishDialog: Dialog? = null
    private var problemDialog: Dialog? = null
    private var manualDialog: Dialog? = null
    private var printState = PrintController.ScreenState()
    private var problemError: android.widget.TextView? = null
    private var lastMessage = ""
    private var compact = false
    /** Phone-landscape / short tablets (< 480dp tall): slim board header and rows so three queue entries fit under the dock. */
    private var short = false
    /** Short phone-landscape screens: the row may shrink so the detail footer stays on screen; the page scrolls to the dock. */
    private var minTop = 434

    private val poll = object : Runnable {
        override fun run() { controller.refresh(); handler.postDelayed(this, POLL_MS) }
    }

    fun start() { handler.removeCallbacks(poll); poll.run() }
    fun dismiss() { staged.cancel(); handler.removeCallbacks(poll); manualDialog?.dismiss(); manualDialog = null; handoffDialog?.dismiss(); finishDialog?.dismiss(); problemDialog?.dismiss(); verifyDialog?.dismiss(); missingDialog?.dismiss(); closedDialog?.dismiss(); lateDialog?.dismiss(); reserveDialog?.dismiss(); reserveRowsDlg?.dismiss() }

    private var last = QueueState()
    private val scrolls = HashMap<String, Int>()
    private val boardHost = FrameLayout(activity)
    private val detailHost = FrameLayout(activity)
    private val dockHost = FrameLayout(activity)
    private lateinit var top: View
    private var side = 22
    private val keys = arrayOfNulls<Any>(3)
    private var verifyShown: QrisOrder? = null
    private var missingShown: QrisOrder? = null
    private var reserveShown: QrisOrder? = null
    private var verifyDialog: Dialog? = null
    private var missingDialog: Dialog? = null
    private var reserveDialog: Dialog? = null
    private var reserveRowsDlg: Dialog? = null
    private var formError: android.widget.TextView? = null

    /** Print jobs changed (a job finished, was recorded manual): only the detail follows the job. */
    fun renderPrint(next: PrintController.ScreenState) {
        if (next.jobs == printState.jobs && next.busy == printState.busy) return
        printState = next
        if (built) render(last)
    }

    private fun build() {
        built = true
        val dm = activity.resources.displayMetrics
        compact = dm.widthPixels / dm.density <= 900f
        side = if (compact) 15 else 22
        short = dm.heightPixels / dm.density < 480f
        minTop = if (short) 190 else 250
        body.setPadding(ui.px(side), ui.px(if (short) 8 else 12), ui.px(side), ui.px(if (short) 8 else 4))
        top = ui.row(boardHost.also { it.layoutParams = ui.lp(0, -1, weight = if (compact) 1f else 1.06f) },
            detailHost.also { it.layoutParams = ui.lp(0, -1, start = if (compact) 16 else 22, weight = if (compact) 1.1f else 1f) }, gravity = Gravity.TOP)
        body.addView(dockHost, ui.lp(-1, -2))
        body.addView(top, ui.lp(-1, ui.px(minTop), top = if (short) 8 else 8))
        host.removeAllViews()
        host.addOnLayoutChangeListener { _, _, t, _, b, _, _, _, _ -> if (b - t != size) { size = b - t; layoutTop() } }
        host.addView(ScrollView(activity).apply { isFillViewport = true; isVerticalScrollBarEnabled = false; isVerticalFadingEdgeEnabled = true; setFadingEdgeLength(ui.px(24)); overScrollMode = View.OVER_SCROLL_NEVER; addView(body) }, FrameLayout.LayoutParams(-1, -1))
    }

    private var size = 0

    /** Board and detail scroll inside themselves, so the row gets exactly the height left above the dock. */
    private fun layoutTop() {
        if (!built || host.height == 0) return
        dockHost.measure(View.MeasureSpec.makeMeasureSpec(maxOf(host.width, 1) - ui.px(side * 2), View.MeasureSpec.AT_MOST), View.MeasureSpec.UNSPECIFIED)
        val free = maxOf(host.height - body.paddingTop - body.paddingBottom - dockHost.measuredHeight - ui.px(8), ui.px(minTop))
        if (top.layoutParams.height != free) { top.layoutParams.height = free; top.requestLayout() }
    }

    /** Each section is rebuilt only when its own inputs changed; a poll with the same data redraws nothing. */
    fun render(state: QueueState) {
        if (!built) { build(); placeholders() }
        last = state
        if (settled) sync() else if (state.loaded && staged.pending == 0) stage()
        dialogs(state)
        if (state.message.isNotEmpty() && state.message != lastMessage) { PosToast.show(activity, state.message); controller.clearMessage() }
        lastMessage = state.message
    }

    // First open of the tab builds board, dock and detail one per frame so no single frame pays the cold TextView measure for all.
    private val staged = Staged()
    private var settled = false

    private fun placeholders() { boardHost.addView(ui.skeleton(5, 64).also { it.setPadding(ui.px(8), ui.px(8), ui.px(8), 0) }); detailHost.addView(ui.skeleton(3, 90)) }

    private fun stage() {
        staged.run(listOf({ sync(0) }, { sync(2) }, { sync(1) }, { val rest = deferred; deferred = emptyList(); staged.run(rest + { settled = true; sync() }) }))
    }

    private fun sync(only: Int = -1) {
        val state = last
        val boardKey = listOf(state.entries, state.current?.order?.id, state.created, state.minute)
        val detailKey = listOf(state.current, state.entries.firstOrNull()?.order?.id, printState.jobs, printState.busy)
        val dockKey = listOf(state.incoming, state.reserves, state.dockPage, state.reservePage, state.updatedAt, state.lateCount, state.minute)
        if ((only < 0 || only == 0) && keys[0] != boardKey) { keys[0] = boardKey; boardHost.removeAllViews(); boardHost.addView(board(state, !settled)) }
        if ((only < 0 || only == 1) && keys[1] != detailKey) { keys[1] = detailKey; detailHost.removeAllViews(); detailHost.addView(detail(state, !settled)) }
        if ((only < 0 || only == 2) && keys[2] != dockKey) { keys[2] = dockKey; dockHost.removeAllViews(); dockHost.addView(dock(state, !settled)); layoutTop() }
    }

    // ---------- board

    private var deferred: List<() -> Unit> = emptyList()

    private fun board(state: QueueState, defer: Boolean = false): View {
        val icon = ui.row(ui.icon(R.drawable.ic_list_ordered, R.color.ink, 24), gravity = Gravity.CENTER).apply {
            background = GradientDrawable().apply { setColor(0x33FFFFFF); cornerRadius = ui.px(13).toFloat() }; layoutParams = ui.lp(ui.px(43), ui.px(43))
            visibility = if (compact) View.GONE else View.VISIBLE
        }
        // Scroll hint: "1–4 dari 9" in the header subtitle; idle text when all rows fit.
        val range = ui.text(RANGE_IDLE, 11, R.color.muted, 700).apply { maxLines = 1 }
        val titles = if (short) null else ui.column(ui.text("Antrean", 21, R.color.ink, 900, lh = 1.2f).apply { letterSpacing = -0.033f },
            range.also { it.layoutParams = ui.lp(-2, -2, top = 4) })
        // Header is soft (ink text): the one dark-green fill on the page is "Selesai dibuat". Pager = two 48dp buttons that move whole rows.
        val pagePrev = pagerButton(R.drawable.ic_chevron_left, "Antrean sebelumnya")
        val pageNext = pagerButton(R.drawable.ic_chevron_right, "Antrean berikutnya")
        val head = if (short) ui.row(ui.text("Antrean", 16, R.color.ink, 900), range.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) },
            ui.text(state.entries.size.toString(), 18, R.color.ink, 900, lh = 1f), pagePrev, pageNext).apply { background = ui.shape(R.color.soft, radius = 12); setPadding(ui.px(14), 0, ui.px(2), 0); minimumHeight = ui.px(48); gravity = Gravity.CENTER_VERTICAL }
        else ui.row(icon, titles!!.also { it.layoutParams = ui.lp(0, -2, start = if (compact) 0 else 11, weight = 1f) },
            ui.text(state.entries.size.toString(), 30, R.color.ink, 900, lh = 1f), pagePrev, pageNext).apply {
            background = ui.shape(R.color.soft, radius = 18); setPadding(ui.px(if (compact) 12 else 16), ui.px(if (compact) 10 else 14), ui.px(if (compact) 12 else 16), ui.px(if (compact) 10 else 14)); minimumHeight = ui.px(if (compact) 68 else 78)
        }
        val labels = ui.row(ui.text("Urutan", 10, R.color.muted).also { it.layoutParams = ui.lp(ui.px(43), -2) },
            ui.text("Pesanan", 10, R.color.muted).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 2f) },
            ui.text("Status", 10, R.color.muted, 400, Gravity.END).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 0.5f) }).apply {
            setPadding(ui.px(13), ui.px(8), ui.px(13), ui.px(8)); visibility = if (compact || short) View.GONE else View.VISIBLE
        }
        val list = ui.column().apply { setPadding(0, 0, ui.px(3), ui.px(if (short) 8 else 6)) }
        if (state.entries.isEmpty() && !state.loaded) list.addView(ui.skeleton(4, 64), ui.lp(-1, -2)) else if (state.entries.isEmpty()) list.addView(empty(R.drawable.ic_check_circle, "Antrean kosong", "Pesanan siap dikerjakan akan tampil di sini.", leaf = true), ui.lp(-1, ui.px(220)))
        val add = { i: Int -> list.addView(row(i, state.entries[i], state.entries[i].order.id == state.current?.order?.id, state), ui.lp(-1, -2, top = if (i == 0) 0 else if (short) 4 else 8)) }
        if (defer && state.entries.isNotEmpty()) { list.addView(ui.skeleton(minOf(state.entries.size, 5), 56)); deferred = deferred + listOf({ list.removeAllViews() }) + state.entries.indices.chunked(2).map { c -> { c.forEach(add) } } } else state.entries.indices.forEach(add)
        return ui.column(head.also { it.layoutParams = ui.lp(-1, -2) },
            labels.also { it.layoutParams = ui.lp(-1, -2, top = 4) },
            innerScroll("board", list, range, state.entries.size, pagePrev, pageNext).also { it.layoutParams = ui.lp(-1, 0, top = if (short) 8 else 0, weight = 1f) }).apply {
            background = ui.shape(R.color.kq_rank_bg, R.color.kq_row_line, 22, 2); setPadding(ui.px(8), ui.px(8), ui.px(5), ui.px(8))
        }
    }

    private fun row(index: Int, entry: QueueEntry, selected: Boolean, state: QueueState): View {
        // Plain small number: the code, not the order, is what the eye should land on.
        val rank = ui.text((index + 1).toString(), 11, if (selected) R.color.leaf else R.color.muted, 800, Gravity.CENTER)
        val one = { t: String, sp: Int, c: Int, w: Int -> ui.text(t, sp, c, w, lh = 1.2f).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END } }
        val first = entry.groups.flatMap { it.items }.firstOrNull()
        val tile = if (short) 30 else 34
        val thumb = if (first == null) null else ui.photoTile(photoOf(first.menuId, first.name), first.name, tile, tile, 10).also { it.layoutParams = ui.lp(ui.px(tile), ui.px(tile), start = 10) }
        val items = QueueRules.itemSummary(entry.groups.flatMap { g -> g.items.map { it.quantity to it.name } })
        // Code + table, then the item summary: rows differ at a glance.
        val identity = ui.column(
            ui.row(*listOfNotNull(one(entry.code, 17, if (selected) R.color.kq_sel_ident else R.color.ink, 900).apply { letterSpacing = -0.03f },
                one(entry.place, 11, R.color.muted, 700).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) },
                QueueRules.moreLabel(entry.groups.sumOf { it.items.size }).takeIf { it.isNotEmpty() }?.let { m -> one(m, 11, R.color.ink, 900).also { it.layoutParams = ui.lp(-2, -2, start = 6) } }).toTypedArray()),
            one(items, 11, R.color.ink, 500).also { it.layoutParams = ui.lp(-1, -2, top = 0) })
        // Chip only for the exception (ready to hand over); the default "making" state is silence. Waiting time is the loud part.
        // ponytail: no preparation-time threshold exists in docs/spec (only the 15 min QRIS window), so queue waits stay neutral.
        val chip = if (entry.ready) pill(entry.statusLabel, R.color.kq_ready_pill_bg, R.color.kq_ready_pill_text, null) else null
        val wait = QueueRules.waitLabel(QueueRules.waitMinutes(state.created[entry.order.id], state.minute * 60_000))
        val status = ui.column(*listOfNotNull(chip?.also { it.layoutParams = LinearLayout.LayoutParams(-2, -2).apply { gravity = Gravity.END } },
            if (wait.isEmpty()) null else one(wait, 13, R.color.ink, 900).apply { gravity = Gravity.END; contentDescription = "Menunggu $wait" }.also { it.layoutParams = ui.lp(-1, -2, top = if (chip == null) 0 else 3) }).toTypedArray())
        val chevron = ui.icon(R.drawable.ic_chevron_right, R.color.kq_chev, 17).apply { layoutParams = ui.lp(ui.px(13), ui.px(17), start = 10); visibility = if (compact) View.GONE else View.VISIBLE }
        val cell = ui.row(*listOfNotNull(rank.also { it.layoutParams = ui.lp(ui.px(18), ui.px(if (short) 24 else 29)) }, thumb,
            identity.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, status.also { it.layoutParams = ui.lp(-2, -2, start = 10) }, chevron).toTypedArray())
        return cell.apply {
            minimumHeight = ui.px(if (short) 34 else 48); setPadding(ui.px(12), ui.px(2), ui.px(10), ui.px(2))
            background = if (selected && short) ui.shape(R.color.kq_row_sel_bg, R.color.leaf, 15, 2) else if (selected) barred(R.color.kq_row_sel_bg, R.color.kq_row_sel_line, 15, R.color.leaf, 5) else ui.shape(R.color.paper, R.color.kq_row_line, 15)
            isClickable = true; isFocusable = true; setOnClickListener { controller.select(entry.order.id) }
            contentDescription = "Antrean ${entry.code}, ${entry.place}, ${entry.statusLabel}" + (if (wait.isEmpty()) "" else ", menunggu $wait")
        }
    }

    // ---------- detail

    private fun detail(state: QueueState, defer: Boolean = false): View {
        // Border is a foreground stroke: header and footer fills would otherwise paint over it (square, borderless bottom).
        val frame = ui.column().apply { background = ui.shape(R.color.paper, radius = 20); foreground = ui.shape(android.R.color.transparent, R.color.kq_row_line, 20, 1.5f); clipToOutline = true; outlineProvider = outline(20) }
        val entry = state.current ?: run {
            frame.addView(empty(R.drawable.ic_receipt_text, "Belum ada pesanan dipilih", "Pilih antrean untuk melihat pesanannya.", leaf = false), ui.lp(-1, 0, weight = 1f)); return frame
        }
        val first = state.entries.first()
        val isFirst = entry.order.id == first.order.id
        val place = ui.text(entry.place, if (compact) 10 else 12, R.color.kq_place_text, 700, Gravity.CENTER).apply {
            background = ui.shape(R.color.paper, radius = 8); val p = ui.px(if (compact) 5 else 6); setPadding(ui.px(if (compact) 5 else 8), p, ui.px(if (compact) 5 else 8), p)
        }
        val title = ui.row(ui.text(entry.code, 22, R.color.ink, 900, lh = 1.12f).apply { letterSpacing = -0.022f }, place.also { it.layoutParams = ui.lp(-2, -2, start = if (compact) 4 else 8) })
        // Rank lives only in the list badge; the detail head repeats nothing (an off-order pick gets its "Ke urutan 1" button).
        val left = title
        val right: View = if (isFirst) pill("Lunas", R.color.paper, R.color.kq_ready_pill_text, null, radius = 8, padH = 8).apply { background = ui.shape(R.color.paper, R.color.kq_ready_bar, 8) }
        else ui.button("Ke urutan 1", 10, R.color.leaf, R.color.paper, radius = 10, padH = 12, padV = 10) { controller.select(first.order.id) }.apply { minimumHeight = ui.px(48); minimumWidth = ui.px(48) }
        val head = ui.row(left.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, right).apply {
            background = LayerDrawable(arrayOf(ui.shape(R.color.kq_detailhead_bg), ui.shape(R.color.kq_detailhead_line))).apply { setLayerInset(1, 0, ui.px(1000), 0, 0); setLayerHeight(1, 1); setLayerGravity(1, Gravity.BOTTOM); setLayerInset(1, 0, 0, 0, 0) }
            setPadding(ui.px(if (compact) 11 else 15), ui.px(6), ui.px(if (compact) 11 else 15), ui.px(6)); minimumHeight = ui.px(40)   // 6dp air: the 48dp "Ke urutan 1" keeps >=12px from the panel's top edge
        }
        val groups = ui.column().apply { setPadding(ui.px(if (compact) 11 else 15), 0, ui.px(if (compact) 11 else 15), ui.px(20)) }   // >=16dp under the last card so its buttons clear the footer line
        val addGroups = { entry.groups.forEach { groups.addView(group(entry, it), ui.lp(-1, -2, top = 4).apply { bottomMargin = ui.px(4) }) } }
        if (defer) deferred = deferred + addGroups else addGroups()
        // Light secondary: small text link-button (no outline), the 48dp hit area stays.
        val problem = ui.text("Catat masalah", 11, R.color.muted, 700, Gravity.CENTER).apply {
            paintFlags = paintFlags or android.graphics.Paint.UNDERLINE_TEXT_FLAG; setPadding(ui.px(10), 0, ui.px(10), 0); minimumHeight = ui.px(48)
            isClickable = true; isFocusable = true; contentDescription = "Catat masalah pesanan ${entry.code}"; setOnClickListener { controller.openProblem() }
        }
        val receiptAction = PrintJobRules.ticketAction(printState.jobs, entry.order.id, null)
        val blockedNotice = PrintStatus.blocked(actions.printer())
        val receiptBtn = PrintStatus.button(if (receiptAction == TicketAction.REPRINT) "CETAK ULANG struk" else "Cetak struk", blockedNotice, receiptAction == TicketAction.BUSY)
        // Printer not ready: the banner above carries the message and the "Pasangkan" link; the receipt button stays a plain, disabled secondary.
        val canPrint = receiptBtn.enabled && !receiptBtn.pair
        val receipt = ui.button(if (receiptBtn.pair) "Cetak struk" else receiptBtn.label, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 12, padH = 14, padV = 10) {
            if (canPrint) actions.receipt(entry.order.id, entry.order.code, "")
        }.apply { minimumHeight = ui.px(48); contentDescription = "Cetak struk pelanggan ${entry.code}"; isEnabled = canPrint; alpha = if (canPrint) 1f else .6f }
        // Printer not ready: ONE footer row. Left "Catat masalah", then a thin amber banner (message + small "Pasangkan" link) instead of the disabled print button.
        val banner: View? = blockedNotice?.let { n ->
            // One short line + a real 48dp button; the neutral card (not the status-chip yellow) keeps it from reading as a status.
            val short1 = n.text.substringBefore(". ").trimEnd('.')
            ui.row(ui.icon(R.drawable.ic_alert, R.color.pos_attention_text, 16),
                ui.text(short1, 11, R.color.pos_attention_text, 700, lh = 1.2f).apply { maxLines = 2; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(0, -2, start = 6, weight = 1f) },
                *(if (!n.bluetoothFix) emptyArray() else arrayOf(ui.tall(ui.button(if (n.text.startsWith("Bluetooth mati")) "Nyalakan" else "Pasangkan", 11, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 10, padH = 12, padV = 0) { actions.openBluetoothSettings() }
                    .apply { contentDescription = "Buka pengaturan Bluetooth untuk printer"; layoutParams = ui.lp(-2, ui.px(34)) }, minWidth = 48).also { it.layoutParams = ui.lp(-2, ui.px(48), start = 6) }))).apply { background = ui.shape(R.color.pos_attention_bg, radius = 10); setPadding(ui.px(10), ui.px(2), ui.px(6), ui.px(2)); gravity = Gravity.CENTER_VERTICAL }
        }
        val foot = ui.row(problem, *(if (banner != null) arrayOf(banner.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }) else arrayOf(ui.spacer(), receipt.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }))).apply {
            background = ui.shape(R.color.paper); setPadding(ui.px(if (compact) 11 else 15), ui.px(4), ui.px(if (compact) 11 else 15), ui.px(8))
        }
        frame.addView(head, ui.lp(-1, -2))
        frame.addView(innerScroll("detail:${entry.order.id}", groups), ui.lp(-1, 0, weight = 1f))
        frame.addView(View(activity).apply { setBackgroundColor(ui.color(R.color.kq_group_line)) }, ui.lp(-1, 1))
        if (defer) { val ph = View(activity); frame.addView(ph, ui.lp(-1, ui.px(62))); deferred = listOf({ frame.removeView(ph); frame.addView(foot, ui.lp(-1, -2)) }) + deferred } else frame.addView(foot, ui.lp(-1, -2))
        return frame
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
            if (!g.delivered && !g.done) {
                val can = item.made < item.quantity
                line.addView(ui.text("dibuat ${item.made}/${item.quantity}", 12, R.color.ink, 800, Gravity.CENTER).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
                // One main action per group: a single unit has only "Selesai dibuat" (header). With several units, this outline button records ONE more ("Tandai 1").
                if (g.progress.totalQty > 1) line.addView(ui.text(if (can) "Tandai 1" else "Lengkap", 11, if (can) R.color.pos_outline_text else R.color.muted, 800, Gravity.CENTER).apply {
                    background = ui.shape(R.color.paper, if (can) R.color.pos_outline_line else R.color.kq_row_line, 13); isEnabled = can; isClickable = can; isFocusable = can
                    contentDescription = if (can) "Tandai satu ${item.name} dibuat, sudah ${item.made} dari ${item.quantity}" else "${item.name} sudah dibuat semua"
                    setOnClickListener { controller.make(entry.order.id, g.progress.groupId) }
                    setPadding(ui.px(10), 0, ui.px(10), 0); layoutParams = ui.lp(-2, ui.px(48), start = 4)
                })
            }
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

    // ---------- dock

    /** One surface on top: 24dp header (title, page, outline shortcuts with counts, refresh) and one 27dp line per direct order. */
    private fun dock(state: QueueState, defer: Boolean = false): View {
        // ponytail: 24-27dp visual rows (brief: <=72px) -> the whole row is the tap target, wider than 48dp; header chips are 24dp tall.
        // Count 0 = dim (muted text, hairline, no fill); count > 0 = loud (soft fill, leaf stroke, ink text).
        fun quiet(label: String, desc: String, count: Int?, click: () -> Unit) = ui.text(label, 11, if (QueueRules.dim(count)) R.color.muted else R.color.kq_sel_ident, if (QueueRules.dim(count)) 600 else 900, Gravity.CENTER).apply {
            background = if (QueueRules.dim(count)) ui.shape(R.color.kq_dock_bg, R.color.kq_dock_line, 12) else ui.shape(R.color.soft, R.color.leaf, 12, 1.5f); setPadding(ui.px(10), 0, ui.px(10), 0)
            isClickable = true; isFocusable = true; contentDescription = desc; setOnClickListener { click() }; layoutParams = ui.lp(-2, ui.px(22), start = 6)
        }
        val per = WorkQueueController.DOCK_PAGE
        val many = state.incoming.size > per
        val page = if (!many) null else ui.text("${state.dockPage * per + 1} dari ${state.incoming.size}", 11, R.color.muted, 700).also { it.layoutParams = ui.lp(-2, -2, start = 10) }
        fun small(icon: Int, desc: String, click: () -> Unit, on: Boolean = true) = ui.row(ui.icon(icon, R.color.leaf, 16), gravity = Gravity.CENTER).apply {
            alpha = if (on) 1f else 0.35f; isClickable = on; isFocusable = on; contentDescription = desc; layoutParams = ui.lp(ui.px(28), ui.px(24)); if (on) setOnClickListener { click() }
        }
        val head = ui.row(ui.text(QueueRules.directLabel(state.incoming.size), 14, R.color.ink, 900), *listOfNotNull(page).toTypedArray(),
            *(if (!many) emptyArray() else arrayOf(
                small(R.drawable.ic_chevron_left, "Pesanan meja sebelumnya", { controller.page(-1, false) }, state.dockPage > 0),
                small(R.drawable.ic_chevron_right, "Pesanan meja berikutnya", { controller.page(1, false) }, state.dockPage < WorkQueueController.lastPage(state.incoming.size)))),
            ui.spacer(),
            quiet("Reserve (${state.reserves.size})", "Daftar reserve, ${state.reserves.size} pesanan", state.reserves.size) { controller.openReserveRows() },
            quiet("Pembayaran terlambat" + (state.lateCount?.let { " ($it)" } ?: ""), "Pesanan kedaluwarsa atau batal: terima pembayaran terlambat", state.lateCount) { controller.openClosedList() },
            small(R.drawable.ic_refresh_cw, "Segarkan antrean", { controller.refresh(true) }).also { it.layoutParams = ui.lp(ui.px(28), ui.px(24), start = 4) },
            gravity = Gravity.CENTER_VERTICAL)
        val rows = state.incoming.drop(state.dockPage * per).take(per).map { directRow(it) }
        val list = if (rows.isEmpty()) listOf(ui.text("Belum ada pesanan masuk", 12, R.color.muted, 700).also { it.layoutParams = ui.lp(-1, ui.px(27)); it.gravity = Gravity.CENTER_VERTICAL })
            else rows.flatMap { r -> listOf(View(activity).apply { setBackgroundColor(ui.color(R.color.kq_dock_divider)) }.also { it.layoutParams = ui.lp(-1, 1) }, r.also { it.layoutParams = ui.lp(-1, ui.px(48)) }) }
        return ui.column(head.also { it.layoutParams = ui.lp(-1, ui.px(24)) }, *list.toTypedArray()).apply {
            background = ui.shape(R.color.kq_dock_bg, R.color.kq_dock_line, 12); setPadding(ui.px(12), ui.px(3), ui.px(12), ui.px(1))
        }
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
        val handoff = state.handoff
        if (handoff != null && handoffDialog == null) handoffDialog = handoffDialog(handoff, state.handoffGroup.orEmpty()).also { it.show() }
        if (handoff == null) { handoffDialog?.dismiss(); handoffDialog = null }
        val finish = state.finish
        if (finish != null && finishDialog == null) finishDialog = finishDialog(finish, state.finishGroup.orEmpty()).also { it.show() }
        if (finish == null) { finishDialog?.dismiss(); finishDialog = null }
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
    private fun confirmFooter(onCancel: () -> Unit, cancel: String, ok: String, onOk: () -> Unit): View =
        ui.row(ui.spacer(), outline(cancel, onCancel), primary(ok, onOk), gravity = Gravity.END or Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }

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

    /** Scroll area nested in the page scroller: claims the gesture at DOWN (rows consume it first) so the list moves, not the page. */
    private fun innerScroll(key: String, content: View, range: android.widget.TextView? = null, total: Int = 0, prev: View? = null, next: View? = null): ScrollView = object : ScrollView(activity) {
        /** Whole-row pager: moves by the number of rows seen whole (ponytail: jump, no animation; add smoothScrollTo if wanted). */
        private fun page(delta: Int) {
            val list = getChildAt(0) as? ViewGroup ?: return
            val rows = (0 until list.childCount).map { list.getChildAt(it) }
            val whole = rows.indices.filter { rows[it].top >= scrollY + list.paddingTop - 2 && rows[it].bottom <= scrollY + height + 2 }
            val first = QueueRules.pageFirst(whole.firstOrNull() ?: 0, maxOf(whole.size, perPage), rows.size, delta)
            scrollTo(0, (rows[first].top - (rows[first].layoutParams as ViewGroup.MarginLayoutParams).topMargin).coerceAtLeast(0))  // include the row margin: the row above ends exactly at the edge
        }
        private var perPage = 0
        private fun arrow(v: View?, on: Boolean) { v ?: return; v.alpha = if (on) 1f else 0.35f; v.isEnabled = on; v.isClickable = on }
        init { prev?.setOnClickListener { page(-1) }; next?.setOnClickListener { page(1) } }
        private fun hint() {
            if (prev != null || next != null) { arrow(prev, canScrollVertically(-1)); arrow(next, canScrollVertically(1)) }
            val list = getChildAt(0) as? ViewGroup ?: return
            if (range == null || height == 0 || list.childCount == 0) return
            val top = scrollY; val bottom = scrollY + height
            val rows = (0 until list.childCount).map { list.getChildAt(it) }
            // Only rows seen whole count, so "1–3 dari 9" never claims the half-cut row.
            val whole = rows.indices.filter { rows[it].top >= top + list.paddingTop - 2 && rows[it].bottom <= bottom + 2 }
            // One source: the header count (state.entries.size) is the total; rows built so far (deferred build, skeleton) never redefine it.
            val text = if (rows.size < total) "" else QueueRules.rangeLabel((whole.firstOrNull() ?: 0) + 1, (whole.lastOrNull() ?: 0) + 1, total)
            val shown = text.ifEmpty { RANGE_IDLE }
            if (range.text.toString() != shown) range.text = shown
        }
        // Snap the viewport to whole rows (+16dp air): a list that overflows never ends in a clipped row or a sliver of the next one.
        override fun onMeasure(w: Int, h: Int) {
            super.onMeasure(w, h)
            val list = getChildAt(0) as? ViewGroup ?: return
            if (range == null || list.childCount < 2 || list.measuredHeight <= measuredHeight) return
            // The air below the last whole row is the next row's own top margin, so the next row starts exactly at the viewport edge (never a sliver).
            var end = list.paddingTop; var fit = end; var air = 0; var n = 0
            for (i in 0 until list.childCount) {
                val c = list.getChildAt(i); val m = c.layoutParams as ViewGroup.MarginLayoutParams
                end += m.topMargin + c.measuredHeight
                val next = (list.getChildAt(i + 1)?.layoutParams as? ViewGroup.MarginLayoutParams)?.topMargin ?: 0
                if (end + next <= measuredHeight) { fit = end; air = next; n = i + 1 } else break
            }
            perPage = n
            if (fit > list.paddingTop) setMeasuredDimension(measuredWidth, fit + air)
            // Tail room so the last page also starts on a whole row (rows left + empty space), instead of stopping with a cut row on top.
            if (prev != null && perPage > 0) {
                val rest = (list.childCount - 1) / perPage * perPage
                var tail = 0; for (i in rest until list.childCount) { val c = list.getChildAt(i); tail += (c.layoutParams as ViewGroup.MarginLayoutParams).topMargin + c.measuredHeight }
                val pad = (measuredHeight - tail).coerceAtLeast(list.paddingBottom)
                if (pad != list.paddingBottom && rest > 0) list.setPadding(list.paddingLeft, list.paddingTop, list.paddingRight, pad)
            }
        }
        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) { super.onLayout(changed, l, t, r, b); post { hint() } }  // every layout: deferred rows arrive after the first one
        override fun onScrollChanged(l: Int, t: Int, ol: Int, ot: Int) { super.onScrollChanged(l, t, ol, ot); if (height > 0) scrolls[key] = t; hint() }
        override fun dispatchTouchEvent(e: android.view.MotionEvent): Boolean {
            if (e.actionMasked == android.view.MotionEvent.ACTION_DOWN && (canScrollVertically(1) || canScrollVertically(-1))) parent.requestDisallowInterceptTouchEvent(true)
            return super.dispatchTouchEvent(e)
        }
    }.apply { isVerticalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER
        // Fading edge = scroll affordance the mockup shows with overflow (no scrollbar in design).
        isVerticalFadingEdgeEnabled = range == null; setFadingEdgeLength(ui.px(26))
        addView(content); post { scrollTo(0, scrolls[key] ?: 0) } }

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

    private fun pagerButton(icon: Int, label: String) = ui.row(ui.icon(icon, R.color.ink, 24), gravity = Gravity.CENTER).apply {
        minimumWidth = ui.px(48); minimumHeight = ui.px(48); contentDescription = label; isFocusable = true
        layoutParams = ui.lp(ui.px(48), ui.px(48), start = 2)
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

    private companion object { const val POLL_MS = 5000L; const val RANGE_IDLE = "Pesanan sedang berjalan" }
}

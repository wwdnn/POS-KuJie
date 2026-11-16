package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.thekujie.pos.R
import com.thekujie.pos.application.HistoryController
import com.thekujie.pos.application.HistoryDetail
import com.thekujie.pos.application.HistoryState
import com.thekujie.pos.application.PrintActions
import com.thekujie.pos.domain.HistoryRules
import com.thekujie.pos.domain.HistoryTone
import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.Transaction

/** Riwayat page, 1:1 with mockup `.kh-*`: heading with search, tabs, transaction table, detail and refund dialogs. */
class HistoryPanel(
    private val activity: Activity, private val controller: HistoryController, private val host: FrameLayout, private val actions: PrintActions,
    private val printJobs: () -> List<PrintJob> = { emptyList() },
    private val isAdmin: () -> Boolean = { false },
    private val photoOf: (String) -> String = { "" },
) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val search = EditText(activity)
    private var built = false
    private var rows: ScrollView? = null
    private var titleBlock: View? = null
    private var toolbarView: View? = null
    private var headerView: View? = null
    private var typing = false

    /** Keyboard up leaves ~100dp: keep only the search box and the result rows so matches show without pressing Enter. */
    private fun applyTyping() {
        val gone = if (typing) View.GONE else View.VISIBLE
        titleBlock?.visibility = gone; toolbarView?.visibility = gone; headerView?.visibility = gone
        dynamic.setPadding(dynamic.paddingLeft, ui.px(if (typing) 4 else 10), dynamic.paddingRight, ui.px(if (typing) 4 else if (compact) 15 else 22))
    }
    private var compact = false
    private var dialog: Dialog? = null
    private var refundDialog: Dialog? = null
    private var issueDialog: Dialog? = null
    private var followDialog: Dialog? = null
    private var lastAction = 0
    private var correctionKind = "note"
    private var lastIssue = 0
    private var shown: HistoryDetail? = null
    private var drawn = FIRST_ROWS
    private var error: TextView? = null
    private var lastDone = 0
    private var lastMessage = ""

    // Refund dialog draft.
    private var method = "cash"
    private var moneyReturned = false

    fun start() = controller.load()
    private var cancelSearch = {}
    fun stop() { cancelSearch(); dismiss() }
    fun dismiss() { issueDialog?.dismiss(); issueDialog = null; refundDialog?.dismiss(); dialog?.dismiss(); refundDialog = null; dialog = null; shown = null; followDialog?.dismiss(); followDialog = null }

    fun render(state: HistoryState) {
        if (!built) build()
        compact = activity.resources.displayMetrics.let { it.widthPixels / it.density } <= 900f
        if (state.done != lastDone) { lastDone = state.done; dismiss() }
        if (state.issueDone != lastIssue) { lastIssue = state.issueDone; issueDialog?.dismiss(); issueDialog = null }
        if (state.actionDone != lastAction) { lastAction = state.actionDone; followDialog?.dismiss(); followDialog = null }
        error?.text = state.error
        if (state.message.isNotEmpty() && state.message != lastMessage) { PosToast.show(activity, state.message); controller.clearMessage() }
        lastMessage = state.message
        val keepY = rows?.scrollY ?: 0
        search.keepFocusAcross {
            dynamic.removeAllViews()
            dynamic.addView(heading(), ui.lp(-1, -2))
            dynamic.addView(table(state), ui.lp(-1, 0, top = 8, weight = 1f))
            rows?.post { rows?.scrollY = keepY }
            applyTyping()
        }
        val detail = state.detail
        if (detail == null) { if (shown != null) dismiss() } else if (detail !== shown) { shown = detail; showDetail(detail) }
    }

    private fun build() {
        built = true
        val side = if (activity.resources.displayMetrics.let { it.widthPixels / it.density } <= 900f) 15 else 22
        host.removeAllViews()
        // Heading + toolbar stay fixed; only the rows scroll (see table()).
        host.addOnLayoutChangeListener { _, _, t, _, b, _, _, _, _ ->
            val now = (b - t) < ui.px(150)
            if (now != typing) { typing = now; applyTyping() }
        }
        host.addView(dynamic.apply { setPadding(ui.px(side), ui.px(10), ui.px(side + 16), ui.px(side)) }, FrameLayout.LayoutParams(-1, -1))
    }

    // ---------- page

    private fun heading(): View {
        val icon = ui.icon(R.drawable.ic_history, R.color.leaf, 21).apply { background = ui.shape(R.color.kh_icon_bg, radius = 13); setPadding(ui.px(11), ui.px(11), ui.px(11), ui.px(11)); layoutParams = ui.lp(ui.px(43), ui.px(43)) }
        val title = ui.column(ui.text("Riwayat", 24, R.color.ink, 900, lh = 1.2f), ui.text(HistoryRules.today(), 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 4) })
        titleBlock = ui.row(icon, title.also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) })   // weight, not wrap: wrap collapsed the column to the date's width and cut the title
        return ui.row(titleBlock!!.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, searchBox().also { it.layoutParams = ui.lp(ui.px(if (compact) 250 else 330), ui.px(48), start = 12) })
    }

    private fun searchBox(): View {
        search.apply {
            if (text.toString() != controller.state.query) setText(controller.state.query)
            hint = "Cari nomor transaksi atau meja"; contentDescription = "Cari riwayat"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
            textSize = ui.sp(12); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.muted)); inputType = InputType.TYPE_CLASS_TEXT
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH
            setOnEditorActionListener { v, _, _ -> v.clearFocus(); (activity.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
            if (tag == null) { tag = true; cancelSearch = onDebouncedTextChange(SEARCH_DELAY_MS, controller::search) }
            (parent as? android.view.ViewGroup)?.removeView(this)
        }
        return ui.row(ui.icon(R.drawable.ic_search, R.color.ink, 15), search.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.ks_btn_line, 14); setPadding(ui.px(12), 0, ui.px(12), 0); ui.focusOnTap(this, search)
        }
    }

    private fun table(state: HistoryState): View {
        fun tab(label: String, on: Boolean, refund: Boolean, badge: Int?, pick: () -> Unit): View {
            val fg = if (refund) R.color.kh_refund_tab else if (on) R.color.kh_tab_on_text else R.color.kh_tab_text
            val row = ui.row(*listOfNotNull(
                if (refund) ui.icon(R.drawable.ic_undo, fg, 15) else null,
                ui.text(label, 12, fg, 600).also { it.layoutParams = ui.lp(-2, -2, start = if (refund) 6 else 0) },
                badge?.takeIf { it > 0 }?.let { ui.text("$it", 11, R.color.kh_refund_tab, 600, Gravity.CENTER).apply { background = ui.shape(R.color.kh_badge_bg, radius = 6); minWidth = ui.px(21); minHeight = ui.px(21) }.also { v -> v.layoutParams = ui.lp(-2, -2, start = 6) } },
            ).toTypedArray(), gravity = Gravity.CENTER)
            return row.apply {
                background = if (on) ui.shape(if (refund) R.color.kh_refund_tab_on else R.color.kh_tab_on, R.color.ks_btn_line, 10) else ui.shape(R.color.paper, radius = 10)
                setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)); minimumHeight = ui.px(48); isClickable = true; setOnClickListener { pick() }
            }
        }
        val toolbar = ui.row(
            tab("Semua transaksi", !state.refundOnly, false, null) { controller.filter(false) }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
            tab("Refund menunggu", state.refundOnly, true, state.pending) { controller.filter(true) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 6) },
            ui.spacer(), ui.text("${state.rows.size} transaksi", 11, R.color.muted),
        ).apply { setPadding(ui.px(15), ui.px(3), ui.px(15), ui.px(3)) }
        val list = ui.column().apply { background = ui.shape(R.color.paper) }
        if (state.rows.isEmpty() && !state.loaded) list.addView(ui.skeleton(5).also { it.setPadding(ui.px(12), ui.px(12), ui.px(12), 0) }) else if (state.rows.isEmpty()) list.addView(empty(state)) else state.rows.take(drawn).forEach { list.addView(row(it), ui.lp(-1, -2)) }
        // Build only the first rows (a screen shows ~4); the rest of the fetched page is drawn on demand.
        if (state.nextCursor != null || state.rows.size > drawn) list.addView(ui.tall(ui.text(if (state.loadingMore) "Memuat…" else "Muat lagi", 12, R.color.leaf, 800, Gravity.CENTER).apply { setOnClickListener { if (state.rows.size > drawn) { drawn += FIRST_ROWS; render(controller.state) } else controller.more() }; layoutParams = ui.lp(-1, ui.px(48)) }, fillWidth = true), ui.lp(-1, -2))
        val scroll = ScrollView(activity).apply { isVerticalScrollBarEnabled = false; addView(list) }
        rows = scroll
        toolbarView = toolbar; headerView = headerRow()
        return ui.column(toolbar, headerView!!, scroll.also { it.layoutParams = LinearLayout.LayoutParams(-1, 0, 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.kh_box_line, 17); clipChildren = true; outlineProvider = ui.roundOutline(17); clipToOutline = true
        }
    }

    private fun cell(view: View, weight: Float, width: Int = 0) = view.also { it.layoutParams = LinearLayout.LayoutParams(if (weight > 0f) 0 else ui.px(width), -2, weight) }

    private fun th(label: String, end: Boolean = false) = ui.text(label, 11, R.color.kh_th_text, 600, if (end) Gravity.END else Gravity.START).apply { setPadding(ui.px(if (compact) 10 else 14), ui.px(8), ui.px(if (compact) 10 else 14), ui.px(8)) }

    private fun headerRow(): View = ui.row(
        cell(th("Transaksi"), 22f), cell(th("Pesanan"), 17f), cell(th("Pembayaran"), 16f), cell(th("Status"), 23f), cell(th("Total", true), 22f), cell(th(""), 0f, 40),
    ).apply { background = ui.shape(R.color.kh_th_bg) }

    private fun methodView(t: Transaction, size: Int = 12, color: Int = R.color.kh_method) = ui.row(
        ui.icon(if (t.method == "cash") R.drawable.ic_banknote else R.drawable.ic_scan_line, R.color.kh_method_icon, 16),
        ui.text(HistoryRules.method(t), size, color).also { it.layoutParams = ui.lp(-2, -2, start = 7) },
    )

    private fun statusChip(t: Transaction): View {
        val s = HistoryRules.status(t)
        val (bg, fg) = when (s.tone) { HistoryTone.SUCCESS -> R.color.kh_ok_bg to R.color.kh_ok_text; HistoryTone.ATTENTION -> R.color.kh_att_bg to R.color.kh_att_text; HistoryTone.INFO -> R.color.kh_info_bg to R.color.kh_info_text }
        val icon = when (s.icon) { "clock" -> R.drawable.ic_clock; "undo" -> R.drawable.ic_undo; "check" -> R.drawable.ic_check_circle; else -> R.drawable.ic_receipt_text }
        return ui.row(ui.icon(icon, fg, 14), ui.text(s.label, if (compact) 10 else 11, fg, 700).also { it.layoutParams = ui.lp(-2, -2, start = 5) })
            .apply { background = ui.shape(bg, radius = 8); setPadding(ui.px(if (compact) 6 else 9), ui.px(if (compact) 6 else 7), ui.px(if (compact) 6 else 9), ui.px(if (compact) 6 else 7)) }
    }

    private fun row(t: Transaction): View {
        val pad = if (compact) 10 else 14
        val vpad = if (activity.resources.displayMetrics.let { it.heightPixels / it.density } <= 420f) 11 else 17
        fun td(vararg v: View) = ui.column(*v).apply { setPadding(ui.px(pad), ui.px(vpad), ui.px(pad), ui.px(vpad)); gravity = Gravity.CENTER_VERTICAL }
        fun small(text: String) = ui.text(text, 11, R.color.kh_small).also { it.layoutParams = ui.lp(-2, -2, top = 6) }
        val open = ui.icon(R.drawable.ic_chevron_right, R.color.kh_open_icon, 16).apply { background = ui.shape(R.color.kh_open_bg, R.color.ks_btn_line, 9); setPadding(ui.px(8), ui.px(13), ui.px(8), ui.px(13)); layoutParams = ui.lp(ui.px(32), ui.px(42)) }
        val line = ui.row(
            cell(td(ui.text(t.code, if (compact) 12 else 14, R.color.kh_recordid, 800), small("${HistoryRules.date(t)} · ${HistoryRules.time(t)} WIB")), 22f),
            cell(td(ui.text(HistoryRules.place(t), 13, R.color.ink, 600), small(HistoryRules.queue(t))), 17f),
            cell(td(methodView(t)), 16f),
            cell(td(*listOfNotNull(statusChip(t).also { it.layoutParams = ui.lp(-2, -2) }, if (HistoryRules.refundWaiting(t)) ui.money(ui.rupiah(t.refundPendingRp), 11, R.color.kh_att_text, 600).also { it.layoutParams = ui.lp(-2, -2, top = 5) } else null).toTypedArray()), 23f),
            cell(td(ui.money(ui.rupiah(t.totalRp), if (compact) 15 else 17, R.color.ink, 800, Gravity.END).also { it.layoutParams = ui.lp(-1, -2) }), 22f),
            cell(ui.column(open).apply { gravity = Gravity.CENTER; setPadding(0, 0, ui.px(7), 0) }, 0f, 40),
        ).apply { minimumHeight = ui.px(if (vpad < 17) 50 else 81); isClickable = true; setOnClickListener { controller.open(t) }; contentDescription = "Lihat transaksi ${t.code}, ${ui.rupiah(t.totalRp)}" }
        return ui.column(line, View(activity).apply { setBackgroundColor(ui.color(R.color.kh_td_line)); layoutParams = ui.lp(-1, 1) })
    }

    private fun empty(state: HistoryState): View {
        val q = state.query.isNotBlank()
        return ui.emptyState(if (q) R.drawable.ic_search else if (state.refundOnly) R.drawable.ic_check_circle else R.drawable.ic_receipt_text,
            if (q) "Transaksi tidak ditemukan" else if (state.refundOnly) "Tidak ada refund menunggu" else "Belum ada transaksi",
            if (q) "Coba nomor transaksi atau meja lainnya." else if (state.refundOnly) "Semua pengembalian sudah tertangani." else "Pesanan yang sudah dibayar akan tampil di sini.",170)
    }

    // ---------- dialogs

    private fun show(content: View, widthDp: Int, pinned: View? = null) { val old = dialog; dialog = null; old?.dismiss(); dialog = ui.dialog(content, widthDp, pinned = pinned).also { it.setOnDismissListener { d -> if (d === dialog && controller.state.detail != null && refundDialog == null) controller.close() }; it.show() } }

    private fun titleOf(text: String, size: Int = 22) = ui.text(text, size, R.color.ink, 900, lh = 1.2f)

    private fun soon(text: String) = PosToast.show(activity, text)
    private fun field(hintText: String, description: String, lines: Int = 1) = EditText(activity).apply {
        hint = hintText; contentDescription = description; includeFontPadding = false
        if (lines == 1) setSingleLine() else { minLines = lines; gravity = Gravity.TOP }
        textSize = ui.sp(16); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
        background = ui.shape(R.color.paper, R.color.line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        inputType = InputType.TYPE_CLASS_TEXT or (if (lines > 1) InputType.TYPE_TEXT_FLAG_MULTI_LINE else 0); imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    private fun showDetail(d: HistoryDetail) {
        val t = d.row
        val wide = activity.resources.displayMetrics.let { minOf(780f, it.widthPixels / it.density * 0.94f) } >= 600f
        fun pad(v: View, l: Int, tp: Int, r: Int, b: Int) = v.also { it.setPadding(ui.px(l), ui.px(tp), ui.px(r), ui.px(b)) }
        fun divider(color: Int) = View(activity).apply { setBackgroundColor(ui.color(color)); layoutParams = ui.lp(-1, 1) }
        val header = pad(ui.modalHeader(titleOf("Detail transaksi", 20)) { controller.close() }, 22, 17, 14, 13)
        val identity = pad(ui.row(
            ui.column(ui.text("Nomor transaksi", 10, R.color.cash_row_label),
                ui.text(t.code, 25, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
                ui.text("${HistoryRules.date(t)} · ${HistoryRules.time(t)} WIB", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-2, -2, top = 4) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            statusChip(t).also { it.layoutParams = ui.lp(-2, -2, start = 14) },
        ).apply { setBackgroundColor(ui.color(R.color.kh_th_bg)) }, 22, 17, 22, 17)

        val lines = ui.column()
        val order = d.order
        if (order == null) lines.addView(ui.text("Memuat pesanan…", 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 15) })
        order?.items?.forEach { i ->
            val note = (i.options.map { it.name } + listOfNotNull(i.notes.takeIf { it.isNotBlank() })).joinToString(" · ")
            lines.addView(ui.column(
                ui.row(
                    ui.photoTile(photoOf(i.menuId), i.name, 40, 40, 10).also { it.layoutParams = ui.lp(ui.px(40), ui.px(40)) },
                    ui.text("${i.quantity}×", 12, R.color.kh_qty_text, 700, Gravity.CENTER).apply { background = ui.shape(R.color.kh_qty_bg, radius = 7); minWidth = ui.px(28); minHeight = ui.px(27); layoutParams = ui.lp(-2, -2, start = 9) },
                    ui.column(*listOfNotNull(ui.text(i.name, 12, R.color.ink, 700, lh = 1.4f), if (note.isEmpty()) null else ui.text(note, 11, R.color.kh_small, lh = 1.5f).also { it.layoutParams = ui.lp(-1, -2, top = 5) }).toTypedArray())
                        .also { it.layoutParams = ui.lp(0, -2, start = 9, weight = 1f); it.setPadding(0, ui.px(4), 0, 0) },
                    ui.money(ui.rupiah(i.lineTotalRp), 12, R.color.ink, 800).also { it.layoutParams = ui.lp(-2, -2, start = 9) },
                    gravity = Gravity.TOP,
                ).apply { setPadding(0, ui.px(15), 0, ui.px(15)) }, divider(R.color.kh_item_div)))
        }
        val adjustment = t.totalRp - (order?.items?.sumOf { it.lineTotalRp } ?: t.totalRp)
        val orderCard = ui.column(
            ui.row(ui.text("Pesanan", 14, R.color.ink, 800), ui.spacer(), ui.text("${HistoryRules.queue(t)} · ${HistoryRules.place(t)}", 11, R.color.kh_small)).apply { setPadding(0, 0, 0, ui.px(13)) },
            divider(R.color.kh_div), lines,
            *(if (adjustment != 0L) arrayOf<View>(ui.row(ui.text("Biaya & pembulatan", 11, R.color.kh_small), ui.spacer(), ui.money(ui.rupiah(adjustment), 11, R.color.kh_small, 800)).apply { setPadding(0, ui.px(12), 0, ui.px(12)) }) else emptyArray()),
        )

        val totalBox = ui.column(
            ui.text("Total transaksi", 12, R.color.kh_total_text),
            ui.money(ui.rupiah(t.totalRp), 30, R.color.ink, 800, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 8) },
            methodView(t, 11, R.color.cash_hero_sub).also { it.layoutParams = ui.lp(-2, -2, top = 12) },
        ).apply { background = ui.shape(R.color.kh_total_bg, R.color.kh_total_line, 13); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)) }
        val refunded = t.refundPendingRp > 0 || t.refundDoneRp > 0
        val waiting = t.refundPendingRp > 0
        val reason = d.refunds.firstOrNull { it.status == if (waiting) "pending_return" else "done" }?.reason.orEmpty().ifBlank { "Pengembalian selisih" }
        val side = ui.column(totalBox)
        if (refunded) {
            val fg = if (waiting) R.color.kh_att_text else R.color.kh_refdone_text
            side.addView(ui.column(
                ui.row(ui.icon(R.drawable.ic_undo, fg, 14), ui.text(if (waiting) "Perlu dikembalikan" else "Sudah dikembalikan", 11, fg).also { it.layoutParams = ui.lp(-2, -2, start = 6) }),
                ui.money(ui.rupiah(if (waiting) t.refundPendingRp else t.refundDoneRp), 23, fg, 800, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 8) },
                ui.text("Alasan refund", 11, fg, 600).also { it.layoutParams = ui.lp(-2, -2, top = 9) },
                ui.text(reason, 11, R.color.kh_ref_reason, 400, lh = 1.6f).also { it.layoutParams = ui.lp(-1, -2, top = 4) },
            ).apply {
                background = ui.shape(if (waiting) R.color.kh_refbox_bg else R.color.kh_refdone_bg, if (waiting) R.color.kh_refbox_line else R.color.kh_refdone_line, 12); setPadding(ui.px(13), ui.px(13), ui.px(13), ui.px(13))
            }, ui.lp(-1, -2, top = 12))
        } else side.addView(ui.row(ui.icon(R.drawable.ic_check_circle, R.color.leaf, 15), ui.text("Pembayaran tercatat", 11, R.color.leaf).also { it.layoutParams = ui.lp(-2, -2, start = 6) }).apply { setPadding(ui.px(3), ui.px(13), ui.px(3), ui.px(13)) })
        side.addView(ui.row(ui.icon(R.drawable.ic_printer, R.color.kh_small, 14), ui.text(HistoryRules.printLabel(printJobs(), t.orderId), 11, R.color.kh_small).also { it.layoutParams = ui.lp(0, -2, start = 6, weight = 1f) }).apply { setPadding(ui.px(3), ui.px(4), ui.px(3), ui.px(4)) })

        val grid: View = if (wide) ui.row(orderCard.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, side.also { it.layoutParams = ui.lp(ui.px(245), -2, start = 18) }, gravity = Gravity.TOP)
        else ui.column(orderCard, side.also { it.layoutParams = ui.lp(-1, -2, top = 14) })
        pad(grid, 22, 18, 22, 0)
        val follow = followUp(d)

        // Footer: every action right-aligned, main action rightmost, like every other popup.
        fun foot(label: String, filled: Boolean, onClick: () -> Unit) = ui.button(label, 12, if (filled) R.color.paper else R.color.pos_outline_text, if (filled) R.color.leaf else R.color.paper,
            if (filled) null else R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { onClick() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }
        val problem = ui.tall(ui.row(ui.icon(R.drawable.ic_flag, R.color.kh_problem, 14), ui.text("Catat masalah", 11, R.color.kh_problem).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            setPadding(ui.px(6), ui.px(6), ui.px(6), ui.px(6)); setOnClickListener { openIssue() }; contentDescription = "Catat masalah"
        }, min = 48, minWidth = 48)
        val blocked = com.thekujie.pos.application.PrintStatus.blocked(actions.printer())
        val reprint = com.thekujie.pos.application.PrintStatus.button("Cetak ulang struk", blocked, order == null)
        val reprintBtn = foot(if (order == null) "Memuat pesanan…" else reprint.label, !waiting) {
            if (order == null) soon("Pesanan masih dimuat.")
            else if (reprint.pair) actions.openBluetoothSettings()
            else actions.reprintReceipt(t.orderId, order, "${HistoryRules.date(t)} ${HistoryRules.time(t)} WIB")
        }.apply { isEnabled = order != null && reprint.enabled; alpha = if (isEnabled) 1f else .6f; contentDescription = if (reprint.pair) "Pasangkan printer di pengaturan Bluetooth" else "Cetak ulang struk ${t.code}" }
        val actionRow = ui.row(
            reprintBtn,
            *(if (waiting) arrayOf(foot("Catat pengembalian", true) { openRefund(d) }) else emptyArray()),
        )
        val note: View = if (blocked == null) ui.spacer() else ui.text(blocked.text, 10, R.color.pos_red_text, 700, Gravity.END or Gravity.CENTER_VERTICAL).apply { maxLines = 3; layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }
        val footer = pad(ui.row(problem, note, actionRow), 22, 15, 22, 15)
        show(ui.column(header, divider(R.color.kh_head_div), identity, divider(R.color.kh_td_line), grid, follow, ui.column().apply { layoutParams = ui.lp(-1, ui.px(15)) }), 780,
            pinned = ui.column(divider(R.color.kh_foot_div), footer))
    }

    /** Records linked to the order (refunds, corrections) and the two follow-up actions; the order and its payments are never edited. */
    private fun followUp(d: HistoryDetail): View {
        fun act(label: String, onClick: () -> Unit) = ui.button(label, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { onClick() }
            .also { it.layoutParams = ui.lp(-2, ui.px(48), start = 0) }
        val records = d.refunds.map { "Refund ${ui.rupiah(it.amountRp)} · ${if (it.status == "pending_return") "menunggu" else "selesai"} · ${it.reason}" } +
            d.corrections.map { "Koreksi ${kindLabel(it.kind)}${if (it.amountRp > 0) " ${ui.rupiah(it.amountRp)}" else ""} · ${it.reason}" }
        val col = ui.column(
            ui.text("Tindak lanjut", 14, R.color.ink, 800),
            *(if (!d.loaded) arrayOf(ui.text("Memuat…", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 8) })
              else if (records.isEmpty()) arrayOf(ui.text("Belum ada refund atau koreksi.", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-2, -2, top = 8) })
              else records.map { r -> ui.text(r, 11, R.color.kh_ref_reason, 600, lh = 1.5f).also { it.layoutParams = ui.lp(-1, -2, top = 8) } as View }.toTypedArray()),
            ui.row(act("Pembayaran ganda") { openDouble() }, *(if (isAdmin()) arrayOf(act("Koreksi admin") { openCorrection() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }) else emptyArray())).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        )
        return col.also { it.setPadding(ui.px(22), ui.px(18), ui.px(22), 0) }
    }

    private fun kindLabel(kind: String) = when (kind) {
        "item_replacement_equal" -> "ganti setara"; "item_replacement_cheaper" -> "ganti lebih murah"; "item_replacement_pricier" -> "ganti lebih mahal"; else -> "catatan"
    }

    private fun followFooter(primary: String, onSave: () -> Unit) = ui.pin(ui.row(ui.spacer(),
        ui.button("Batal", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { followDialog?.dismiss(); followDialog = null }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
        ui.button(primary, 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { onSave() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
    ))

    private fun openDouble() {
        controller.resetDialog()
        val ref = field("Referensi transfer kedua", "Referensi pembayaran ganda")
        val amount = field("Nominal (Rp)", "Nominal pembayaran ganda").apply { inputType = InputType.TYPE_CLASS_NUMBER }
        val body = ui.card(
            ui.modalHeader(titleOf("Pembayaran ganda")) { followDialog?.dismiss(); followDialog = null },
            ui.text(controller.state.detail?.row?.code.orEmpty(), 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
            ui.text("Transfer kedua untuk pesanan yang sudah lunas. Seluruhnya dicatat sebagai refund menunggu pengembalian.", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            // Referensi | Nominal side by side: stacked at large font the Nominal field slides under the footer.
            ui.row(
                ui.column(ui.text("Referensi", 11, R.color.ink, 800), ref.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                ui.column(ui.text("Nominal", 11, R.color.ink, 800), amount.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) }).also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) },
                gravity = Gravity.TOP,
            ).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            ui.text("", 11, R.color.pos_red_text, 700).also { error = it; it.layoutParams = ui.lp(-1, -2, top = 8) },
            followFooter("Catat pembayaran ganda") { controller.linkDouble(ref.text.toString(), amount.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0L) }.also { it.layoutParams = ui.lp(-1, -2, top = 18) },
        )
        followDialog?.dismiss()
        followDialog = ui.dialog(body, 520).also { it.show() }
    }

    private fun openCorrection() {
        controller.resetDialog()
        val reason = field("Alasan koreksi (wajib)", "Alasan koreksi", if (ui.denseFor(5)) 1 else 3)
        val amount = field("Nominal selisih (Rp)", "Nominal koreksi").apply { inputType = InputType.TYPE_CLASS_NUMBER }
        val kinds = listOf("note" to "Catatan", "item_replacement_equal" to "Ganti setara", "item_replacement_cheaper" to "Ganti lebih murah", "item_replacement_pricier" to "Ganti lebih mahal")
        fun choice(id: String, label: String) = ui.text(label, 12, if (correctionKind == id) R.color.leaf else R.color.ink, 800, Gravity.CENTER).apply {
            background = ui.shape(if (correctionKind == id) R.color.cash_in_sel_bg else R.color.paper, if (correctionKind == id) R.color.cash_place_sel_line else R.color.cash_type_line, 10)
            minimumHeight = ui.px(48); isClickable = true
            setOnClickListener { correctionKind = id; openCorrection() }
        }
        val priced = correctionKind == "item_replacement_cheaper" || correctionKind == "item_replacement_pricier"
        val body = ui.card(
            ui.modalHeader(titleOf("Koreksi admin")) { followDialog?.dismiss(); followDialog = null },
            // Dense: code and note share one line (saves a row so Alasan stays above the fold).
            *(if (ui.denseFor(5)) arrayOf(ui.text(controller.state.detail?.row?.code.orEmpty() + " · Menambah record terkait; pesanan asal tidak diubah.", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-1, -2, top = 2) })
              else arrayOf(ui.text(controller.state.detail?.row?.code.orEmpty(), 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
                ui.text("Menambah record terkait. Pesanan dan pembayaran asal tidak diubah.", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-1, -2, top = 10) })),
            ui.text("Jenis", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            // Dense (big font or short screen, 5+ rows): the four kinds share one row so Alasan stays above the fold.
            if (ui.denseFor(5)) ui.row(*kinds.mapIndexed { i, k -> choice(k.first, k.second).also { it.layoutParams = ui.lp(0, ui.px(48), start = if (i == 0) 0 else 6, weight = 1f); it.setPadding(ui.px(4), 0, ui.px(4), 0); it.maxLines = 2 } }.toTypedArray()).also { it.layoutParams = ui.lp(-1, -2, top = 6) }
            else ui.column(
                ui.row(choice(kinds[0].first, kinds[0].second).also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, choice(kinds[1].first, kinds[1].second).also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) }).also { it.layoutParams = ui.lp(-1, -2, top = 6) },
                ui.row(choice(kinds[2].first, kinds[2].second).also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, choice(kinds[3].first, kinds[3].second).also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) }).also { it.layoutParams = ui.lp(-1, -2, top = 8) }).also { it.layoutParams = ui.lp(-1, -2) },
            ui.text("Alasan", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            reason.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            *(if (priced) arrayOf(ui.text("Nominal selisih", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 12) }, amount.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) }) else emptyArray()),
            ui.text("", 11, R.color.pos_red_text, 700).also { error = it; it.layoutParams = ui.lp(-1, -2, top = 8) },
            followFooter("Simpan koreksi") { controller.correct(reason.text.toString(), correctionKind, amount.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0L, isAdmin()) }.also { it.layoutParams = ui.lp(-1, -2, top = 18) },
        )
        followDialog?.dismiss()
        followDialog = ui.dialog(body, 520).also { it.show() }
    }

    private fun openRefund(d: HistoryDetail) {
        controller.resetDialog()
        val t = d.row
        val reference = EditText(activity).apply {
            hint = "Referensi transfer atau catatan penyerahan"; contentDescription = "Referensi"
            setSingleLine(); includeFontPadding = false; textSize = ui.sp(16); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
            background = ui.shape(R.color.paper, R.color.line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
            inputType = InputType.TYPE_CLASS_TEXT; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        }
        fun choice(id: String, label: String) = ui.text(label, 12, if (method == id) R.color.leaf else R.color.ink, 800, Gravity.CENTER).apply {
            background = ui.shape(if (method == id) R.color.cash_in_sel_bg else R.color.paper, if (method == id) R.color.cash_place_sel_line else R.color.cash_type_line, 10)
            minimumHeight = ui.px(48); isClickable = true; setOnClickListener { method = id; refundDialog?.dismiss(); refundDialog = null; openRefund(d) }
        }
        val returned = android.widget.CheckBox(activity).apply {
            text = "Uang sudah diterima pelanggan."; textSize = ui.sp(12); typeface = ui.font(600); setTextColor(ui.color(R.color.ink)); minimumHeight = ui.px(48)
            isChecked = moneyReturned; setOnCheckedChangeListener { _, on -> moneyReturned = on }
        }
        val body = ui.card(
            ui.modalHeader(titleOf("Kembalikan ${ui.rupiah(t.refundPendingRp)}")) { refundDialog?.dismiss(); refundDialog = null },
            ui.text(t.code, 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
            ui.text("Metode", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            ui.row(choice("cash", "Tunai").also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, choice("qris", "Transfer").also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) }).also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            ui.text(if (method == "cash") "Referensi / catatan (opsional)" else "Referensi transfer", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            reference.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            returned.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 12) },
            ui.text("", 11, R.color.pos_red_text, 700).also { error = it; it.layoutParams = ui.lp(-1, -2, top = 8) },
            ui.pin(ui.row(ui.spacer(),
                ui.button("Batal", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { refundDialog?.dismiss(); refundDialog = null }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
                ui.button("Selesaikan refund", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { if (!returned.isChecked) controller.showError("Konfirmasi setelah uang benar-benar dikembalikan.") else controller.completeRefund(method, reference.text.toString()) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
            ).also { it.layoutParams = ui.lp(-1, -2, top = 18) }),
        )
        refundDialog?.dismiss()
        refundDialog = ui.dialog(body, 520).also { it.show() }
    }

    private fun openIssue() {
        controller.resetDialog()
        val note = field("Contoh: struk salah nominal", "Catatan masalah", 3)
        val body = ui.card(
            ui.modalHeader(titleOf("Catat masalah")) { issueDialog?.dismiss(); issueDialog = null },
            ui.text(controller.state.detail?.row?.code.orEmpty(), 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
            ui.text("Catatan", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            note.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            ui.text("Kasir mencatat masalah; koreksi transaksi sah dilakukan admin.", 11, R.color.kh_small).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            ui.text("", 11, R.color.pos_red_text, 700).also { error = it; it.layoutParams = ui.lp(-1, -2, top = 8) },
            ui.pin(ui.row(ui.spacer(),
                ui.button("Batal", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { issueDialog?.dismiss(); issueDialog = null }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
                ui.button("Simpan catatan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.reportIssue(note.text.toString()) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
            ).also { it.layoutParams = ui.lp(-1, -2, top = 18) }),
        )
        issueDialog?.dismiss()
        issueDialog = ui.dialog(body, 520).also { it.show() }
    }

    private companion object { const val FIRST_ROWS = 8 }
}

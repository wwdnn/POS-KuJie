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
import com.thekujie.pos.application.CashController
import com.thekujie.pos.application.CashState
import com.thekujie.pos.domain.CashKind
import com.thekujie.pos.domain.CashMove
import com.thekujie.pos.domain.CashPlace
import com.thekujie.pos.domain.CashRules
import com.thekujie.pos.domain.CashRecap
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * Kas page, 1:1 with mockup `.fn-*`: three place cards, ledger with search/period/type filters,
 * entry / review / detail / count dialogs, plus period recap, money summary and place admin on the new server contract.
 */
class CashPanel(private val activity: Activity, private val controller: CashController, private val host: FrameLayout, private val who: () -> Pair<String, String>, private val admin: () -> Boolean = { false }) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val search = EditText(activity)
    private var built = false
    private var compact = false
    /** Landscape phone (<480dp tall): title, balances and actions share one 48dp row so the ledger gets the height. */
    private var short = false
    private var dialog: Dialog? = null
    private var error: TextView? = null
    private var lastDone = 0
    private var lastMessage = ""
    private var recapBody: LinearLayout? = null
    private var recapTop: LinearLayout? = null
    private var recapError: TextView? = null
    private var recapDialog: Dialog? = null
    private var recapFrom = ""
    private var recapTo = ""
    private var recapPlace = "all"
    private var placeKind = "bank"

    // Draft of the entry dialog, kept while the review step is open ("Ubah" returns to it).
    private var type = "out"
    private var source = "drawer"
    private var target = ""
    private var amount = ""
    private var purpose = ""
    private var reference = ""

    fun start() = controller.load()
    fun dismiss() { dialog?.dismiss(); dialog = null; recapDialog = null; recapBody = null; recapTop = null }
    fun stop() { cancelSearch(); dismiss() }
    private var cancelSearch = {}

    fun render(state: CashState) {
        if (!built) build()
        compact = activity.resources.displayMetrics.let { it.widthPixels / it.density } <= 900f
        short = activity.resources.displayMetrics.let { it.heightPixels / it.density } < 480f
        if (state.done != lastDone) { lastDone = state.done; dismiss() }
        error?.text = state.error
        recapError?.text = state.recapError
        if (recapBody != null) fillRecap(state)
        if (state.message.isNotEmpty() && state.message != lastMessage) { PosToast.show(activity, state.message); controller.clearMessage() }
        lastMessage = state.message
        search.keepFocusAcross {
            dynamic.removeAllViews()
            val head = header(state)
            val cards = if (short) View(activity) else places(state)
            dynamic.addView(head, ui.lp(-1, -2))
            if (!short) dynamic.addView(cards, ui.lp(-1, -2, top = 8))
            val history = history(state)
            dynamic.addView(history, ui.lp(-1, -2, top = if (short) 6 else 10))
            // Mockup .fn-page: ledger area is flex:1 — the only scrollable part. After this frame's layout,
            // clamp the ledger to exactly the host's remaining height so the outer page never scrolls.
            history.post {
                val used = dynamic.paddingTop + dynamic.paddingBottom + head.height + (if (short) 0 else cards.height + ui.px(8)) + ui.px(if (short) 6 else 10)
                val room = host.height - used
                if (room > 0) {
                    history.layoutParams = ui.lp(-1, room)
                    dynamic.requestLayout()
                }
            }
        }
    }

    private fun dpOf(px: Int) = (px / activity.resources.displayMetrics.density).toInt()

    private fun build() {
        built = true
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        val side = if (widthDp <= 900f) 15 else 22
        host.removeAllViews()
        host.addView(ScrollView(activity).apply {
            isFillViewport = true; isVerticalScrollBarEnabled = false
            // Right gutter +16dp: uiautomator clips the window at x=2320 of 2400 (cutout), so edge controls measured as cut off.
            addView(dynamic.apply { setPadding(ui.px(side), ui.px(if (widthDp <= 900f || short) 6 else 8), ui.px(side + 16), ui.px(if (short) 6 else side)) })
        }, FrameLayout.LayoutParams(-1, -1))
    }

    private fun soon(text: String) = PosToast.show(activity, text)
    private fun names() = controller.state.places

    // ---------- page

    private fun header(state: CashState): View {
        val (name, role) = who()
        val title = ui.column(
            ui.text("Kas", 23, R.color.ink, 900, lh = 1.2f),
            ui.text("${if (state.open) "Sesi aktif" else "Sesi ditutup"} · $name · $role", 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) })
        val add = ui.row(ui.icon(R.drawable.ic_plus, R.color.paper, 14), ui.text("Catat uang", 11, R.color.paper, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.leaf, radius = 13); setPadding(ui.px(12), ui.px(9), ui.px(12), ui.px(9)); minimumHeight = ui.px(48); minimumWidth = ui.px(48)
            isClickable = true; setOnClickListener { if (state.open) openEntry() else soon("Buka sesi terlebih dahulu.") }
        }
        val more = ui.tapArea(ui.icon(R.drawable.ic_ellipsis, R.color.cash_more, 22).apply {
            setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); contentDescription = "Pilihan kas"
            layoutParams = ui.lp(ui.px(44), ui.px(44))
        }).apply { isClickable = true; setOnClickListener { openMore() } }
        val icon = ui.icon(R.drawable.ic_wallet, R.color.leaf, 20).apply { background = ui.shape(R.color.soft, radius = 13); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); layoutParams = ui.lp(ui.px(40), ui.px(42)) }
        more.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 2)
        if (short) {
            val strip = android.widget.HorizontalScrollView(activity).apply { isHorizontalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER; addView(placeStrip(state)) }
            return ui.row(icon, title.also { it.layoutParams = ui.lp(-2, -2, start = 10) }, strip.also { it.layoutParams = ui.lp(0, ui.px(56), start = 12, weight = 1f) }, add.also { it.layoutParams = ui.lp(-2, -2, start = 10) }, more, gravity = Gravity.CENTER_VERTICAL)
        }
        return ui.row(icon, title.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, add, more)
    }

    private fun places(state: CashState): View {
        val cards = ui.row(gravity = Gravity.TOP).apply { weightSum = 3f; isBaselineAligned = false }
        val cafe = state.places.firstOrNull { it.id == "cafe" }
        val drawer = state.places.firstOrNull { it.id == "drawer" }
        cards.addView(placeCard(state, cafe, "cafe", R.drawable.ic_vault, R.color.cash_cafe_bg, R.color.cash_cafe_line, R.color.cash_cafe_icon, R.color.muted, "Saldo kas tercatat"), cardLp(0))
        cards.addView(placeCard(state, drawer, "drawer", R.drawable.ic_banknote, R.color.cash_laci_bg, R.color.cash_laci_line, R.color.cash_laci_icon, R.color.muted, "Saldo seharusnya di laci"), cardLp(10))
        val wallet = CashRules.qrisPlace(state.places)
        cards.addView(placeCard(state, wallet, "qris", R.drawable.ic_scan_line, R.color.paper, R.color.cash_qris_line, R.color.cash_row_label, R.color.muted, if (wallet == null) "Belum ada sumber pencocokan" else "Saldo dompet tercatat"), cardLp(10))
        val extra = CashRules.extraPlaces(state.places)
        val rows = ui.column(cards.also { it.layoutParams = ui.lp(-1, -2) })
        extra.chunked(3).forEach { chunk ->
            val line = ui.row(gravity = Gravity.TOP).apply { weightSum = 3f; isBaselineAligned = false }
            chunk.forEachIndexed { i, p -> line.addView(placeCard(state, p, p.id, if (p.kind == "bank") R.drawable.ic_landmark else if (p.kind == "wallet") R.drawable.ic_smartphone else R.drawable.ic_wallet, R.color.paper, R.color.cash_laci_line, R.color.cash_laci_icon, R.color.muted, "Saldo tercatat"), cardLp(if (i == 0) 0 else 10)) }
            rows.addView(line, ui.lp(-1, -2, top = 10))
        }
        return rows.apply {
            background = ui.shape(R.color.cash_area_bg, R.color.cash_area_line, 18); setPadding(ui.px(10), ui.px(8), ui.px(10), ui.px(8))
        }
    }

    /** Phone strip: one 56dp chip per place (small name over big balance); same tap target as the cards. */
    private fun placeStrip(state: CashState): View {
        val all = listOf("cafe" to state.places.firstOrNull { it.id == "cafe" }, "drawer" to state.places.firstOrNull { it.id == "drawer" }, "qris" to CashRules.qrisPlace(state.places)) + CashRules.extraPlaces(state.places).map { it.id to it }
        return ui.row(*all.mapIndexed { i, (id, place) ->
            val on = state.account == id || (id == "qris" && place != null && state.account == place.id)
            val ink = if (on) R.color.cash_sel_text else R.color.ink
            val name = if (id == "qris") "QRIS" else place?.let(CashRules::cardName) ?: CashRules.cardName(id)
            val value = if (place == null) "Rp\u2014" else ui.rupiah(place.balanceRp)
            ui.column(ui.text(name, 10, if (on) R.color.cash_sel_sub else R.color.muted, 700).also { it.maxLines = 1 }, ui.text(value, 16, ink, 900, lh = 1.1f).also { it.maxLines = 1; it.layoutParams = ui.lp(-2, -2, top = 1) }).apply {
                gravity = Gravity.CENTER_VERTICAL; background = ui.shape(if (on) R.color.cash_sel_bg else R.color.cash_laci_bg, if (on) R.color.cash_sel_line else R.color.cash_laci_line, 13)
                setPadding(ui.px(12), ui.px(4), ui.px(12), ui.px(4)); minimumWidth = ui.px(120); isClickable = true; contentDescription = "$name $value"
                setOnClickListener { if (id == "qris") { if (place == null) noWallet() else controller.account(place.id) } else controller.account(id) }
            }.also { it.layoutParams = ui.lp(-2, ui.px(56), start = if (i == 0) 0 else 8) }
        }.toTypedArray(), gravity = Gravity.CENTER_VERTICAL)
    }

    private fun cardLp(start: Int) = ui.lp(0, -2, start = start, weight = 1f)

    private fun placeCard(state: CashState, place: CashPlace?, id: String, icon: Int, bg: Int, line: Int, iconColor: Int, subColor: Int, sub: String): View {
        val on = state.account == id
        val ink = if (on) R.color.cash_sel_text else R.color.ink
        val name = if (id == "qris") "QRIS" else place?.let(CashRules::cardName) ?: CashRules.cardName(id)
        val value = if (place == null) "Rp\u2014" else ui.rupiah(place.balanceRp)
        return ui.column(
            ui.row(ui.icon(icon, if (on) R.color.cash_sel_sub else iconColor, 17), ui.text(name, 13, ink, 700).also { it.layoutParams = ui.lp(0, -2, start = 7, weight = 1f) },
                ui.icon(R.drawable.ic_chevron_right, if (on) R.color.cash_sel_sub else R.color.muted, 14)),
            ui.text(value, 26, ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 4); it.maxLines = 1 },
            ui.text(sub, 10, if (on) R.color.cash_sel_sub else subColor).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
        ).apply {
            background = ui.shape(if (on) R.color.cash_sel_bg else bg, if (on) R.color.cash_sel_line else line, 13)
            setPadding(ui.px(13), ui.px(8), ui.px(13), ui.px(8)); minimumHeight = ui.px(76)
            isClickable = true; contentDescription = "$name $value"
            setOnClickListener { if (id == "qris") { if (place == null) noWallet() else controller.account(place.id) } else controller.account(id) }
        }
    }

    private fun history(state: CashState): View {
        val rows = state.visible
        val count = ui.text("${rows.size}", 10, R.color.leaf, 900, Gravity.CENTER).apply { background = ui.shape(R.color.soft, radius = 7); minWidth = ui.px(22); minHeight = ui.px(22) }
        val title = ui.row(ui.text("Jejak uang", if (compact) 14 else 17, R.color.ink, 900), count.also { it.layoutParams = ui.lp(-2, -2, start = 5) })
        if (state.account.isNotEmpty()) title.addView(ui.row(ui.text(CashRules.placeName(state.account, state.places), 10, R.color.leaf, 800), ui.icon(R.drawable.ic_close, R.color.leaf, 12).also { it.layoutParams = ui.lp(ui.px(12), ui.px(12), start = 4) }).apply {
            background = ui.shape(R.color.soft, radius = 20); setPadding(ui.px(9), ui.px(5), ui.px(9), ui.px(5)); isClickable = true; contentDescription = "Tampilkan semua tempat uang"
            setOnClickListener { controller.account(state.account) }
        }, ui.lp(-2, -2, start = 8))
        val filters = ui.row(*CashKind.entries.map { k ->
            val on = state.kind == k
            ui.tapArea(ui.text(k.label, 10, if (on) R.color.leaf else R.color.cash_filter_text, if (on) 800 else 700, Gravity.CENTER).apply {
                background = ui.shape(if (on) R.color.cash_chip_on else R.color.cash_chip_off, radius = 20); setPadding(ui.px(10), ui.px(5), ui.px(10), ui.px(5))
                contentDescription = "Filter ${k.label}"; layoutParams = ui.lp(-2, ui.px(34))
            }).apply { isClickable = true; setOnClickListener { controller.kind(k) } }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 2) }
        }.toTypedArray())
        val recap = ui.row(ui.icon(R.drawable.ic_calendar_range, R.color.leaf, 14), ui.text("Rekap periode", 11, R.color.ink, 700).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.soft, R.color.line, 12); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)); minimumHeight = ui.px(48); contentDescription = "Rekap periode"
            isClickable = true; setOnClickListener { openRecap() }
        }
        // One 48dp row (title, type filter, search, period, recap): the ledger starts above the fold.
        val head = ui.row(*(if (short) emptyArray() else arrayOf(title)), filters.also { it.layoutParams = ui.lp(-2, ui.px(48), start = if (short) 0 else 8) }, searchBox().also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) },
            periodToggle(state).also { it.layoutParams = ui.lp(-2, -2, start = 8) }, recap.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) })
        val ledger = ui.column(headerRow()).apply { background = ui.shape(R.color.paper, radius = 0) }
        if (rows.isEmpty() && !state.loaded) ledger.addView(ui.skeleton(5).also { it.setPadding(ui.px(12), ui.px(12), ui.px(12), 0) }) else if (rows.isEmpty()) ledger.addView(empty(state)) else rows.take(state.shown).forEach { ledger.addView(ledgerRow(it), ui.lp(-1, -2)) }
        if (rows.size > state.shown) ledger.addView(ui.tall(ui.text("Muat lagi · ${rows.size - state.shown} tersisa", 12, R.color.leaf, 800, Gravity.CENTER).apply { setOnClickListener { controller.more() }; layoutParams = ui.lp(-1, ui.px(48)) }, fillWidth = true), ui.lp(-1, -2))
        // Mockup .fn-page .fn-historyarea: only the table scrolls; the header rows and card area stay pinned.
        val scroller = ScrollView(activity).apply { isFillViewport = true; isVerticalScrollBarEnabled = false; addView(ledger) }
        val top = ui.column(head.also { it.layoutParams = ui.lp(-1, -2) }).apply { setPadding(ui.px(13), 0, ui.px(13), 0) }
        return ui.column(top, scroller.also { it.layoutParams = LinearLayout.LayoutParams(-1, 0, 1f).apply { topMargin = ui.px(4) } }).apply {
            background = ui.shape(R.color.paper, R.color.cash_history_line, 18); setPadding(0, ui.px(6), 0, 0)
            clipChildren = true; outlineProvider = ui.roundOutline(18); clipToOutline = true
        }
    }

    private fun searchBox(): View {
        search.apply {
            if (text.toString() != controller.state.query) setText(controller.state.query)
            hint = "Cari keperluan, petugas, referensi"; contentDescription = "Cari pergerakan uang"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
            textSize = ui.sp(10); typeface = ui.font(if (text.isNullOrEmpty()) 500 else 800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.muted)); inputType = InputType.TYPE_CLASS_TEXT
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH
            setOnEditorActionListener { v, _, _ -> v.clearFocus(); (activity.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
            if (tag == null) { tag = true; cancelSearch = onDebouncedTextChange(SEARCH_DELAY_MS) { if (it != controller.state.query) controller.search(it) } }
            (parent as? android.view.ViewGroup)?.removeView(this)
        }
        return ui.row(ui.icon(R.drawable.ic_search, R.color.ink, 15), search.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.line, 14); setPadding(ui.px(12), 0, ui.px(12), 0); ui.focusOnTap(this, search)
        }
    }

    private fun periodToggle(state: CashState): View = ui.row(*listOf(true to "Sesi ini", false to "Semua sesi").map { (session, label) ->
        val on = state.thisSession == session
        ui.text(label, 9, if (on) R.color.leaf else R.color.ink, if (on) 800 else 400, Gravity.CENTER).apply {
            background = if (on) ui.shape(R.color.paper, radius = 7) else null; setPadding(ui.px(10), ui.px(6), ui.px(10), ui.px(6)); minimumHeight = ui.px(48); minimumWidth = ui.px(48)
            isClickable = true; setOnClickListener { controller.scope(session) }
        }.also { it.layoutParams = ui.lp(-2, ui.px(48)) }
    }.toTypedArray()).apply { background = ui.shape(R.color.cash_period_bg, radius = 9); setPadding(ui.px(3), ui.px(0), ui.px(3), ui.px(0)) }

    private fun cell(view: View, weight: Float, width: Int = 0) = view.also { it.layoutParams = LinearLayout.LayoutParams(if (weight > 0f) 0 else ui.px(width), -2, weight) }

    private fun headerRow(): View = ui.row(
        cell(th("Waktu"), 0f, 96), cell(th("Pergerakan uang"), 1f), cell(th("Jenis"), 0f, if (compact) 80 else 92),
        cell(th("Petugas"), 0f, if (compact) 82 else 95), cell(th("Jumlah").apply { gravity = Gravity.END }, 0f, 118), cell(th(""), 0f, 34),
    ).apply { background = ui.shape(R.color.cash_th_bg) }

    private fun th(label: String) = ui.text(label, 11, R.color.cash_th_text, 800).apply { setPadding(ui.px(12), ui.px(5), ui.px(12), ui.px(5)) }

    private fun ledgerRow(m: CashMove): View {
        val kind = CashRules.kindOf(m)
        val refund = m.kind == "refund_cash"
        val (chipBg, chipText) = when { refund -> R.color.cash_refund_bg to R.color.cash_refund_text; kind == CashKind.IN -> R.color.cash_in_bg to R.color.leaf; kind == CashKind.TRANSFER -> R.color.cash_move_bg to R.color.cash_move; else -> R.color.cash_out_bg to R.color.cash_amber }
        val amountColor = if (refund) R.color.cash_amber else chipText
        fun td(vararg v: View) = ui.column(*v).apply { setPadding(ui.px(12), ui.px(5), ui.px(12), ui.px(5)); gravity = Gravity.CENTER_VERTICAL }
        val open = ui.icon(R.drawable.ic_chevron_right, R.color.cash_open_icon, 14).apply { background = ui.shape(R.color.cash_open_bg, radius = 8); setPadding(ui.px(6), ui.px(8), ui.px(6), ui.px(8)); layoutParams = ui.lp(ui.px(27), ui.px(30)) }
        val line = ui.row(
            cell(td(ui.text(CashRules.time(m), 11, R.color.td_text), ui.text(CashRules.date(m), 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 5) }), 0f, 96),
            cell(td(ui.text(CashRules.title(m), 11, R.color.ink, 800), ui.text(CashRules.placeName(m.accountId, names()), 9, R.color.cash_sub, 800).also { it.layoutParams = ui.lp(-2, -2, top = 4) }), 1f),
            cell(td(ui.text(CashRules.chip(m), 9, chipText, 800, Gravity.CENTER).apply { background = ui.shape(chipBg, radius = 7); setPadding(ui.px(6), ui.px(4), ui.px(6), ui.px(4)) }.also { it.layoutParams = ui.lp(-2, -2) }), 0f, if (compact) 80 else 92),
            cell(td(ui.text(m.actor, 11, R.color.td_text, 700).also { it.maxLines = 1; it.ellipsize = android.text.TextUtils.TruncateAt.END }, ui.text(CashRules.role(m.role), 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }), 0f, if (compact) 82 else 95),
            cell(td(ui.money(CashRules.signed(m, ui::rupiah), 14, amountColor, 800, Gravity.END).also { it.layoutParams = ui.lp(-1, -2) }), 0f, 118),
            cell(ui.column(open).apply { gravity = Gravity.CENTER }, 0f, 34),
        ).apply { minimumHeight = ui.px(if (short) 48 else 52); isClickable = true; setOnClickListener { openDetail(m) }; contentDescription = "${CashRules.title(m)}, ${CashRules.signed(m, ui::rupiah)}" }
        return ui.column(line, View(activity).apply { setBackgroundColor(ui.color(R.color.cash_history_line)); layoutParams = ui.lp(-1, 1) })
    }

    private fun empty(state: CashState): View {
        val search = state.query.isNotBlank()
        return ui.emptyState(R.drawable.ic_wallet, if (search) "Pergerakan tidak ditemukan" else "Belum ada pergerakan uang",
            if (search) "Coba keperluan, petugas, atau referensi lain." else "Catatan uang masuk, keluar, dan pindah akan tampil di sini.", 200)
    }

    // ---------- dialogs

    private fun show(content: View, widthDp: Int, pinned: View? = null) {
        // Last body row must scroll fully clear of the sticky footer divider.
        if (pinned != null) content.setPadding(content.paddingLeft, content.paddingTop, content.paddingRight, content.paddingBottom + ui.px(16))
        dialog?.dismiss(); dialog = ui.dialog(content, widthDp, pinned = pinned).also { it.show() } }

    /** Sticky dialog footer, one 48dp row: error text takes the free width, actions stay right-aligned and on screen while the body scrolls. */
    private fun pinned(vararg actions: View): View {
        val message = ui.text("", 11, R.color.pos_attention_text, 700, Gravity.END or Gravity.CENTER_VERTICAL).also { error = it; it.layoutParams = ui.lp(0, -2, weight = 1f).apply { marginEnd = ui.px(12) } }
        actions.forEachIndexed { i, v -> v.layoutParams = ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 8) }
        return ui.row(message, *actions).apply { setPadding(ui.px(22), ui.px(8), ui.px(22), ui.px(8)) }
    }

    private fun primary(label: String, onClick: () -> Unit) = ui.button(label, 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { onClick() }
    private fun secondary(label: String, onClick: () -> Unit) = ui.button(label, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { onClick() }

    private fun titleOf(text: String) = ui.text(text, 22, R.color.ink, 900, lh = 1.2f)

    private fun err() = ui.text("", 11, R.color.pos_red_text, 700).also { error = it; it.layoutParams = ui.lp(-1, -2, top = 8) }

    private fun label(text: String, top: Int = 14) = ui.text(text, 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = top) }

    private fun textInput(hintText: String, value: String, description: String) = EditText(activity).apply {
        hint = hintText; setText(value); setSingleLine(); includeFontPadding = false; contentDescription = description
        textSize = ui.sp(16); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
        background = ui.shape(R.color.paper, R.color.line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        inputType = InputType.TYPE_CLASS_TEXT; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    private fun choice(text: String, on: Boolean, onClick: () -> Unit) = ui.text(text, 11, if (on) R.color.leaf else R.color.ink, 400, Gravity.CENTER).apply {
        background = ui.shape(if (on) R.color.cash_in_sel_bg else R.color.paper, if (on) R.color.cash_place_sel_line else R.color.cash_type_line, 10)
        setPadding(ui.px(10), ui.px(9), ui.px(10), ui.px(9)); minimumHeight = ui.px(48); isClickable = true; setOnClickListener { onClick() }
    }

    private fun choices(options: List<Pair<String, String>>, selected: String, onPick: (String) -> Unit) =
        ui.row(*options.mapIndexed { i, (id, name) -> choice(name, id == selected) { onPick(id) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 6) } }.toTypedArray())

    private fun choiceFlow(options: List<Pair<String, String>>, selected: String, onPick: (String) -> Unit): View {
        val flow = FlowLayout(activity, ui.px(6))
        options.forEach { (id, label) -> flow.addView(choice(label, id == selected) { onPick(id) }) }
        return flow
    }

    private fun placeOptions() = controller.state.places.map { it.id to CashRules.placeName(it.id, controller.state.places) }

    private fun openEntry() {
        controller.resetDialog()
        val state = controller.state
        if (state.places.none { it.id == source }) source = state.places.firstOrNull()?.id.orEmpty()
        val (moneyBox, money) = ui.moneyInput("Nominal dalam rupiah")
        money.setText(amount)
        val purposeField = textInput(if (type == "transfer") "Contoh: tambah uang kembalian" else "Contoh: belanja bahan dapur", purpose, "Keperluan")
        val referenceField = textInput("Nomor nota atau bukti transfer", reference, "Referensi")
        fun keep() { amount = money.text.toString(); purpose = purposeField.text.toString(); reference = referenceField.text.toString() }
        fun again(change: () -> Unit) { keep(); change(); openEntry() }
        val tabs = ui.row(*listOf(Triple("in", "Uang masuk", R.drawable.ic_arrow_down_left), Triple("out", "Uang keluar", R.drawable.ic_arrow_up_right), Triple("transfer", "Pindah uang", R.drawable.ic_arrow_left_right)).mapIndexed { i, (id, name, icon) ->
            val on = type == id
            val (bg, line, fg) = when { !on -> Triple(R.color.paper, R.color.cash_type_line, R.color.ink); id == "out" -> Triple(R.color.cash_out_bg, R.color.cash_out_sel_line, R.color.cash_amber); id == "transfer" -> Triple(R.color.cash_tr_sel_bg, R.color.cash_tr_sel_line, R.color.ink); else -> Triple(R.color.cash_in_sel_bg, R.color.cash_in_sel_line, R.color.leaf) }
            ui.row(ui.icon(icon, fg, 15), ui.text(name, 12, fg, 800).also { it.layoutParams = ui.lp(-2, -2, start = 7) }, gravity = Gravity.CENTER).apply {
                background = ui.shape(bg, line, 12); setPadding(ui.px(10), ui.px(11), ui.px(10), ui.px(11)); isClickable = true; setOnClickListener { again { type = id } }
            }.also { it.layoutParams = ui.lp(0, ui.px(48), start = if (i == 0) 0 else 7, weight = 1f) }
        }.toTypedArray())
        val transfer = type == "transfer"
        if (transfer) target = CashRules.transferTarget(state.places, source, target)
        val (name, role) = who()
        val where = ui.column(label(if (transfer) "Dari tempat uang" else "Tempat uang", 0),
            choiceFlow(placeOptions(), source) { id -> again { source = id } }.also { it.layoutParams = ui.lp(-1, -2, top = 6) })
        if (transfer) {
            where.addView(label("Ke tempat uang"))
            val others = placeOptions().filter { it.first != source }
            where.addView(if (others.isEmpty()) ui.text("Belum ada tempat uang tujuan lain.", 11, R.color.pos_red_text, 700) else choiceFlow(others, target) { id -> again { target = id } }, ui.lp(-1, -2, top = 6))
        }
        val referenceRow = ui.column(label("Referensi · opsional", 0),
            referenceField.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) })
        val amountBox = ui.column(label("Nominal", 0), moneyBox.also { it.layoutParams = ui.lp(-1, ui.px(52), top = 6) })
        val purposeBox = ui.column(label(if (transfer) "Keperluan pemindahan" else "Keperluan", 0), purposeField.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) })
        val by = ui.text("Dicatat oleh $name · $role", 11, R.color.muted)
        val gap = ImageSizing.rowGapDp(activity.resources.displayMetrics.let { it.heightPixels / it.density })
        val wide = activity.resources.displayMetrics.let { minOf(760f, it.widthPixels / it.density * 0.94f) } >= 640f
        // Wide: two grid rows so Referensi and Keperluan share one top line (labels and fields align).
        val body: View = if (wide) ui.column(
            ui.row(where.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, amountBox.also { it.layoutParams = ui.lp(0, -2, start = 18, weight = 1f) }, gravity = Gravity.TOP),
            ui.row(referenceRow.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, purposeBox.also { it.layoutParams = ui.lp(0, -2, start = 18, weight = 1f) }, gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2, top = gap) },
            by.also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        else if (ui.dense) ui.column(amountBox, ui.side(purposeBox, referenceRow, 14).also { it.layoutParams = ui.lp(-1, -2, top = 12) }, where.also { it.layoutParams = ui.lp(-1, -2, top = 12) }, by.also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        else ui.column(amountBox, purposeBox.also { it.layoutParams = ui.lp(-1, -2, top = 12) }, where.also { it.layoutParams = ui.lp(-1, -2, top = 12) }, referenceRow.also { it.layoutParams = ui.lp(-1, -2, top = 12) }, by.also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        val card = ui.card(ui.modalHeader(titleOf("Catat pergerakan uang")) { dismiss() }, tabs.also { it.layoutParams = ui.lp(-1, -2, top = 0) }, body.also { it.layoutParams = ui.lp(-1, -2, top = gap) })
        card.setPadding(ui.px(22), ui.px(if (gap < 12) 10 else 14), ui.px(22), ui.px(20))
        val next = primary("Periksa catatan  →") { keep(); val problem = controller.check(type, source, target, CashRules.amount(amount), purpose); if (problem.isEmpty()) review() else { controller.showError(problem); ui.reveal(if (CashRules.amount(amount) == null) money else if (purpose.isBlank()) purposeField else money) } }
        // Nothing to review without an amount: the button stays off until a positive nominal is typed.
        fun gate() { val ok = (money.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0L) > 0L; next.isEnabled = ok; ui.primaryState(next, ok); if (!ok) error?.text = "Isi nominal dulu." else if (error?.text == "Isi nominal dulu.") error?.text = "" }
        val foot = pinned(secondary("Batal") { dismiss() }, next)
        gate(); money.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) = gate()
        })
        show(card, 760, foot)
    }

    private fun review() {
        controller.resetDialog()
        val value = CashRules.amount(amount)
        val destination = if (type == "transfer") " → ${CashRules.placeName(target, names())}" else ""
        val reason = purpose.trim() + reference.trim().let { if (it.isEmpty()) "" else " · $it" }
        val (name, role) = who()
        val kindLabel = when (type) { "transfer" -> "Pindah uang"; "in" -> "Uang masuk"; else -> "Uang keluar" }
        val content = ui.card(
            ui.modalHeader(titleOf("Periksa catatan")) { dismiss() },
            hero(kindLabel, value?.let { ui.rupiah(it) } ?: "Rp0", CashRules.placeName(source, names()) + destination),
            reviewRow("Keperluan", purpose.trim()), reviewRow("Petugas", "$name · $role"), reviewRow("Waktu", java.time.LocalTime.now(java.time.ZoneId.of("Asia/Jakarta")).format(java.time.format.DateTimeFormatter.ofPattern("HH.mm")) + " WIB"),
            *(if (reference.isBlank()) emptyArray() else arrayOf(reviewRow("Referensi", reference.trim()))),
        )
        show(content, 760, pinned(secondary("Ubah") { openEntry() }, primary("Uang sudah berpindah · simpan") { controller.submit(type, source, target, value, reason) }))
    }

    private fun hero(label: String, value: String, sub: String) = ui.column(
        ui.text(label, 12, R.color.cash_blue), ui.text(value, 34, R.color.cash_blue, 900, lh = 1.5f).also { it.layoutParams = ui.lp(-2, -2, top = 5) },
        ui.text(sub, 12, R.color.cash_hero_sub).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
    ).apply { background = ui.shape(R.color.cash_hero_bg, R.color.cash_hero_line, 16); setPadding(ui.px(17), ui.px(17), ui.px(17), ui.px(17)) }

    private fun reviewRow(label: String, value: String) = ui.column(
        ui.row(ui.text(label, 12, R.color.cash_row_label), ui.spacer(), ui.text(value, 12, R.color.ink, 700, Gravity.END)).apply { setPadding(0, ui.px(11), 0, ui.px(11)) },
        View(activity).apply { setBackgroundColor(ui.color(R.color.cash_history_line)); layoutParams = ui.lp(-1, 1) },
    )

    private fun openDetail(m: CashMove) {
        val content = ui.card(
            ui.modalHeader(titleOf("Detail pergerakan")) { dismiss() },
            hero(CashRules.heading(m), ui.rupiah(m.amountRp), CashRules.placeName(m.accountId, names())),
            reviewRow("Keperluan", CashRules.title(m)), reviewRow("Petugas", "${m.actor} · ${CashRules.role(m.role)}"),
            reviewRow("Waktu", "${CashRules.date(m)} · ${CashRules.time(m)} WIB"),
        )
        show(content, 760, ui.footer(primary("Tutup") { dismiss() }))
    }

    private fun openMore() {
        fun item(text: String, onClick: () -> Unit) = ui.text(text, 13, R.color.pos_outline_text, 800, Gravity.CENTER_VERTICAL).apply {
            background = ui.shape(R.color.paper, R.color.pos_outline_line, 13); setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true
            setOnClickListener { onClick() }
        }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 9) }
        val box = ui.column(ui.modalHeader(titleOf("Pilihan kas")) { dismiss() },
            item("Ringkasan uang") { dismiss(); openOverview() },
            *(if (admin()) arrayOf(item("Tambah tempat uang") { dismiss(); openAddPlace() }) else emptyArray()),
            item("Kelola sesi kasir") { dismiss(); soon("Kelola sesi dibuka dari menu akun.") },
            item("Hitung Kas kafe") { openCount("cafe") },
            item("Hitung Laci kasir") { openCount("drawer") },
            item("Cocokkan saldo QRIS / ShopeePay") { dismiss(); CashRules.qrisPlace(controller.state.places)?.let { openCount(it.id) } ?: noWallet() },
        )
        show(ui.card(box), 760)
    }

    private fun openCount(accountId: String) {
        controller.resetDialog()
        val (moneyBox, money) = ui.moneyInput("Saldo yang terlihat sekarang dalam rupiah")
        val note = textInput("Contoh: dihitung ulang bersama", "", "Catatan atau referensi")
        val content = ui.card(
            ui.modalHeader(titleOf("Catat hasil hitung")) { dismiss() },
            ui.text(CashRules.placeName(accountId, names()), 12, R.color.muted),
            label("Saldo yang terlihat sekarang"), moneyBox.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 7) },
            label("Catatan / referensi"), note.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            ui.row(ui.icon(R.drawable.ic_info, R.color.cash_blue, 16), ui.text("Catatan pemeriksaan bukan uang masuk atau keluar.", 12, R.color.ink).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
                background = ui.shape(R.color.cash_blue_bg, R.color.cash_sem_line, 13); setPadding(ui.px(13), ui.px(11), ui.px(13), ui.px(11))
            }.also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        )
        show(content, 760, pinned(primary("Simpan pemeriksaan") { controller.count(accountId, CashRules.amount(money.text.toString()) ?: money.text.toString().filter(Char::isDigit).toLongOrNull(), note.text.toString()) }))
    }

    private fun noWallet() = soon("Belum ada dompet digital. Admin dapat menambahkannya lewat Tambah tempat uang.")

    // ---------- rekap periode (server `GET cash-recap`)

    private val dayLabel = DateTimeFormatter.ofPattern("d MMM yyyy", Locale.forLanguageTag("id-ID"))
    /** Plain `yyyy-MM-dd` (picker) or the server's RFC3339 instant, shown as its WIB day like the ledger dates. */
    private fun dayText(iso: String) = runCatching {
        (if (iso.length > 10) java.time.OffsetDateTime.parse(iso).atZoneSameInstant(ZoneId.of("Asia/Jakarta")).toLocalDate() else LocalDate.parse(iso)).format(dayLabel)
    }.getOrDefault(iso)

    /** Server `to` is exclusive (next WIB midnight); the label shows the last day inside the range. */
    private fun recapEndDay(iso: String) = runCatching { java.time.OffsetDateTime.parse(iso).minusNanos(1).toString() }.getOrDefault(iso)

    private fun openRecap() {
        controller.clearRecap()
        val isAdmin = admin()
        val today = LocalDate.now(ZoneId.of("Asia/Jakarta")).toString()
        if (recapFrom.isEmpty()) { recapFrom = today; recapTo = today }
        recapPlace = "all"
        val body = ui.column()
        val top = ui.column()
        recapBody = body; recapTop = top
        val err = ui.text("", 11, R.color.pos_red_text, 700).also { recapError = it; it.layoutParams = ui.lp(-1, -2, top = 8) }
        val controls = ui.column()
        if (isAdmin) {
            fun dateButton(label: String, get: () -> String, set: (String) -> Unit): View {
                val value = ui.text(dayText(get()), 12, R.color.ink, 800).apply { setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); minimumHeight = ui.px(48); gravity = Gravity.CENTER_VERTICAL; background = ui.shape(R.color.paper, R.color.line, 12); contentDescription = label; isClickable = true }
                value.setOnClickListener {
                    val d = LocalDate.parse(get())
                    android.app.DatePickerDialog(activity, { _, y, m, day -> set(LocalDate.of(y, m + 1, day).toString()); value.text = dayText(get()) }, d.year, d.monthValue - 1, d.dayOfMonth).show()
                }
                return ui.column(ui.text(label, 11, R.color.ink, 800), value.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) })
            }
            controls.addView(ui.row(
                dateButton("Dari tanggal", { recapFrom }, { recapFrom = it }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                dateButton("Sampai tanggal", { recapTo }, { recapTo = it }).also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) },
                ui.button("Terapkan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.loadRecap(true, recapFrom, recapTo) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 10) }, gravity = Gravity.BOTTOM))
            controls.addView(ui.text("Tempat uang", 11, R.color.ink, 800), ui.lp(-1, -2, top = 10))
            val placeRow = ui.row()
            val picks = listOf("all" to "Semua tempat") + controller.state.places.map { it.id to CashRules.placeName(it.id, controller.state.places) }
            fun paint() { placeRow.removeAllViews(); picks.forEachIndexed { i, (id, name) -> placeRow.addView(choice(name, id == recapPlace) { recapPlace = id; paint(); controller.state.recap?.let { fillRecap(controller.state) } }, ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 6)) } }
            paint()
            controls.addView(android.widget.HorizontalScrollView(activity).apply { isHorizontalScrollBarEnabled = false; addView(placeRow) }, ui.lp(-1, -2, top = 6))
        }
        val footer = ui.column(
            ui.row(ui.icon(R.drawable.ic_info, R.color.cash_blue, 16), ui.text("Selisih bukan saldo akhir atau laba.", 12, R.color.ink).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) },
                ui.button("Selesai", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { dismiss() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }).apply { setPadding(ui.px(22), ui.px(8), ui.px(22), ui.px(8)) })
        // Results first (HASIL REKAP, totals), then the filters, then the per-place rows: the answer shows without scrolling.
        val content = ui.column(ui.modalHeader(titleOf("Rekap uang")) { dismiss() }, top.also { it.layoutParams = ui.lp(-1, -2, top = 2) }, controls.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, err, body.also { it.layoutParams = ui.lp(-1, -2, top = 8) })
            .apply { setPadding(ui.px(22), ui.px(14), ui.px(22), ui.px(8)) }
        recapDialog = ui.dialog(content, 760, pinned = footer).also { it.show() }.also { dialog?.dismiss(); dialog = it }
        controller.loadRecap(isAdmin, recapFrom, recapTo)
    }

    private fun fillRecap(state: com.thekujie.pos.application.CashState) {
        val body = recapBody ?: return
        val top = recapTop ?: return
        body.removeAllViews(); top.removeAllViews()
        val r: CashRecap = state.recap ?: return top.addView(ui.text(if (state.recapBusy) "Memuat rekap…" else "", 12, R.color.muted))
        val (incoming, outgoing) = CashRules.recapTotals(r, recapPlace)
        val scope = if (recapPlace == "all") "Semua tempat uang" else CashRules.placeName(recapPlace, state.places)
        top.addView(ui.row(
            ui.column(ui.text("HASIL REKAP", 10, R.color.cash_blue, 800), ui.text(if (r.from.startsWith("0001")) "Sesi ini" else "${dayText(r.from)} — ${dayText(recapEndDay(r.to))}", 15, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 1) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.text(scope, 10, R.color.leaf, 800).apply { background = ui.shape(R.color.soft, radius = 20); setPadding(ui.px(10), ui.px(5), ui.px(10), ui.px(5)) }))
        fun total(label: String, icon: Int, value: Long, w: Int) = ui.column(
            ui.row(ui.icon(icon, R.color.cash_blue, 14), ui.text(label, 11, R.color.cash_blue).also { it.layoutParams = ui.lp(-2, -2, start = 5) }),
            ui.money(ui.rupiah(value), 17, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
        ).apply { background = ui.shape(R.color.cash_hero_bg, R.color.cash_hero_line, 13); setPadding(ui.px(12), ui.px(7), ui.px(12), ui.px(7)); layoutParams = ui.lp(0, -2, start = if (w == 0) 0 else 8, weight = 1f) }
        top.addView(ui.row(total("Uang masuk", R.drawable.ic_arrow_down_left, incoming, 0), total("Uang keluar", R.drawable.ic_arrow_up_right, outgoing, 1),
            total("Selisih periode", R.drawable.ic_arrow_left_right, incoming - outgoing, 1), gravity = Gravity.TOP), ui.lp(-1, -2, top = 8))
        body.addView(ui.row(ui.text("Rincian tempat uang", 13, R.color.ink, 800), ui.spacer(), ui.text("Masuk", 11, R.color.leaf, 800, Gravity.END).also { it.layoutParams = ui.lp(ui.px(96), -2) }, ui.text("Keluar", 11, R.color.cash_amber, 800, Gravity.END).also { it.layoutParams = ui.lp(ui.px(96), -2) }), ui.lp(-1, -2, top = 14))
        val accounts = r.accounts.filter { recapPlace == "all" || it.id == recapPlace }
        if (accounts.all { it.inRp == 0L && it.outRp == 0L }) {
            body.addView(ui.emptyState(R.drawable.ic_calendar_range, "Tidak ada pergerakan uang", "Coba pilih periode lainnya.", 140))
            return
        }
        accounts.forEach { a ->
            val counted = a.countedRp?.let { "Dihitung ${ui.rupiah(it)} · selisih ${ui.rupiah(CashRules.recapDifference(a))}" } ?: "Belum dihitung"
            body.addView(ui.column(
                ui.row(ui.text(CashRules.placeName(a.id, state.places), 12, R.color.ink, 800).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                    ui.money(if (a.inRp > 0) ui.rupiah(a.inRp) else "—", 12, R.color.leaf, 800, Gravity.END).also { it.layoutParams = ui.lp(ui.px(96), -2) },
                    ui.money(if (a.outRp > 0) ui.rupiah(a.outRp) else "—", 12, R.color.cash_amber, 800, Gravity.END).also { it.layoutParams = ui.lp(ui.px(96), -2) }),
                ui.money("Seharusnya ${ui.rupiah(a.expectedRp)} · $counted", 10, R.color.muted, 400).also { it.layoutParams = ui.lp(-1, -2, top = 3) },
                View(activity).apply { setBackgroundColor(ui.color(R.color.cash_history_line)); layoutParams = ui.lp(-1, 1, top = 9) },
            ).apply { setPadding(0, ui.px(9), 0, 0) }, ui.lp(-1, -2))
        }
    }

    // ---------- ringkasan uang

    private fun openOverview() {
        val state = controller.state
        val s = state.summary
        val scope = if (state.account.isEmpty()) "Semua tempat" else CashRules.placeName(state.account, state.places)
        fun stat(label: String, value: Long, start: Int) = ui.column(ui.text(label, 11, R.color.muted), ui.money(ui.rupiah(value), 16, R.color.ink, 900, lh = 1.3f).also { it.layoutParams = ui.lp(-2, -2, top = 4) })
            .apply { background = ui.shape(R.color.cash_hero_bg, R.color.cash_hero_line, 13); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); layoutParams = ui.lp(0, -2, start = start, weight = 1f) }
        // Short landscape phones: the chart (bars, baseline, hour labels) must fit above the pinned footer without scrolling.
        val chartDp = if (short) 92 else 125
        val chart: View = if (s.hours.isEmpty()) ui.text("Grafik muncul setelah ada catatan uang.", 12, R.color.muted, Gravity.CENTER).apply { minimumHeight = ui.px(chartDp) }
        else FlowChart(activity, s.hours, ui.color(R.color.leaf), ui.color(R.color.cash_amber), ui.color(R.color.muted), ui.color(R.color.cash_history_line))
        show(ui.card(
            ui.modalHeader(titleOf("Ringkasan uang")) { dismiss() },
            ui.text("$scope · ${if (state.thisSession) "Sesi ini" else "Semua sesi"}", 11, R.color.muted),
            ui.row(stat("Uang masuk", s.incomingRp, 0), stat("Uang keluar", s.outgoingRp, 8), stat("Dipindahkan", s.transferRp, 8), gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            ui.text("Arus uang per jam", 12, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = if (short) 8 else 16) },
            chart.also { chart.contentDescription = "Arus uang per jam"; it.layoutParams = ui.lp(-1, ui.px(chartDp), top = 8) },
        ), 760, ui.footer(primary("Tutup") { dismiss() }))
    }

    /** Two bars per hour (in, out); drawn once, no child views, so a busy day costs one view. */
    private class FlowChart(context: android.content.Context, private val hours: List<com.thekujie.pos.domain.CashHour>, private val inColor: Int, private val outColor: Int, private val textColor: Int, private val gridColor: Int) : View(context) {
        private val paint = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG)
        override fun onDraw(c: android.graphics.Canvas) {
            val d = resources.displayMetrics.density
            val left = 48 * d; val bottom = height - 23 * d; val top = 18 * d
            val max = maxOf(1L, hours.maxOf { maxOf(it.incomingRp, it.outgoingRp) }).toFloat()
            paint.textSize = 10 * d
            listOf(0f, .5f, 1f).forEach { f ->
                val y = bottom - (bottom - top) * f
                paint.color = gridColor; paint.strokeWidth = 1f; c.drawLine(left, y, width - 9 * d, y, paint)
                paint.color = textColor; paint.textAlign = android.graphics.Paint.Align.RIGHT
                val v = max * f
                c.drawText(if (v >= 1_000_000) "%.1fjt".format(v / 1_000_000) else if (v >= 1000) "${(v / 1000).toInt()}rb" else "${v.toInt()}", left - 7 * d, y + 4 * d, paint)
            }
            val step = (width - left - 9 * d) / hours.size
            val bar = minOf(18 * d, step * .24f)
            hours.forEachIndexed { i, h ->
                val x = left + step * (i + .5f)
                paint.color = inColor; c.drawRoundRect(x - bar - 2 * d, bottom - (bottom - top) * h.incomingRp / max, x - 2 * d, bottom, 3 * d, 3 * d, paint)
                paint.color = outColor; c.drawRoundRect(x + 2 * d, bottom - (bottom - top) * h.outgoingRp / max, x + bar + 2 * d, bottom, 3 * d, 3 * d, paint)
                paint.color = textColor; paint.textAlign = android.graphics.Paint.Align.CENTER; c.drawText("%02d.00".format(h.hour), x, height - 5 * d, paint)
            }
        }
    }

    // ---------- tambah tempat uang (admin)

    private fun openAddPlace() {
        controller.resetDialog()
        val name = textInput("Contoh: Rekening operasional", "", "Nama tempat uang")
        val (moneyBox, money) = ui.moneyInput("Saldo awal tercatat")
        val who = who()
        val kinds = ui.row()
        fun paint() { kinds.removeAllViews(); listOf("cafe" to "Tunai", "bank" to "Rekening", "wallet" to "Dompet digital").forEachIndexed { i, (id, label) -> kinds.addView(choice(label, id == placeKind) { placeKind = id; paint() }, ui.lp(0, ui.px(48), start = if (i == 0) 0 else 6, weight = 1f)) } }
        paint()
        show(ui.card(
            ui.modalHeader(titleOf("Tambah tempat uang")) { dismiss() },
            label("Nama tempat uang", 0), name.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            label("Jenis tempat uang"), kinds.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            label("Saldo awal tercatat"), moneyBox.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 7) },
            ui.row(ui.icon(R.drawable.ic_user_round, R.color.cash_person_icon, 16), ui.text("${who.first} · ${who.second}", 12, R.color.ink, 700).also { it.layoutParams = ui.lp(-2, -2, start = 8) }).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
        ), 560, pinned(primary("Tambahkan") { controller.createPlace(name.text.toString(), placeKind, money.text.toString()) }))
    }
}

/**
 * [PosUi.tall] whose description lives on the 48dp wrapper only: a described inner view is a second accessibility node
 * (and a second, smaller, tap target) next to the wrapper.
 */
internal fun PosUi.tapArea(view: View, min: Int = 48, fillWidth: Boolean = false, gravity: Int = Gravity.CENTER): View {
    val description = view.contentDescription
    val wrapper = tall(view, min, fillWidth, gravity = gravity)
    view.contentDescription = null; view.importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    wrapper.contentDescription = description
    return wrapper
}

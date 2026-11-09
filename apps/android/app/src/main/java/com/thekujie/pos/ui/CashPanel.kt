package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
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

/**
 * Kas page, 1:1 with mockup `.fn-*`: three place cards, ledger with search/period/type filters,
 * entry / review / detail / count dialogs. QRIS card, period report and place admin wait for server support.
 */
class CashPanel(private val activity: Activity, private val controller: CashController, private val host: FrameLayout, private val who: () -> Pair<String, String>) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val search = EditText(activity)
    private var built = false
    private var compact = false
    private var dialog: Dialog? = null
    private var error: TextView? = null
    private var lastDone = 0
    private var lastMessage = ""

    // Draft of the entry dialog, kept while the review step is open ("Ubah" returns to it).
    private var type = "out"
    private var source = "drawer"
    private var target = ""
    private var amount = ""
    private var purpose = ""
    private var reference = ""

    fun start() = controller.load()
    fun dismiss() { dialog?.dismiss(); dialog = null }

    fun render(state: CashState) {
        if (!built) build()
        compact = activity.resources.displayMetrics.let { it.widthPixels / it.density } <= 900f
        if (state.done != lastDone) { lastDone = state.done; dismiss() }
        error?.text = state.error
        if (state.message.isNotEmpty() && state.message != lastMessage) { Toast.makeText(activity, state.message, Toast.LENGTH_SHORT).show(); controller.clearMessage() }
        lastMessage = state.message
        dynamic.removeAllViews()
        dynamic.addView(header(state), ui.lp(-1, -2))
        dynamic.addView(places(state), ui.lp(-1, -2, top = 10))
        dynamic.addView(history(state), ui.lp(-1, -2, top = 12))
    }

    private fun build() {
        built = true
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        val side = if (widthDp <= 900f) 15 else 22
        host.removeAllViews()
        host.addView(ScrollView(activity).apply {
            isFillViewport = true; isVerticalScrollBarEnabled = false
            addView(dynamic.apply { setPadding(ui.px(side), ui.px(18), ui.px(side), ui.px(side)) })
        }, FrameLayout.LayoutParams(-1, -1))
    }

    private fun soon(text: String) = Toast.makeText(activity, text, Toast.LENGTH_SHORT).show()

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
        val more = ui.icon(R.drawable.ic_ellipsis, R.color.cash_more, 22).apply {
            setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); contentDescription = "Pilihan kas"; setOnClickListener { openMore() }
            layoutParams = ui.lp(ui.px(44), ui.px(44))
        }.let { ui.tall(it).also { w -> w.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 2) } }
        val icon = ui.icon(R.drawable.ic_wallet, R.color.leaf, 20).apply { background = ui.shape(R.color.soft, radius = 13); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); layoutParams = ui.lp(ui.px(40), ui.px(42)) }
        return ui.row(icon, title.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, add, more).also { more.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 2) }
    }

    private fun places(state: CashState): View {
        val label = ui.row(ui.icon(R.drawable.ic_wallet, R.color.cash_label, 14), ui.text("Tempat uang", 12, R.color.cash_label, 700).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
        val cards = ui.row(gravity = Gravity.TOP).apply { weightSum = 3f; isBaselineAligned = false }
        val cafe = state.places.firstOrNull { it.id == "cafe" }
        val drawer = state.places.firstOrNull { it.id == "drawer" }
        cards.addView(placeCard(state, cafe, "cafe", R.drawable.ic_vault, R.color.cash_cafe_bg, R.color.cash_cafe_line, R.color.cash_cafe_icon, R.color.cash_cafe_sub, "Saldo kas tercatat"), cardLp(0))
        cards.addView(placeCard(state, drawer, "drawer", R.drawable.ic_banknote, R.color.cash_laci_bg, R.color.cash_laci_line, R.color.cash_laci_icon, R.color.cash_laci_sub, "Saldo seharusnya di laci"), cardLp(10))
        cards.addView(placeCard(state, null, "qris", R.drawable.ic_scan_line, R.color.paper, R.color.cash_qris_line, R.color.cash_row_label, R.color.cash_amber, "Belum ada sumber pencocokan"), cardLp(10))
        return ui.column(label, cards.also { it.layoutParams = ui.lp(-1, -2, top = 7) }).apply {
            background = ui.shape(R.color.cash_area_bg, R.color.cash_area_line, 18); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        }
    }

    private fun cardLp(start: Int) = ui.lp(0, -2, start = start, weight = 1f)

    private fun placeCard(state: CashState, place: CashPlace?, id: String, icon: Int, bg: Int, line: Int, iconColor: Int, subColor: Int, sub: String): View {
        val on = state.account == id
        val ink = if (on) R.color.cash_sel_text else R.color.ink
        val name = if (id == "qris") "QRIS" else CashRules.cardName(id)
        val value = if (place == null) "Rp\u2014" else ui.rupiah(place.balanceRp)
        return ui.column(
            ui.row(ui.icon(icon, if (on) R.color.cash_sel_sub else iconColor, 17), ui.text(name, 13, ink, 700).also { it.layoutParams = ui.lp(0, -2, start = 7, weight = 1f) },
                ui.icon(R.drawable.ic_chevron_right, if (on) R.color.cash_sel_sub else R.color.muted, 14)),
            ui.text(value, 26, ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 4); it.maxLines = 1 },
            ui.text(sub, 10, if (on) R.color.cash_sel_sub else subColor).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
        ).apply {
            background = ui.shape(if (on) R.color.cash_sel_bg else bg, if (on) R.color.cash_sel_line else line, 13)
            setPadding(ui.px(13), ui.px(10), ui.px(13), ui.px(10)); minimumHeight = ui.px(87)
            isClickable = true; contentDescription = "$name $value"
            setOnClickListener { if (place == null) soon("Pencocokan saldo QRIS menyusul.") else controller.account(id) }
        }
    }

    private fun history(state: CashState): View {
        val rows = state.visible
        val count = ui.text("${rows.size}", 10, R.color.leaf, 900, Gravity.CENTER).apply { background = ui.shape(R.color.soft, radius = 7); minWidth = ui.px(22); minHeight = ui.px(22) }
        val title = ui.row(ui.text("Jejak uang", if (compact) 14 else 17, R.color.ink, 900), count.also { it.layoutParams = ui.lp(-2, -2, start = 5) })
        if (state.account.isNotEmpty()) title.addView(ui.row(ui.text(CashRules.placeName(state.account), 10, R.color.leaf, 800), ui.icon(R.drawable.ic_close, R.color.leaf, 12).also { it.layoutParams = ui.lp(ui.px(12), ui.px(12), start = 4) }).apply {
            background = ui.shape(R.color.soft, radius = 20); setPadding(ui.px(9), ui.px(5), ui.px(9), ui.px(5)); isClickable = true; contentDescription = "Tampilkan semua tempat uang"
            setOnClickListener { controller.account(state.account) }
        }, ui.lp(-2, -2, start = 8))
        val head = ui.row(title, ui.spacer(), searchBox().also { it.layoutParams = ui.lp(ui.px(if (compact) 250 else 330), ui.px(48), start = 10) }, periodToggle(state).also { it.layoutParams = ui.lp(-2, -2, start = 10) })
        val filters = ui.row(*CashKind.entries.map { k ->
            val on = state.kind == k
            ui.tall(ui.text(k.label, 10, if (on) R.color.leaf else R.color.cash_filter_text, if (on) 800 else 400, Gravity.CENTER).apply {
                background = if (on) ui.shape(R.color.cash_chip_on, radius = 20) else null; setPadding(ui.px(10), ui.px(5), ui.px(10), ui.px(5))
                setOnClickListener { controller.kind(k) }; layoutParams = ui.lp(-2, ui.px(34))
            }).also { it.layoutParams = ui.lp(-2, -2, start = 2) }
        }.toTypedArray(), ui.spacer(),
            ui.tall(ui.row(ui.icon(R.drawable.ic_calendar_range, R.color.cash_blue, 14), ui.text("Rekap periode", 10, R.color.cash_blue, 700).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
                background = ui.shape(R.color.cash_blue_bg, R.color.cash_report_line, 9); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)); contentDescription = "Rekap periode"
                setOnClickListener { soon("Rekap periode menyusul.") }
            }))
        val ledger = ui.column(headerRow()).apply { background = ui.shape(R.color.paper, radius = 0) }
        if (rows.isEmpty()) ledger.addView(empty(state)) else rows.forEach { ledger.addView(ledgerRow(it), ui.lp(-1, -2)) }
        val top = ui.column(head.also { it.layoutParams = ui.lp(-1, -2) }, filters.also { it.layoutParams = ui.lp(-1, -2, top = 6) }).apply { setPadding(ui.px(13), 0, ui.px(13), 0) }
        return ui.column(top, ledger.also { it.layoutParams = ui.lp(-1, -2, top = 7) }).apply {
            background = ui.shape(R.color.paper, R.color.cash_history_line, 18); setPadding(0, ui.px(10), 0, 0)
            clipChildren = true; outlineProvider = ui.roundOutline(18); clipToOutline = true
        }
    }

    private fun searchBox(): View {
        search.apply {
            if (text.toString() != controller.state.query) setText(controller.state.query)
            hint = "Cari keperluan, petugas, referensi"; contentDescription = "Cari pergerakan uang"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
            textSize = ui.sp(10); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint)); inputType = InputType.TYPE_CLASS_TEXT
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH
            setOnEditorActionListener { v, _, _ -> v.clearFocus(); (activity.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
            if (tag == null) { tag = true; addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) { if (s.toString() != controller.state.query) controller.search(s.toString()) }
            }) }
            (parent as? android.view.ViewGroup)?.removeView(this)
        }
        return ui.row(ui.icon(R.drawable.ic_search, R.color.ink, 15), search.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.line, 14); setPadding(ui.px(12), 0, ui.px(12), 0); ui.focusOnTap(this, search)
        }
    }

    private fun periodToggle(state: CashState): View = ui.row(*listOf(true to "Sesi ini", false to "Semua").map { (session, label) ->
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

    private fun th(label: String) = ui.text(label, 11, R.color.cash_th_text, 600).apply { setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)) }

    private fun ledgerRow(m: CashMove): View {
        val kind = CashRules.kindOf(m)
        val refund = m.kind == "refund_cash"
        val (chipBg, chipText) = when { refund -> R.color.cash_refund_bg to R.color.cash_refund_text; kind == CashKind.IN -> R.color.cash_in_bg to R.color.leaf; kind == CashKind.TRANSFER -> R.color.cash_blue_bg to R.color.cash_blue; else -> R.color.cash_out_bg to R.color.cash_amber }
        val amountColor = if (refund) R.color.cash_amber else chipText
        fun td(vararg v: View) = ui.column(*v).apply { setPadding(ui.px(12), ui.px(9), ui.px(12), ui.px(9)); gravity = Gravity.CENTER_VERTICAL }
        val open = ui.icon(R.drawable.ic_chevron_right, R.color.cash_open_icon, 14).apply { background = ui.shape(R.color.cash_open_bg, radius = 8); setPadding(ui.px(6), ui.px(8), ui.px(6), ui.px(8)); layoutParams = ui.lp(ui.px(27), ui.px(30)) }
        val line = ui.row(
            cell(td(ui.text(CashRules.time(m), 11, R.color.td_text), ui.text(CashRules.date(m), 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 5) }), 0f, 96),
            cell(td(ui.text(CashRules.title(m), 11, R.color.ink, 800), ui.text(CashRules.placeName(m.accountId), 9, R.color.cash_sub, 800).also { it.layoutParams = ui.lp(-2, -2, top = 4) }), 1f),
            cell(td(ui.text(CashRules.chip(m), 9, chipText, 800, Gravity.CENTER).apply { background = ui.shape(chipBg, radius = 7); setPadding(ui.px(6), ui.px(4), ui.px(6), ui.px(4)) }.also { it.layoutParams = ui.lp(-2, -2) }), 0f, if (compact) 80 else 92),
            cell(td(ui.text(m.actor, 11, R.color.td_text, 700).also { it.maxLines = 1; it.ellipsize = android.text.TextUtils.TruncateAt.END }, ui.text(CashRules.role(m.role), 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }), 0f, if (compact) 82 else 95),
            cell(td(ui.text(CashRules.signed(m, ui::rupiah), 14, amountColor, 800, Gravity.END).also { it.layoutParams = ui.lp(-1, -2) }), 0f, 118),
            cell(ui.column(open).apply { gravity = Gravity.CENTER }, 0f, 34),
        ).apply { minimumHeight = ui.px(57); isClickable = true; setOnClickListener { openDetail(m) }; contentDescription = "${CashRules.title(m)}, ${CashRules.signed(m, ui::rupiah)}" }
        return ui.column(line, View(activity).apply { setBackgroundColor(ui.color(R.color.cash_history_line)); layoutParams = ui.lp(-1, 1) })
    }

    private fun empty(state: CashState): View {
        val search = state.query.isNotBlank()
        return ui.emptyState(R.drawable.ic_wallet, if (search) "Pergerakan tidak ditemukan" else "Belum ada pergerakan uang",
            if (search) "Coba keperluan, petugas, atau referensi lain." else "Catatan uang masuk, keluar, dan pindah akan tampil di sini.", 200)
    }

    // ---------- dialogs

    private fun show(content: View, widthDp: Int) { dialog?.dismiss(); dialog = ui.dialog(content, widthDp).also { it.show() } }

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

    private fun placeOptions() = controller.state.places.map { it.id to CashRules.placeName(it.id) }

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
            val (bg, line, fg) = when { !on -> Triple(R.color.paper, R.color.cash_type_line, R.color.ink); id == "out" -> Triple(R.color.cash_out_bg, R.color.cash_out_sel_line, R.color.cash_amber); id == "transfer" -> Triple(R.color.cash_tr_sel_bg, R.color.cash_tr_sel_line, R.color.cash_blue); else -> Triple(R.color.cash_in_sel_bg, R.color.cash_in_sel_line, R.color.leaf) }
            ui.row(ui.icon(icon, fg, 15), ui.text(name, 12, fg, 800).also { it.layoutParams = ui.lp(-2, -2, start = 7) }, gravity = Gravity.CENTER).apply {
                background = ui.shape(bg, line, 12); setPadding(ui.px(10), ui.px(11), ui.px(10), ui.px(11)); isClickable = true; setOnClickListener { again { type = id } }
            }.also { it.layoutParams = ui.lp(0, ui.px(48), start = if (i == 0) 0 else 7, weight = 1f) }
        }.toTypedArray())
        val form = ui.column(
            label(if (type == "transfer") "Dari tempat uang" else "Tempat uang", 0),
            choices(placeOptions(), source) { id -> again { source = id; if (target == id) target = "" } }.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
        )
        if (type == "transfer") {
            form.addView(label("Ke tempat uang"))
            form.addView(choices(placeOptions().filter { it.first != source }, target) { id -> again { target = id } }, ui.lp(-1, -2, top = 6))
        }
        form.addView(label("Nominal")); form.addView(moneyBox, ui.lp(-1, ui.px(60), top = 7))
        form.addView(label(if (type == "transfer") "Keperluan pemindahan" else "Keperluan")); form.addView(purposeField, ui.lp(-1, ui.px(48), top = 6))
        form.addView(ui.row(ui.text("Referensi", 11, R.color.ink, 800), ui.text("Opsional", 10, R.color.cash_blue, 800).apply { background = ui.shape(R.color.cash_opt_bg, radius = 6); setPadding(ui.px(6), ui.px(2), ui.px(6), ui.px(2)) }.also { it.layoutParams = ui.lp(-2, -2, start = 7) }), ui.lp(-1, -2, top = 14))
        form.addView(referenceField, ui.lp(-1, ui.px(48), top = 6))
        form.addView(err())
        val (name, role) = who()
        val guide = when (type) { "transfer" -> "Pindah tempat uang" to "Dua sisi dicatat bersama. Total uang tidak bertambah."; "in" -> "Uang benar-benar masuk" to "Penjualan dan refund dicatat dari transaksi asalnya."; else -> "Uang benar-benar keluar" to "Penjualan dan refund dicatat dari transaksi asalnya." }
        val aside = ui.column(
            ui.icon(R.drawable.ic_user_round, R.color.cash_person_icon, 24).apply { background = ui.shape(R.color.cash_person_bg, radius = 14); setPadding(ui.px(11), ui.px(11), ui.px(11), ui.px(11)); layoutParams = ui.lp(ui.px(48), ui.px(47)) },
            ui.text("Dicatat oleh", 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 12) },
            ui.text(name, 24, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, top = 2) },
            ui.text(role, 10, R.color.cash_pill_text, 800).apply { background = ui.shape(R.color.cash_pill_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5)) }.also { it.layoutParams = ui.lp(-2, -2, top = 8) },
            ui.column(ui.text(guide.first, 12, R.color.cash_guide_title, 700), ui.text(guide.second, 11, R.color.cash_guide_text).also { it.layoutParams = ui.lp(-1, -2, top = 5) }).also { it.layoutParams = ui.lp(-1, -2, top = 16) },
            ui.row(ui.text("Periksa catatan", 11, R.color.paper, 800), ui.icon(R.drawable.ic_arrow_right, R.color.paper, 14).also { it.layoutParams = ui.lp(ui.px(14), ui.px(14), start = 6) }, gravity = Gravity.CENTER).apply {
                background = ui.shape(R.color.leaf, radius = 13); setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true
                setOnClickListener { keep(); review() }
            }.also { it.layoutParams = ui.lp(-1, -2, top = 16) },
        ).apply { background = ui.shape(R.color.cash_aside_bg, R.color.cash_aside_line, 17); setPadding(ui.px(17), ui.px(17), ui.px(17), ui.px(17)) }
        val wide = activity.resources.displayMetrics.let { minOf(760f, it.widthPixels / it.density * 0.94f) } >= 640f
        val body: View = if (wide) ui.row(form.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, aside.also { it.layoutParams = ui.lp(ui.px(210), -2, start = 19) }, gravity = Gravity.TOP)
        else ui.column(form, aside.also { it.layoutParams = ui.lp(-1, -2, top = 16) })
        show(ui.card(ui.modalHeader(titleOf("Catat pergerakan uang")) { dismiss() }, tabs.also { it.layoutParams = ui.lp(-1, -2, top = 0) }, body.also { it.layoutParams = ui.lp(-1, -2, top = 15) }), 760)
    }

    private fun review() {
        controller.resetDialog()
        val value = CashRules.amount(amount)
        val destination = if (type == "transfer") " → ${CashRules.placeName(target)}" else ""
        val reason = purpose.trim() + reference.trim().let { if (it.isEmpty()) "" else " · $it" }
        val (name, role) = who()
        val kindLabel = when (type) { "transfer" -> "Pindah uang"; "in" -> "Uang masuk"; else -> "Uang keluar" }
        val content = ui.card(
            ui.modalHeader(titleOf("Periksa catatan")) { dismiss() },
            hero(kindLabel, value?.let { ui.rupiah(it) } ?: "Rp0", CashRules.placeName(source) + destination),
            reviewRow("Keperluan", purpose.trim()), reviewRow("Petugas", "$name · $role"), reviewRow("Waktu", java.time.LocalTime.now(java.time.ZoneId.of("Asia/Jakarta")).format(java.time.format.DateTimeFormatter.ofPattern("HH.mm")) + " WIB"),
            *(if (reference.isBlank()) emptyArray() else arrayOf(reviewRow("Referensi", reference.trim()))),
            err(),
            ui.row(ui.spacer(),
                ui.button("Ubah", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { openEntry() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
                ui.button("Uang sudah berpindah · simpan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.submit(type, source, target, value, reason) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
            ).also { it.layoutParams = ui.lp(-1, -2, top = 20) },
        )
        show(content, 760)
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
            hero(CashRules.heading(m), ui.rupiah(m.amountRp), CashRules.placeName(m.accountId)),
            reviewRow("Keperluan", CashRules.title(m)), reviewRow("Petugas", "${m.actor} · ${CashRules.role(m.role)}"),
            reviewRow("Waktu", "${CashRules.date(m)} · ${CashRules.time(m)} WIB"),
            ui.row(ui.spacer(), ui.button("Tutup", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { dismiss() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) }).also { it.layoutParams = ui.lp(-1, -2, top = 20) },
        )
        show(content, 760)
    }

    private fun openMore() {
        fun item(text: String, onClick: () -> Unit) = ui.text(text, 13, R.color.pos_outline_text, 800, Gravity.CENTER_VERTICAL).apply {
            background = ui.shape(R.color.paper, R.color.pos_outline_line, 13); setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true
            setOnClickListener { onClick() }
        }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 9) }
        val box = ui.column(ui.modalHeader(titleOf("Pilihan kas")) { dismiss() },
            item("Ringkasan uang") { dismiss(); soon("Ringkasan uang menyusul.") },
            item("Tambah tempat uang") { dismiss(); soon("Tambah tempat uang menyusul.") },
            item("Kelola sesi kasir") { dismiss(); soon("Kelola sesi dibuka dari menu akun.") },
            item("Hitung Kas kafe") { openCount("cafe") },
            item("Hitung Laci kasir") { openCount("drawer") },
            item("Cocokkan saldo QRIS / ShopeePay") { dismiss(); soon("Pencocokan saldo QRIS menyusul.") },
        )
        show(ui.card(box), 760)
    }

    private fun openCount(accountId: String) {
        controller.resetDialog()
        val (moneyBox, money) = ui.moneyInput("Saldo yang terlihat sekarang dalam rupiah")
        val note = textInput("Contoh: dihitung ulang bersama", "", "Catatan atau referensi")
        val content = ui.card(
            ui.modalHeader(titleOf("Catat hasil hitung")) { dismiss() },
            ui.text(CashRules.placeName(accountId), 12, R.color.muted),
            label("Saldo yang terlihat sekarang"), moneyBox.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 7) },
            label("Catatan / referensi"), note.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) },
            ui.row(ui.icon(R.drawable.ic_info, R.color.cash_blue, 16), ui.text("Catatan pemeriksaan bukan uang masuk atau keluar.", 12, R.color.cash_blue).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
                background = ui.shape(R.color.cash_blue_bg, R.color.cash_sem_line, 13); setPadding(ui.px(13), ui.px(11), ui.px(13), ui.px(11))
            }.also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            err(),
            ui.row(ui.spacer(), ui.button("Simpan pemeriksaan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.count(accountId, CashRules.amount(money.text.toString()) ?: money.text.toString().filter(Char::isDigit).toLongOrNull(), note.text.toString()) }.also { it.layoutParams = ui.lp(-2, ui.px(48)) }).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        )
        show(content, 760)
    }
}

package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.GradientDrawable
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.Window
import android.widget.CheckBox
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupWindow
import android.widget.ScrollView
import com.thekujie.pos.R
import com.thekujie.pos.application.ClosingStep
import com.thekujie.pos.application.PosState
import com.thekujie.pos.domain.ClosingRules

/** Session popups pixel-matched to mockup/kujie-cashier.html (account popover, session info, closing). */
class SessionDialogs(private val activity: Activity, private val onClosing: () -> Unit, private val onLogout: () -> Unit, private val onSwitch: () -> Unit = {}) {
    private val ui = PosUi(activity)

    /** Scrolling body with an optional pinned footer, so the main action never leaves the screen. */
    private fun dialog(content: View, widthDp: Int, pinned: View? = null) = ui.dialog(content, widthDp, pinned = pinned)

    private fun pinnedFooter(vararg buttons: View) = footer(*buttons).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }

    private fun bodyCard(vararg children: View) = card(*children).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }

    private fun header(title: String, close: () -> Unit) = ui.modalHeader(ui.text(title, 22, R.color.ink, 900), close)

    private fun outline(label: String, size: Int, color: Int = R.color.pos_outline_text, weight: Int = 800, onClick: () -> Unit) =
        ui.button(label, size, color, R.color.paper, R.color.pos_outline_line, radius = 13, weight = weight, padH = 14, padV = 10, onClick = onClick)

    private fun danger(label: String, onClick: () -> Unit) = ui.button(label, 12, R.color.pos_red_text, R.color.pos_red_bg, R.color.pos_red_text, radius = 13, padH = 14, padV = 10, onClick = onClick)

    private fun primary(label: String, onClick: () -> Unit) = ui.button(label, 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10, onClick = onClick)

    private fun icon(res: Int, color: Int, size: Int) = ImageView(activity).apply {
        setImageResource(res); setColorFilter(ui.color(color)); layoutParams = LinearLayout.LayoutParams(ui.px(size), ui.px(size))
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    private fun check(label: String, good: Boolean) = ui.row(
        icon(if (good) R.drawable.ic_check_circle else R.drawable.ic_alert, if (good) R.color.pos_check_good_text else R.color.pos_check_warn_text, 15),
        ui.text(label, 11, if (good) R.color.pos_check_good_text else R.color.pos_check_warn_text, 400).also { it.layoutParams = ui.lp(-2, -2, start = 8) },
    ).apply {
        background = ui.shape(if (good) R.color.pos_check_good_bg else R.color.pos_check_warn_bg, radius = 8)
        setPadding(ui.px(10), ui.px(7), ui.px(10), ui.px(7))
    }

    private fun card(vararg children: View) = ui.column(*children).apply {
        background = ui.shape(R.color.paper, radius = 25); setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(24))
    }

    private fun footer(vararg buttons: View) = ui.row(*buttons, gravity = Gravity.END or Gravity.CENTER_VERTICAL).apply {
        setPadding(0, ui.px(12), 0, 0)
        buttons.forEachIndexed { i, b -> b.layoutParams = ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 9) }
    }

    fun popover(anchor: View, state: PosState?, status: com.thekujie.pos.domain.SessionStatus? = null, canOpen: Boolean = false, onOpen: () -> Unit = {}, onReview: (() -> Unit)? = null) {
        val pop = PopupWindow(activity).apply { isOutsideTouchable = true; isFocusable = true; setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT)); elevation = ui.px(10).toFloat() }
        fun item(label: String, color: Int = R.color.pos_outline_text, run: () -> Unit) =
            outline(label, 12, color, 700) { pop.dismiss(); run() }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 4) }
        val box = ui.column().apply {
            background = ui.shape(R.color.paper, R.color.pos_pop_line, 14); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10))
        }
        if (state != null) {
            box.addView(ui.row(
                View(activity).apply { background = GradientDrawable().apply { shape = GradientDrawable.OVAL; setColor(ui.color(R.color.pos_method_line)) }; layoutParams = ui.lp(ui.px(6), ui.px(6)) },
                ui.text(if (state.accepting) "Menerima pesanan" else "Pemesanan dihentikan", 11, R.color.pos_session_sub, 400).also { it.layoutParams = ui.lp(-2, -2, start = 10) },
            ).apply { setPadding(ui.px(11), ui.px(10), ui.px(11), ui.px(12)) })
            box.addView(item("Detail sesi") { info(state) })
            box.addView(item(if (state.accepting) "Hentikan pesanan" else "Lanjutkan pesanan") { switchOrders(state.accepting) })
            box.addView(item("Tutup sesi") { onClosing() })
        }
        else if (status != null) {
            box.addView(ui.row(
                View(activity).apply { background = GradientDrawable().apply { shape = GradientDrawable.OVAL; setColor(ui.color(R.color.pos_method_line)) }; layoutParams = ui.lp(ui.px(6), ui.px(6)) },
                ui.text(com.thekujie.pos.domain.SessionRules.label(status), 11, R.color.pos_session_sub, 400).also { it.layoutParams = ui.lp(-2, -2, start = 10) },
            ).apply { setPadding(ui.px(11), ui.px(10), ui.px(11), ui.px(12)) })
            if (canOpen) box.addView(item("Buka sesi") { onOpen() })
        }
        onReview?.let { box.addView(item("Perlu diperiksa") { it() }) }
        box.addView(danger("Logout") { pop.dismiss(); confirmLogout() }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 12) })
        pop.contentView = box
        pop.width = ui.px(224)
        pop.height = -2
        pop.showAsDropDown(anchor, 0, ui.px(6), Gravity.END)
    }

    private fun confirmLogout() {
        lateinit var d: Dialog
        d = dialog(bodyCard(header("Keluar dari akun?") { d.dismiss() }, ui.text("Sesi kasir tetap berjalan. Anda perlu masuk lagi untuk melanjutkan.", 12, R.color.muted, 400).also { it.layoutParams = ui.lp(-1, -2) }), 420,
            pinnedFooter(outline("Batal", 12) { d.dismiss() }, danger("Logout") { d.dismiss(); onLogout() })).also { it.show() }
    }

    /** Mockup `orderswitch`: confirm before stopping or resuming new orders. */
    fun switchOrders(accepting: Boolean) {
        lateinit var d: Dialog
        val body = ui.text(
            if (accepting) "Pesanan berjalan tetap diselesaikan. Pembayaran yang sudah dibuka tetap mengikuti sisa waktunya." else "Pelanggan dan kasir dapat membuat pesanan baru.",
            12, R.color.muted, 400,
        ).also { it.layoutParams = ui.lp(-1, -2) }
        d = dialog(bodyCard(header(if (accepting) "Hentikan pesanan baru?" else "Buka pemesanan?") { d.dismiss() }, body), 520,
            pinnedFooter(outline("Batal", 12) { d.dismiss() }, primary("Ya, lanjutkan") { d.dismiss(); onSwitch() })).also { it.show() }
    }

    fun info(state: PosState) {
        lateinit var d: Dialog
        val pill = ui.text(if (state.accepting) "Menerima pesanan" else "Pemesanan dihentikan", 10, R.color.pos_session_text, 800, Gravity.CENTER).apply {
            background = ui.shape(R.color.pos_pill_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5))
        }
        val hero = ui.column(
            pill.also { it.layoutParams = LinearLayout.LayoutParams(-2, -2).apply { gravity = Gravity.CENTER_HORIZONTAL } },
            ui.text(if (state.sessionCode.isEmpty()) "Sesi berjalan" else "S-" + state.sessionCode.take(6).uppercase(), 28, R.color.ink, 900, Gravity.CENTER).also { it.layoutParams = ui.lp(-1, -2, top = 8) },
        ).apply { setPadding(0, ui.px(18), 0, ui.px(18)) }
        val row = ui.row(
            ui.text("Kas awal laci", 12, R.color.pos_note, 400).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.money(ui.rupiah(state.openingCashRp), 12, R.color.pos_change_text, 700),
        ).apply { setPadding(0, ui.px(10), 0, ui.px(10)) }
        val note = ui.text("Sesi tetap sama saat ganti shift.", 10, R.color.pos_hint, 400).also { it.layoutParams = ui.lp(-1, -2, top = 12) }
        val actions = ui.column(
            outline(if (state.accepting) "Hentikan pesanan baru" else "Lanjutkan penerimaan", 13) { d.dismiss(); switchOrders(state.accepting) }.also { it.layoutParams = ui.lp(-1, ui.px(48)) },
            outline("Lanjutkan closing", 13) { d.dismiss(); onClosing() }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 9) },
        ).apply { setPadding(ui.px(24), ui.px(8), ui.px(24), ui.px(24)) }
        d = dialog(bodyCard(header("Sesi operasional") { d.dismiss() }, hero, row, note), 520, actions).also { it.show() }
    }

    private fun hero(iconRes: Int, tint: Int, bg: Int, title: String, sub: String) = ui.column(
        icon(iconRes, tint, 26).apply { background = ui.shape(bg, radius = 15); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); layoutParams = LinearLayout.LayoutParams(ui.px(46), ui.px(46)).apply { gravity = Gravity.CENTER_HORIZONTAL } },
        ui.text(title, 21, R.color.ink, 900, Gravity.CENTER).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
        ui.text(sub, 12, R.color.muted, 400, Gravity.CENTER, 1.7f).also { it.layoutParams = ui.lp(-1, -2, top = 10) },
    ).apply { setPadding(ui.px(15), ui.px(15), ui.px(15), ui.px(15)) }

    /** Mockup `showClosing` while orders are still accepted. */
    fun stopFirst() {
        lateinit var d: Dialog
        d = dialog(bodyCard(header("Hentikan pesanan dahulu") { d.dismiss() },
            hero(R.drawable.ic_pause, R.color.pos_check_warn_text, R.color.pos_check_warn_bg, "Persiapan tutup sesi", "Hentikan pesanan baru dari POS, meja, dan reserve. Pesanan yang sudah masuk tetap ditangani.")), 520,
            pinnedFooter(outline("Kembali", 12) { d.dismiss() }, primary("Hentikan pesanan baru") { d.dismiss(); switchOrders(true) })).also { it.show() }
    }

    /** Mockup `sessionSuccess` after `finalclosing`. */
    fun closed(code: String, physicalRp: Long, done: () -> Unit) {
        lateinit var d: Dialog
        d = dialog(bodyCard(header("Sesi ditutup") { d.dismiss(); done() },
            hero(R.drawable.ic_check_circle, R.color.leaf, R.color.pos_check_good_bg, "S-" + code.take(6).uppercase() + " selesai", "Kas fisik akhir " + ui.rupiah(physicalRp))), 520,
            pinnedFooter(primary("Selesai") { d.dismiss(); done() })).also { it.setCancelable(false); it.show() }
    }

    /** Mockup closing form: count, difference, reason, paper checkbox, Simpan hitung / Selesaikan closing. */
    fun closing(step: ClosingStep, cancel: () -> Unit, goQueue: () -> Unit, save: (String, String) -> Unit, finish: (String, String, Boolean) -> Unit, unresolvedTickets: List<String> = emptyList()): Dialog {
        lateinit var d: Dialog
        val blockers = step.barriers
        val error = ui.text("", 11, R.color.pos_red_text, 700).also { it.layoutParams = ui.lp(-1, -2, top = 8) }
        val input = EditText(activity).apply {
            hint = "0"; setSingleLine(); includeFontPadding = false; background = null; setPadding(ui.px(11), ui.px(12), ui.px(11), ui.px(12))
            textSize = 28f; typeface = ui.font(400); setTextColor(ui.color(R.color.ink)); inputType = InputType.TYPE_CLASS_NUMBER; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_DONE
            contentDescription = "Uang fisik di laci dalam rupiah"
        }
        val diff = ui.text("\u2014", 12, R.color.pos_change_text, 700)
        input.addTextChangedListener(object : TextWatcher {
            private var busy = false
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: Editable?) {
                if (busy) return
                val v = ClosingRules.parse(s.toString())
                busy = true
                val grouped = v?.let { "%,d".format(it).replace(',', '.') }.orEmpty()
                if (grouped != s.toString()) { input.setText(grouped); input.setSelection(grouped.length) }
                busy = false
                diff.text = if (v == null) "\u2014" else ClosingRules.delta(v - step.expectedRp, ui::rupiah)
                error.text = ""
            }
        })
        val money = ui.row(
            ui.text("Rp", 19, R.color.so_money_sign, 800).also { it.layoutParams = ui.lp(-2, -2, start = 14) },
            input.also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
        ).apply { background = ui.shape(R.color.paper, R.color.pos_field_line, 13, 1.5f) }
        val checks = ui.column(
            check("Pesanan baru dihentikan", true),
            check(if (blockers.isNotEmpty()) "${blockers.size} pesanan masih aktif" else "Tidak ada pesanan aktif", blockers.isEmpty()).also { it.layoutParams = ui.lp(-1, -2, top = 7) },
        )
        val list = if (blockers.isEmpty()) null else ui.column(
            ui.text("Pesanan penghalang closing", 11, R.color.pos_check_warn_text, 800),
            *blockers.map { b -> ui.row(ui.text(b.code, 11, R.color.pos_blocker_text, 700).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, ui.text(b.place, 11, R.color.pos_blocker_text, 400)).apply { setPadding(0, ui.px(7), 0, 0) } }.toTypedArray(),
        ).apply { background = ui.shape(R.color.pos_blocker_bg, R.color.pos_blocker_line, 10); setPadding(ui.px(11), ui.px(9), ui.px(11), ui.px(9)) }
        fun row(label: String, value: View) = ui.row(ui.text(label, 12, R.color.pos_session_sub, 400).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, value).apply { setPadding(0, ui.px(10), 0, ui.px(10)) }
        val note = EditText(activity).apply {
            hint = "Jelaskan perbedaan hasil hitung"; textSize = 11f; typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); minLines = 2; gravity = Gravity.TOP
            background = ui.shape(R.color.paper, R.color.line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); setHintTextColor(ui.color(R.color.muted))
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        }
        val paper = CheckBox(activity).apply { isChecked = true; buttonTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf)); setPadding(ui.px(8), 0, 0, 0)
            text = "Semua catatan kertas sudah dimasukkan"; textSize = 11f; typeface = ui.font(800); setTextColor(ui.color(R.color.pos_paper_text)) }
        // FR74: failed/unknown tickets must be acknowledged before closing. Added next to ClosingRules, which stays untouched.
        val ack = CheckBox(activity).apply { isChecked = false; buttonTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf)); setPadding(ui.px(8), 0, 0, 0)
            text = "Saya sudah memeriksa tiket di atas dan menanganinya secara manual"; textSize = 11f; typeface = ui.font(800); setTextColor(ui.color(R.color.pos_red_text)); minimumHeight = ui.px(48) }
        fun fail(message: String?): Boolean { if (message != null) error.text = message; return message == null }
        val foot = footer(
            outline("Simpan hitung", 12) { if (fail(ClosingRules.validateCount(input.text.toString(), step.expectedRp, note.text.toString()))) { d.dismiss(); save(input.text.toString(), note.text.toString().trim()) } },
            if (blockers.isNotEmpty()) primary("Tangani pesanan") { d.dismiss(); goQueue() }
            else primary("Selesaikan closing") { if (fail(ClosingRules.validateFinal(input.text.toString(), step.expectedRp, note.text.toString(), 0, paper.isChecked) ?: com.thekujie.pos.domain.PrintJobRules.closingAckError(unresolvedTickets.size, ack.isChecked))) { d.dismiss(); finish(input.text.toString(), note.text.toString().trim(), paper.isChecked) } },
        )
        val views = mutableListOf<View>(header("Tutup sesi") { d.dismiss(); cancel() }, checks)
        list?.let { views += it.also { v -> v.layoutParams = ui.lp(-1, -2, top = 12) } }
        if (unresolvedTickets.isNotEmpty()) {
            views += ui.column(
                ui.text("Tiket kerja belum pasti sampai (${unresolvedTickets.size})", 11, R.color.pos_check_warn_text, 800),
                *unresolvedTickets.map { ui.text(it, 11, R.color.pos_blocker_text, 400).also { v -> v.layoutParams = ui.lp(-1, -2, top = 5) } }.toTypedArray(),
                ack.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            ).apply { background = ui.shape(R.color.pos_blocker_bg, R.color.pos_blocker_line, 10); setPadding(ui.px(11), ui.px(9), ui.px(11), ui.px(9)); layoutParams = ui.lp(-1, -2, top = 12) }
        }
        views += listOf(
            ui.text("Uang fisik di laci", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            money.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 7) },
            row("Saldo seharusnya", ui.money(ui.rupiah(step.expectedRp), 12, R.color.pos_change_text, 700)),
            row("Selisih", diff),
            ui.text("Alasan selisih  \u00b7 Jika berbeda", 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            note.also { it.layoutParams = ui.lp(-1, -2, top = 5) },
            paper.also { it.layoutParams = ui.lp(-1, -2, top = 8) },
            ui.text("Selisih dicatat tanpa transaksi kas fiktif.", 10, R.color.pos_hint, 400).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        )
        // Body scrolls so the focused field stays visible above the keyboard; error and footer stay pinned and always reachable.
        step.draft?.let { dr ->
            input.setText("%,d".format(dr.physicalRp).replace(',', '.')); input.setSelection(input.text.length)
            note.setText(dr.note)
            error.text = ""
        }
        val pinned = ui.column(error, foot).apply { setPadding(ui.px(24), 0, ui.px(24), ui.px(24)) }
        d = ui.dialog(card(*views.toTypedArray()).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)) }, 575, pinned = pinned)
        d.setOnCancelListener { cancel() }
        d.show()
        return d
    }
}

package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.Window
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import com.thekujie.pos.R
import com.thekujie.pos.domain.ClosingRules

/** Mockup `sessionOpening` + review: step 1 count the drawer, step 2 confirm. Nothing is sent until "Konfirmasi buka sesi". */
class OpeningDialog(private val activity: Activity, private val staffName: String, private val previousRp: Long?, private val confirm: (cash: Long, reason: String) -> Unit) {
    private val ui = PosUi(activity)
    private var amount = ""
    private var note = ""

    private fun icon(res: Int, color: Int, size: Int) = ImageView(activity).apply {
        setImageResource(res); setColorFilter(ui.color(color)); layoutParams = LinearLayout.LayoutParams(ui.px(size), ui.px(size))
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    private fun delta(diff: Long?, different: Boolean, iconRes: Int) = ui.row(
        icon(iconRes, if (different) R.color.so_diff_text else R.color.so_delta_text, 15),
        ui.text("Selisih dari closing", 11, if (different) R.color.so_diff_text else R.color.so_delta_text, 400).also { it.layoutParams = ui.lp(0, -2, weight = 1f, start = 6) },
        ui.text(when { diff == null -> "Opening pertama"; else -> ClosingRules.delta(diff, ui::rupiah) }, 12, if (different) R.color.so_diff_text else R.color.so_delta_text, 700),
    ).apply { background = ui.shape(if (different) R.color.so_diff_bg else R.color.so_delta_bg, radius = 9); setPadding(ui.px(10), ui.px(9), ui.px(10), ui.px(9)); minimumHeight = ui.px(39) }

    private fun reference() = ui.column(
        icon(R.drawable.ic_wallet, R.color.so_icon_fg, 22).apply { setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); background = ui.shape(R.color.so_icon_bg, radius = 13); layoutParams = LinearLayout.LayoutParams(ui.px(42), ui.px(42)) },
        ui.text("Laci kasir", 18, R.color.so_ref_title, 900).also { it.layoutParams = ui.lp(-2, -2, top = 11) },
        ui.column(
            ui.text("Closing sebelumnya", 11, R.color.pos_session_sub, 400),
            ui.money(previousRp?.let(ui::rupiah) ?: "\u2014", 24, R.color.so_ref_title, 800),
            ui.text(if (previousRp != null) "Closing terakhir" else "Belum ada sesi sebelumnya", 10, R.color.pos_session_sub, 400),
        ).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
        ui.row(icon(R.drawable.ic_user, R.color.so_staff, 15), ui.column(ui.text(staffName, 12, R.color.so_staff, 400), ui.text("Petugas opening", 10, R.color.so_note, 400)).also { it.layoutParams = ui.lp(-2, -2, start = 7) }).also { it.layoutParams = ui.lp(-1, -2, top = 17) },
        ui.text("Kas kafe tidak termasuk hitungan ini.", 10, R.color.so_note, 400).also { it.layoutParams = ui.lp(-1, -2, top = 20) },
    ).apply { setBackgroundColor(ui.color(R.color.so_ref_bg)); setPadding(ui.px(20), ui.px(23), ui.px(20), ui.px(23)) }

    private fun heading(step: Int, title: String, sub: String) = ui.column(
        ui.row(ui.text(title, 19, R.color.ink, 800).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.text("$step / 2", 10, R.color.so_step, 700).apply { background = ui.shape(R.color.so_step_bg, radius = 6); setPadding(ui.px(7), ui.px(3), ui.px(7), ui.px(3)) }),
        ui.text(sub, 11, R.color.so_sub, 400),
    )

    fun show() = step1()

    private fun frame(left: View, form: View, footLeft: String, vararg buttons: View, d: Dialog): View {
        val body = ui.row(left.also { it.layoutParams = ui.lp(ui.px(220), -1) }, form.also { it.layoutParams = ui.lp(0, -1, weight = 1f) }, gravity = Gravity.TOP)
                val header = ui.row(ui.text("Buka sesi", 23, R.color.ink, 900).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.text("\u00d7", 22, R.color.ink, 400, Gravity.CENTER).apply { background = ui.shape(R.color.soft, radius = 17).also { (it as android.graphics.drawable.GradientDrawable).shape = android.graphics.drawable.GradientDrawable.OVAL }; isClickable = true; contentDescription = "Tutup"; setOnClickListener { d.dismiss() }; layoutParams = ui.lp(ui.px(34), ui.px(34)) },
        ).apply { setPadding(ui.px(22), ui.px(19), ui.px(22), ui.px(19)) }
        val foot = ui.row(
            icon(R.drawable.ic_wifi, R.color.so_online, 14), ui.text("Online", 11, R.color.so_online, 400).also { it.layoutParams = ui.lp(0, -2, weight = 1f, start = 6) },
            *buttons,
        ).apply { setPadding(ui.px(21), ui.px(14), ui.px(21), ui.px(14)); setBackgroundColor(ui.color(R.color.paper)) }
        buttons.forEachIndexed { i, b -> b.layoutParams = ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 9) }
        val rule = View(activity).apply { setBackgroundColor(ui.color(R.color.so_line)); layoutParams = LinearLayout.LayoutParams(-1, 1) }
        // Whole card scrolls so a focused field stays visible above the keyboard.
        return ScrollView(activity).apply {
            isVerticalScrollBarEnabled = false
            addView(ui.column(header, body, rule, foot).apply { background = ui.shape(R.color.paper, radius = 21) })
        }
    }

    private fun dialog() = Dialog(activity).apply {
        requestWindowFeature(Window.FEATURE_NO_TITLE)
        window?.setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
        window?.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
        setCanceledOnTouchOutside(false)
    }

    private var current: Dialog? = null
    private fun present(d: Dialog, content: View) {
        current?.dismiss(); current = d
        d.setContentView(content)
        d.window?.setLayout(minOf(ui.px(760), (activity.resources.displayMetrics.widthPixels * 0.94f).toInt()), -2)
        d.show()
    }

    private fun outline(label: String, click: () -> Unit) = ui.button(label, 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 15, padV = 10, onClick = click)
    private fun primary(label: String, click: () -> Unit) = ui.button(label, 12, R.color.paper, R.color.leaf, radius = 13, padH = 15, padV = 10, onClick = click)

    private fun step1() {
        val d = current ?: dialog()
        val input = EditText(activity).apply {
            hint = "0"; setSingleLine(); includeFontPadding = false; background = null; setPadding(ui.px(11), ui.px(12), ui.px(11), ui.px(12))
            textSize = 28f; typeface = ui.font(700); setTextColor(ui.color(R.color.ink)); inputType = InputType.TYPE_CLASS_NUMBER; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_DONE
            contentDescription = "Kas awal dalam rupiah"; setText(amount)
        }
        val reason = EditText(activity).apply {
            hint = "Contoh: uang kembalian ditambah"; textSize = 12f; typeface = ui.font(400); setTextColor(ui.color(R.color.so_note_input)); setHintTextColor(ui.color(R.color.pos_hint)); minLines = 2; gravity = Gravity.TOP
            background = ui.shape(R.color.paper, R.color.so_input_line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI; setText(note)
        }
        val error = ui.text("", 11, R.color.pos_red_text, 700)
        val deltaBox = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
        val badge = ui.text("Jika berbeda", 10, R.color.so_badge_text, 700).apply { setPadding(ui.px(6), ui.px(3), ui.px(6), ui.px(3)) }
        fun refresh() {
            val v = ClosingRules.parse(input.text.toString())
            val diff = if (v != null && previousRp != null) v - previousRp else null
            val different = diff != null && diff != 0L
            deltaBox.removeAllViews()
            deltaBox.addView(if (v == null) delta(null, false, R.drawable.ic_scale).also { (it.getChildAt(2) as android.widget.TextView).text = "\u2014" } else delta(diff, different, R.drawable.ic_scale))
            badge.text = if (different) "Wajib" else "Jika berbeda"
            badge.setTextColor(ui.color(if (different) R.color.so_diff_text else R.color.so_badge_text))
            badge.background = if (different) ui.shape(R.color.so_diff_bg, radius = 5) else ui.shape(R.color.so_badge_bg, radius = 5)
        }
        input.addTextChangedListener(object : TextWatcher {
            private var busy = false
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: Editable?) {
                if (busy) return
                busy = true
                val g = ClosingRules.parse(s.toString())?.let { "%,d".format(it).replace(',', '.') }.orEmpty()
                if (g != s.toString()) { input.setText(g); input.setSelection(g.length) }
                busy = false; error.text = ""; refresh()
            }
        })
        val money = ui.row(ui.text("Rp", 19, R.color.so_money_sign, 800).also { it.layoutParams = ui.lp(-2, -2, start = 14) }, input.also { it.layoutParams = ui.lp(0, -2, weight = 1f) })
            .apply { background = ui.shape(R.color.paper, R.color.pos_money_line, 13, 1.5f) }
        val form = ui.column(
            heading(1, "Hitung uang di laci", "Masukkan nominal tunai yang benar-benar ada."),
            ui.text("Kas awal", 12, R.color.so_label, 700).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            money.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 9) },
            deltaBox.also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            ui.row(ui.text("Alasan selisih", 12, R.color.so_label, 700), badge.also { it.layoutParams = ui.lp(-2, -2, start = 8) }).also { it.layoutParams = ui.lp(-1, -2, top = 16) },
            reason.also { it.layoutParams = ui.lp(-1, -2, top = 7) },
            error.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
        ).apply { setPadding(ui.px(25), ui.px(21), ui.px(25), ui.px(8)) }
        refresh()
        val next = primary("Periksa kas awal") {
            val v = ClosingRules.parse(input.text.toString())
            val diff = if (v != null && previousRp != null) v - previousRp else 0L
            when {
                v == null -> error.text = "Isi uang fisik di laci. Boleh Rp0."
                diff != 0L && reason.text.isBlank() -> error.text = "Isi alasan selisih opening."
                else -> { amount = input.text.toString(); note = reason.text.toString().trim(); step2() }
            }
        }
        present(d, frame(reference(), form, "Online", outline("Batal") { d.dismiss() }, next, d = d))
        input.requestFocus()
    }

    private fun step2() {
        val d = current ?: dialog()
        val v = ClosingRules.parse(amount) ?: 0L
        val diff = previousRp?.let { v - it } ?: 0L
        val different = diff != 0L
        val form = ui.column(
            heading(2, "Periksa kas awal", "Pastikan hasil hitung sudah sesuai."),
            ui.column(ui.text("Kas awal laci", 11, R.color.so_review_text, 400), ui.money(ui.rupiah(v), 32, R.color.ink, 800))
                .apply { background = ui.shape(R.color.so_review_bg, R.color.so_review_line, 12); setPadding(ui.px(16), ui.px(14), ui.px(16), ui.px(14)) }.also { it.layoutParams = ui.lp(-1, -2, top = 14) },
            delta(diff, different, if (different) R.drawable.ic_alert else R.drawable.ic_check_circle).also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            ui.column(ui.text("Alasan selisih", 11, R.color.so_sub, 400), ui.text(if (note.isNotEmpty()) note else "Tidak ada selisih kas.", 12, R.color.so_note_input, 400).also { it.layoutParams = ui.lp(-1, -2, top = 7) }).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            ui.row(icon(R.drawable.ic_info, R.color.so_notice, 12), ui.text("Kas awal dicatat sebagai saldo awal, bukan pendapatan.", 10, R.color.so_notice, 400).also { it.layoutParams = ui.lp(0, -2, weight = 1f, start = 6) }, gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2, top = 18) },
        ).apply { setPadding(ui.px(25), ui.px(21), ui.px(25), ui.px(8)) }
        present(d, frame(reference(), form, "Online", outline("Kembali") { step1() }, primary("Konfirmasi buka sesi") { d.dismiss(); confirm(v, note) }, d = d))
    }
}

package com.thekujie.pos.ui

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.ImageView
import android.widget.LinearLayout
import com.thekujie.pos.R

/** Mockup `sessionGate()`: full-pane card shown while POS cannot take orders (not opened, closed, or orders stopped). */
class SessionGate(private val activity: Activity) {
    private val ui = PosUi(activity)

    private fun center(v: View, top: Int = 0) = v.also { it.layoutParams = LinearLayout.LayoutParams(-2, -2).apply { gravity = Gravity.CENTER_HORIZONTAL; topMargin = ui.px(top) } }

    /** [stopped]: session open but orders stopped. [canOpen]: role may run opening. */
    fun view(stopped: Boolean, pill: String, code: String, canOpen: Boolean, onOpen: () -> Unit, onQueue: () -> Unit, onClosing: () -> Unit, onInfo: () -> Unit, onResume: () -> Unit = {}): View {
        val short = activity.resources.displayMetrics.let { it.heightPixels / it.density < 480f }
        val glyph = ImageView(activity).apply {
            setImageResource(if (stopped) R.drawable.ic_pause else R.drawable.ic_wallet)
            setColorFilter(ui.color(if (stopped) R.color.gate_warn_fg else R.color.gate_icon_fg))
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            val pad = if (short) 16 else 25; setPadding(ui.px(pad), ui.px(pad), ui.px(pad), ui.px(pad))
            background = ui.shape(if (stopped) R.color.gate_warn_bg else R.color.gate_icon_bg, radius = 25)
            layoutParams = LinearLayout.LayoutParams(ui.px(if (short) 56 else 76), ui.px(if (short) 56 else 76))
        }
        val halo = LinearLayout(activity).apply {
            background = ui.shape(if (stopped) R.color.gate_warn_halo else R.color.gate_halo, radius = 35)
            setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); addView(glyph)
        }
        val pillView = ui.text(pill, 10, if (stopped) R.color.pos_check_warn_text else R.color.pos_session_text, 800, Gravity.CENTER).apply {
            background = ui.shape(if (stopped) R.color.pos_check_warn_bg else R.color.pos_pill_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5))
        }
        val col = ui.column(
            center(halo),
            center(pillView, if (short) 8 else 14),
            center(ui.text(if (stopped) "Pesanan baru dihentikan" else "Mulai sesi operasional", if (short) 22 else 29, R.color.ink, 900, Gravity.CENTER), if (short) 8 else 12),
            center(ui.text(if (stopped) "Selesaikan pesanan yang sudah masuk sebelum menutup sesi." else "Hitung kas awal di laci sebelum menerima pesanan.", 13, R.color.pos_session_sub, 400, Gravity.CENTER), 8),
        )
        if (stopped) col.addView(center(ui.column(
            ui.text(if (code.isEmpty()) "Sesi berjalan" else "S-" + code.take(6).uppercase(), 14, R.color.ink, 700),
            ui.text("Sesi aktif", 11, R.color.pos_session_sub, 400).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
        ).apply { background = ui.shape(R.color.paper, R.color.gate_id_line, 12); setPadding(ui.px(21), ui.px(13), ui.px(21), ui.px(13)) }, 20))
        val outline = { label: String, size: Int, click: () -> Unit -> ui.button(label, size, R.color.pos_outline_text, R.color.paper, R.color.ks_btn_line, radius = 13, padH = if (size == 13) 19 else 14, padV = if (size == 13) 12 else 10, onClick = click).apply { minimumHeight = ui.px(48) } }
        val solid = { label: String, click: () -> Unit -> ui.button(label, 13, R.color.paper, R.color.leaf, radius = 13, padH = 19, padV = 12, onClick = click).apply { minimumHeight = ui.px(48); layoutParams = ui.lp(-2, -2, start = 9) } }
        val actions = if (stopped) ui.row(outline("Lihat pesanan aktif", 13, onQueue), outline("Lanjutkan pesanan", 13, onResume).also { it.layoutParams = ui.lp(-2, -2, start = 9) }, solid("Lanjutkan closing", onClosing)).also { row -> if (short) row.addView(outline("Detail sesi", 12, onInfo).also { it.layoutParams = ui.lp(-2, -2, start = 9) }) }
        else if (canOpen) ui.row(solid("Buka sesi", onOpen).also { it.layoutParams = ui.lp(-2, -2) })
        else ui.row(ui.text("Opening dilakukan kasir yang berwenang.", 12, R.color.muted, 400))
        col.addView(center(actions, if (short) 12 else 24))
        if (stopped && !short) col.addView(center(outline("Detail sesi", 12, onInfo), 24))
        col.gravity = Gravity.CENTER_HORIZONTAL
        return col.apply { val pad = if (short) 12 else 24; setPadding(ui.px(24), ui.px(pad), ui.px(24), ui.px(pad)) }
    }
}

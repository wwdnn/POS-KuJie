package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.EditText
import android.widget.FrameLayout
import com.thekujie.pos.R
import com.thekujie.pos.application.QuarantineController
import com.thekujie.pos.application.QuarantineState

/** FR96 "Perlu diperiksa": admin-only list of quarantined offline actions, each with cause, note, Setujui / Tolak. */
class QuarantineDialog(private val activity: Activity, private val controller: QuarantineController) {
    private val ui = PosUi(activity)
    private val host = FrameLayout(activity)
    private val error = ui.text("", 12, R.color.error, 700).apply { visibility = View.GONE; setPadding(ui.px(24), 0, ui.px(24), ui.px(4)) }
    private var dialog: Dialog? = null
    private var note: EditText? = null

    fun show() {
        controller.onState = { s -> activity.runOnUiThread { if (dialog != null) render(s) } }
        val card = ui.card(ui.modalHeader(ui.text("Perlu diperiksa", 22, R.color.ink, 900)) { dismiss() },
            ui.text("Aksi offline yang ditahan server. Keputusan tidak mengulang aksi; catat ulang lewat tindakan biasa.", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 2) },
            host.also { it.layoutParams = ui.lp(-1, -2, top = 10) }).apply { setPadding(ui.px(24), ui.px(24), ui.px(24), ui.px(8)); background = null }
        val footer = ui.column(error, ui.footer(ui.button("Tutup", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { dismiss() }))
        dialog = ui.dialog(card, 600, pinned = footer).apply { setOnCancelListener { dismiss() }; show() }
        render(controller.state); controller.load()
    }

    fun dismiss() { dialog?.dismiss(); dialog = null; controller.select(null) }

    private fun render(s: QuarantineState) {
        error.text = s.error; error.visibility = if (s.error.isEmpty()) View.GONE else View.VISIBLE
        if (s.message.isNotEmpty()) { PosToast.show(activity, s.message); controller.clearMessage() }
        host.removeAllViews()
        val rows = s.items
        val pick = rows?.firstOrNull { it.actionId == s.selected }
        host.addView(when {
            rows == null -> ui.skeleton(2)
            pick != null -> detail(pick, s)
            rows.isEmpty() -> ui.emptyState(R.drawable.ic_cloud_check, "Tidak ada yang perlu diperiksa", "Aksi offline yang ditahan akan tampil di sini.", 0, small = true).also { it.setPadding(0, ui.px(24), 0, ui.px(24)) }
            else -> ui.column(*rows.map { q ->
                ui.row(ui.column(ui.text(q.typeLabel + if (q.summary.isBlank()) "" else " · ${q.summary}", 13, R.color.ink, 800),
                    ui.text(q.reasonLabel, 11, R.color.pos_attention_text).also { it.layoutParams = ui.lp(-2, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                    ui.button("Periksa", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { controller.select(q.actionId) }
                        .also { it.minimumHeight = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48)) }).apply { setPadding(0, ui.px(6), 0, ui.px(6)) }
            }.toTypedArray())
        }, FrameLayout.LayoutParams(-1, -2))
    }

    private fun detail(q: com.thekujie.pos.domain.QuarantineItem, s: QuarantineState): View {
        val input = EditText(activity).apply {
            hint = "Catatan keputusan (opsional)"; contentDescription = "Catatan keputusan"; textSize = ui.sp(14); typeface = ui.font(800); includeFontPadding = false
            setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint)); background = ui.shape(R.color.paper, R.color.pos_optional_line, 12)
            setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); minimumHeight = ui.px(48); inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE; minLines = 2; gravity = Gravity.TOP
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        }.also { note = it }
        fun act(label: String, approved: Boolean, primary: Boolean) = ui.button(label, 12, if (primary) R.color.paper else R.color.pos_outline_text, if (primary) R.color.leaf else R.color.paper,
            if (primary) null else R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { if (!s.busy) controller.resolve(q.actionId, approved, input.text.toString()) }.also { it.minimumHeight = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }
        return ui.column(
            ui.text(q.typeLabel, 14, R.color.ink, 900),
            ui.text(q.reasonLabel + " · diterima ${q.receivedAt.take(16).replace('T', ' ')}", 11, R.color.pos_attention_text).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
            ui.text(q.summary.ifBlank { q.actionId }, 12, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 4) },
            input.also { it.layoutParams = ui.lp(-1, -2, top = 12) },
            ui.row(ui.spacer(), ui.button("Kembali", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { controller.select(null) }.also { it.minimumHeight = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48)) },
                act("Tolak", false, false), act("Setujui", true, true), gravity = Gravity.END or Gravity.CENTER_VERTICAL).also { it.layoutParams = ui.lp(-1, -2, top = 12) },
        )
    }
}

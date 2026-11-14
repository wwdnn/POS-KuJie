package com.thekujie.pos.ui

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.TextView
import com.thekujie.pos.R

/** Mockup `.kc-toast`: pill at top-center under the status bar, colour tells the kind (leaf success, red error, amber warning), gone after a few seconds. */
object PosToast {
    private const val TAG = "pos_toast"
    enum class Kind { SUCCESS, ERROR, WARNING }

    private val errorStarts = listOf("Gagal", "Tidak ada", "Jaringan", "Isi ", "Pilihan ", "Jumlah ", "Kas awal", "Keranjang", "Uang diterima", "Kode pesanan", "Closing check gagal", "Hanya admin")
    private val warnStarts = listOf("Offline", "Masih ", "Tersimpan di perangkat", "Pemesanan sedang", "Menu tidak tersedia", "Pembayaran sebagian", "Pembayaran terlambat", "Masalah dicatat", "Data ", "Template sudah", "Sesi sudah", "Pesanan berubah", "Opening memerlukan")

    /** Kind from the leading words of the message; callers with a certain kind pass it to [show]. */
    fun kindOf(text: String): Kind = when {
        errorStarts.any { text.startsWith(it) } -> Kind.ERROR
        warnStarts.any { text.startsWith(it) } -> Kind.WARNING
        else -> Kind.SUCCESS
    }

    /** Gap under the status bar; never negative inset. */
    fun topMarginPx(insetTop: Int, gapPx: Int) = maxOf(0, insetTop) + gapPx

    fun show(activity: Activity, text: String, kind: Kind = kindOf(text)) {
        if (text.isBlank() || activity.isFinishing || activity.isDestroyed) return
        val ui = PosUi(activity)
        val root = activity.findViewById<FrameLayout>(android.R.id.content)
        root.findViewWithTag<View>(TAG)?.let(root::removeView)
        val (bg, fg) = when (kind) {
            Kind.SUCCESS -> R.color.leaf to R.color.paper
            Kind.ERROR -> R.color.error to R.color.paper
            Kind.WARNING -> R.color.toast_warn_bg to R.color.ink
        }
        val view: TextView = ui.text(text, 13, fg, 800, Gravity.CENTER, lh = 1.3f).apply {
            tag = TAG; elevation = ui.px(8).toFloat(); minimumHeight = ui.px(48); maxWidth = ui.px(520)
            background = ui.shape(bg, radius = 14); isClickable = false
            setPadding(ui.px(18), ui.px(12), ui.px(18), ui.px(12))
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        val inset = @Suppress("DEPRECATION") (root.rootWindowInsets?.systemWindowInsetTop ?: 0)
        // content root already sits below the status bar unless the window draws edge-to-edge; the inset is only added when it does.
        val loc = IntArray(2).also { root.getLocationOnScreen(it) }
        val extra = if (loc[1] >= inset) 0 else inset - loc[1]
        root.addView(view, FrameLayout.LayoutParams(-2, -2, Gravity.TOP or Gravity.CENTER_HORIZONTAL).apply { topMargin = topMarginPx(extra, ui.px(12)) })
        // A landscape cutout inset shifts the content root right; centre on the physical screen, not on the shifted root.
        view.post { val at = IntArray(2).also { view.getLocationOnScreen(it) }; view.translationX = android.util.DisplayMetrics().also { @Suppress("DEPRECATION") activity.windowManager.defaultDisplay.getRealMetrics(it) }.widthPixels / 2f - (at[0] + view.width / 2f) }
        view.announceForAccessibility(text)
        view.postDelayed({ root.removeView(view) }, 3200)
    }
}

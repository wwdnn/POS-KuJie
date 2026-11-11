package com.thekujie.pos.ui

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.TextView
import com.thekujie.pos.R

/** Mockup `.kc-toast`: dark pill at the bottom, announced to screen readers, gone after a few seconds. */
object PosToast {
    private const val TAG = "pos_toast"

    fun show(activity: Activity, text: String) {
        if (text.isBlank() || activity.isFinishing || activity.isDestroyed) return
        val ui = PosUi(activity)
        val root = activity.findViewById<FrameLayout>(android.R.id.content)
        root.findViewWithTag<View>(TAG)?.let(root::removeView)
        val view: TextView = ui.text(text, 12, R.color.paper, 700, Gravity.CENTER_VERTICAL).apply {
            tag = TAG; elevation = ui.px(8).toFloat(); minimumHeight = ui.px(48)
            background = ui.shape(R.color.toast_bg, radius = 14)
            setPadding(ui.px(16), ui.px(12), ui.px(16), ui.px(12))
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        root.addView(view, FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply { bottomMargin = ui.px(16); marginStart = ui.px(100); marginEnd = ui.px(18) })
        view.announceForAccessibility(text)
        view.postDelayed({ root.removeView(view) }, 3200)
    }
}

package com.thekujie.pos.ui

import android.content.Context
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import androidx.annotation.ColorRes
import java.text.NumberFormat
import java.util.Locale

/**
 * POS sizes are the mockup's measured px (1280x800 tablet). Phones (smallest width < 600dp) get the same
 * layout scaled, so proportions never drift from the mockup.
 */
class PosUi(val context: Context) {
    private val density = context.resources.displayMetrics.density
    private val scale = if (context.resources.configuration.smallestScreenWidthDp >= 600) 1f else 0.78f
    private val money = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID")).apply { maximumFractionDigits = 0 }

    fun px(dp: Number) = (dp.toFloat() * scale * density).toInt()
    fun sp(size: Number) = size.toFloat() * scale
    fun color(@ColorRes id: Int) = context.getColor(id)
    fun rupiah(value: Long): String = money.format(value).replace("Rp ", "Rp").replace(" ", "")

    fun shape(@ColorRes fill: Int, @ColorRes stroke: Int? = null, radius: Number = 0, strokeDp: Number = 1) = GradientDrawable().apply {
        setColor(color(fill))
        cornerRadius = px(radius).toFloat()
        if (stroke != null) setStroke(maxOf(1, (strokeDp.toFloat() * density).toInt()), color(stroke))
    }

    fun text(value: CharSequence, size: Number, @ColorRes color: Int, weight: Int = 400, gravity: Int = Gravity.START) = TextView(context).apply {
        text = value; textSize = sp(size); setTextColor(color(color)); this.gravity = gravity
        typeface = if (weight >= 700) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
        includeFontPadding = false
    }

    fun row(vararg children: View, gravity: Int = Gravity.CENTER_VERTICAL) = LinearLayout(context).apply {
        orientation = LinearLayout.HORIZONTAL; this.gravity = gravity; children.forEach(::addView)
    }

    fun column(vararg children: View) = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL; children.forEach(::addView) }

    fun spacer() = View(context).apply { layoutParams = LinearLayout.LayoutParams(0, 0, 1f) }

    /** Rounded tappable pill/button with centered [label]. */
    fun button(label: CharSequence, size: Number, @ColorRes textColor: Int, @ColorRes fill: Int, @ColorRes stroke: Int? = null,
               radius: Number, weight: Int = 800, padH: Number = 13, padV: Number = 8, onClick: () -> Unit) =
        text(label, size, textColor, weight, Gravity.CENTER).apply {
            background = shape(fill, stroke, radius)
            setPadding(px(padH), px(padV), px(padH), px(padV))
            isClickable = true; isFocusable = true
            setOnClickListener { onClick() }
        }

    fun lp(w: Int, h: Int, top: Number = 0, start: Number = 0, weight: Float = 0f) =
        LinearLayout.LayoutParams(w, h, weight).apply { topMargin = px(top); marginStart = px(start) }

    fun wrap() = ViewGroup.LayoutParams.WRAP_CONTENT
    fun match() = ViewGroup.LayoutParams.MATCH_PARENT
}

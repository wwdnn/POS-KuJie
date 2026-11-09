package com.thekujie.pos.ui

import android.app.Dialog
import android.content.Context
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.widget.EditText
import android.widget.ImageView
import android.widget.ScrollView
import android.graphics.Typeface
import android.os.Build
import com.thekujie.pos.R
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
 * POS sizes are the mockup's measured px, used 1:1 as dp/sp: the mockup at 914x411 is the phone layout
 * (no scaling), Nunito bundled in res/font like the mockup's font.
 */
class PosUi(val context: Context) {
    private val density = context.resources.displayMetrics.density
    private val money = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID")).apply { maximumFractionDigits = 0 }

    fun px(dp: Number) = (dp.toFloat() * density).toInt()
    fun sp(size: Number) = size.toFloat()
    /** Mockup font weights 400/600/700/800/900 map to bundled Nunito instances. */
    fun font(weight: Int): Typeface = context.resources.getFont(
        when { weight >= 900 -> R.font.nunito_900; weight >= 800 -> R.font.nunito_800; weight >= 700 -> R.font.nunito_700; weight >= 600 -> R.font.nunito_600; else -> R.font.nunito_400 })

    fun color(@ColorRes id: Int) = context.getColor(id)
    fun rupiah(value: Long): String = money.format(value).replace("Rp ", "Rp").replace(" ", "")

    fun shape(@ColorRes fill: Int, @ColorRes stroke: Int? = null, radius: Number = 0, strokeDp: Number = 1) = GradientDrawable().apply {
        setColor(color(fill))
        cornerRadius = px(radius).toFloat()
        if (stroke != null) setStroke(maxOf(1, (strokeDp.toFloat() * density).toInt()), color(stroke))
    }

    fun text(value: CharSequence, size: Number, @ColorRes color: Int, weight: Int = 400, gravity: Int = Gravity.START, lh: Float = 1.5f) = TextView(context).apply {
        text = value; textSize = sp(size); setTextColor(color(color)); this.gravity = gravity
        typeface = font(weight)
        includeFontPadding = false
        if (Build.VERSION.SDK_INT >= 28) lineHeight = px(size.toFloat() * lh)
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

    fun icon(res: Int, @ColorRes color: Int, size: Int) = ImageView(context).apply {
        setImageResource(res); setColorFilter(color(color)); layoutParams = LinearLayout.LayoutParams(px(size), px(size))
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    /** Mockup show(): 24dp white card, 22sp title, 12sp muted copy. */
    fun card(vararg children: View) = column(*children).apply {
        background = shape(R.color.paper, radius = 25); setPadding(px(24), px(24), px(24), px(24))
    }

    fun modalHeader(title: View, onClose: () -> Unit) = row(
        title.also { it.layoutParams = lp(0, -2, weight = 1f) },
        text("×", 22, R.color.ink, 400, Gravity.CENTER).apply {
            background = shape(R.color.soft, radius = 17).also { it.shape = GradientDrawable.OVAL }
            isClickable = true; contentDescription = "Tutup"; setOnClickListener { onClose() }
            layoutParams = lp(px(34), px(34))
        },
    ).apply { setPadding(0, 0, 0, px(17)) }

    /** Custom-view dialog: scrolls as one card and keeps typed text visible above the keyboard. */
    fun dialog(content: View, widthDp: Int, scroll: Boolean = true): Dialog = Dialog(context).apply {
        requestWindowFeature(android.view.Window.FEATURE_NO_TITLE)
        setContentView(if (scroll) ScrollView(context).apply { addView(content) } else content)
        window?.setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
        window?.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
        window?.setLayout(minOf(px(widthDp), (context.resources.displayMetrics.widthPixels * 0.94f).toInt()), -2)
        setCanceledOnTouchOutside(false)
        noExtractUi(content)
    }

    /** Landscape keyboards go fullscreen and hide the dialog; keep typed text visible in place. */
    private fun noExtractUi(v: View) {
        if (v is EditText) v.imeOptions = v.imeOptions or android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        (v as? ViewGroup)?.let { g -> for (i in 0 until g.childCount) noExtractUi(g.getChildAt(i)) }
    }
}

package com.thekujie.pos.ui

import android.app.Dialog
import android.content.Context
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.graphics.BitmapFactory
import android.view.ViewOutlineProvider
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import com.thekujie.pos.BuildConfig
import java.net.URL
import java.util.concurrent.Executors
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
    val density = context.resources.displayMetrics.density
    private val money = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID")).apply { maximumFractionDigits = 0 }

    fun px(dp: Number) = (dp.toFloat() * density).toInt()
    fun sp(size: Number) = size.toFloat()
    /** Mockup font weights 400/600/700/800/900 map to bundled Nunito instances. */
    fun font(weight: Int): Typeface {
        val w = when { weight >= 900 -> 900; weight >= 800 -> 800; weight >= 700 -> 700; weight >= 600 -> 600; else -> 400 }
        return fonts.getOrPut(w) { context.resources.getFont(when (w) { 900 -> R.font.nunito_900; 800 -> R.font.nunito_800; 700 -> R.font.nunito_700; 600 -> R.font.nunito_600; else -> R.font.nunito_400 }) }
    }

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
        if (Build.VERSION.SDK_INT >= 28) lineHeight = px(size.toFloat() * ImageSizing.lineRatio(lh, context.resources.configuration.fontScale))
    }

    /** Money text: one line, shrinks to fit (down to 60% of [size]) instead of wrapping. */
    fun money(value: CharSequence, size: Number, @ColorRes color: Int, weight: Int = 400, gravity: Int = Gravity.START, lh: Float = 1.5f): TextView {
        val view = FitText(context)
        view.apply {
            text = value; textSize = sp(size); setTextColor(color(color)); this.gravity = gravity
            typeface = font(weight); includeFontPadding = false
            if (Build.VERSION.SDK_INT >= 28) lineHeight = px(size.toFloat() * lh)
            maxLines = 1; setHorizontallyScrolling(false)
        }
        return view
    }

    /** One line; when the text is wider than its box, shrinks to fit (down to 60%) with a single measureText instead of autosize's repeated layouts. */
    class FitText(context: Context) : TextView(context) {
        private var base = 0f
        private val probe = android.text.TextPaint()
        override fun onMeasure(w: Int, h: Int) {
            if (base == 0f) base = textSize
            if (MeasureSpec.getMode(w) != MeasureSpec.UNSPECIFIED) {
                // Measure on a scratch paint at base size: no setTextSize round-trip (each one drops the cached layout + requestLayout).
                probe.set(paint); probe.textSize = base
                val avail = MeasureSpec.getSize(w) - compoundPaddingLeft - compoundPaddingRight
                val want = ImageSizing.fitSize(base, avail.toFloat(), probe.measureText(text, 0, text.length))
                if (want != textSize) setTextSize(android.util.TypedValue.COMPLEX_UNIT_PX, want)
            }
            super.onMeasure(w, h)
        }
    }

    fun row(vararg children: View, gravity: Int = Gravity.CENTER_VERTICAL) = LinearLayout(context).apply {
        orientation = LinearLayout.HORIZONTAL; this.gravity = gravity; children.forEach(::addView)
    }

    /** Dense dialog mode (large font or too little room): fields stack in one column instead of side by side. Pure rule: [ImageSizing.dense]. */
    val dense: Boolean get() = context.resources.displayMetrics.let { ImageSizing.dense(context.resources.configuration.fontScale, it.heightPixels / it.density) }

        /** [dense] for a dialog that stacks [rows] label+field rows. */
    fun denseFor(rows: Int): Boolean = context.resources.displayMetrics.let { ImageSizing.dense(context.resources.configuration.fontScale, it.heightPixels / it.density, rows) }

    /** Two fields side by side, stacked when [dense]. */
    fun pair(first: View, second: View, gapDp: Int = 12): LinearLayout =
        if (dense) column(first.also { it.layoutParams = lp(-1, -2) }, second.also { it.layoutParams = lp(-1, -2, top = gapDp) })
        else row(first.also { it.layoutParams = lp(0, -2, weight = 1f) }, second.also { it.layoutParams = lp(0, -2, start = gapDp, weight = 1f) }, gravity = Gravity.TOP)

    /** Digits sit above the line-box centre (descender room): shift padding so the glyph centre meets the field centre. Call after textSize and typeface are set. */
    fun centerDigits(e: EditText) {
        val d = (0.19f * e.textSize).toInt()   // measured on device: the digit glyph sits ~0.19em above the field centre with this font
        e.setPadding(e.paddingLeft, e.paddingTop + d, e.paddingRight, maxOf(0, e.paddingBottom - d))
    }

    /** Two short fields side by side, also in dense mode (the compact layout for big fonts). */
    fun side(first: View, second: View, gapDp: Int = 12): LinearLayout =
        row(first.also { it.layoutParams = lp(0, -2, weight = 1f) }, second.also { it.layoutParams = lp(0, -2, start = gapDp, weight = 1f) }, gravity = Gravity.TOP)

    fun column(vararg children: View) = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL; children.forEach(::addView) }

    /** Marks a dialog action row so [dialog] pins it above the keyboard. */
    fun <T : View> pin(v: T): T = v.also { it.tag = FOOTER_TAG }

    /**
     * Primary action look: enabled = leaf + white (>=4.5), off = soft green + ink (7.4), never a faded alpha that drops white text to ~2:1.
     * Works for a text button or an icon+text row.
     */
    fun primaryState(v: View, on: Boolean) {
        v.alpha = 1f; v.background = shape(if (on) R.color.leaf else R.color.soft_disabled, radius = 13)
        val ink = color(if (on) R.color.paper else R.color.pos_pay_disabled_text)
        fun tint(x: View) { when (x) { is android.widget.TextView -> x.setTextColor(ink); is ImageView -> x.setColorFilter(ink); is ViewGroup -> for (i in 0 until x.childCount) tint(x.getChildAt(i)) } }
        tint(v)
    }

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

    /**
     * Touch target of at least [min]dp around a visually smaller [view]: the wrapper takes the tap and forwards it,
     * so the look stays 1:1 with the mockup while a thumb on a narrow phone still hits it.
     */
    fun tall(view: View, min: Int = 48, fillWidth: Boolean = false, minWidth: Int = min, gravity: Int = Gravity.CENTER): View = FrameLayout(context).apply {
        minimumHeight = px(min); minimumWidth = px(minWidth)
        // Fixed-size look keeps its size, the wrapper only widens the tap area.
        (view.parent as? ViewGroup)?.removeView(view)
        val params = view.layoutParams
        addView(view, FrameLayout.LayoutParams(if (fillWidth) -1 else params?.width ?: -2, params?.height ?: -2, gravity))
        view.isClickable = false; view.isFocusable = false
        isClickable = true; isFocusable = true
        contentDescription = view.contentDescription
        setOnClickListener { view.performClick() }
    }

    /** Whole search box focuses its field and opens the keyboard, not only the 13dp text line. */
    fun focusOnTap(box: View, field: EditText) {
        box.isClickable = true
        // Focus ring: a thick leaf stroke over the box (foreground), so the focused field is visible beyond the caret.
        val corner = (box.background as? android.graphics.drawable.GradientDrawable)?.cornerRadius ?: 0f
        val ring = android.graphics.drawable.GradientDrawable().apply { setColor(Color.TRANSPARENT); cornerRadius = corner; setStroke(px(2.5), color(R.color.leaf)) }
        val before = field.onFocusChangeListener
        field.setOnFocusChangeListener { v, on -> box.foreground = if (on) ring else null; before?.onFocusChange(v, on) }
        box.setOnClickListener {
            field.requestFocus()
            (context.getSystemService(Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).showSoftInput(field, 0)
        }
    }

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
        // 34dp circle as in the mockup, 48dp tap area; header grows 14dp, bottom padding shrinks 14dp so the content below stays put.
        tall(text("×", 22, R.color.ink, 400, Gravity.CENTER).apply {
            background = shape(R.color.soft, radius = 17).also { it.shape = GradientDrawable.OVAL }
            contentDescription = "Tutup"; setOnClickListener { onClose() }
            layoutParams = lp(px(34), px(34))
        }, gravity = Gravity.END or Gravity.CENTER_VERTICAL).also { it.layoutParams = LinearLayout.LayoutParams(px(48), px(48))},
        gravity = Gravity.CENTER_VERTICAL,
    ).apply { setPadding(0, 0, 0, px(3)); tag = HEADER_TAG }

    /**
     * Dialog frame: fixed header (a leading [modalHeader] is lifted out of [content]), scrolling body, sticky [pinned] footer.
     * Total height is clamped to the window frame (screen minus keyboard under adjustResize) so the footer never leaves the screen.
     */
    fun dialog(content: View, widthDp: Int, scroll: Boolean = true, pinned: View? = null, ime: Boolean = true): Dialog = Dialog(context).apply {
        requestWindowFeature(android.view.Window.FEATURE_NO_TITLE)
        var header: View? = null
        (content as? ViewGroup)?.let { g ->
            val first = g.getChildAt(0)
            if (first?.tag == HEADER_TAG) {
                g.removeView(first)
                header = FrameLayout(context).apply { setPadding(g.paddingLeft, g.paddingTop, g.paddingRight, 0); addView(first) }
                g.setPadding(g.paddingLeft, maxOf(g.paddingTop, px(ImageSizing.LABEL_GAP_DP)), g.paddingRight, g.paddingBottom)   // room so the first label keeps its gap under the header
            }
        }
        // Shared rule: a trailing child tagged [FOOTER_TAG] (the action row) is lifted into the pinned footer, so Simpan/Batal never sit under the keyboard.
        var lifted: View? = null
        if (pinned == null && scroll) (content as? LinearLayout)?.let { g ->
            val last = g.getChildAt(g.childCount - 1)
            if (last?.tag == FOOTER_TAG) {
                g.removeView(last)
                (last.layoutParams as? ViewGroup.MarginLayoutParams)?.topMargin = 0
                lifted = FrameLayout(context).apply { setPadding(g.paddingLeft, px(2), g.paddingRight, px(4)); addView(last, FrameLayout.LayoutParams(-1, -2)) }
                g.setPadding(g.paddingLeft, g.paddingTop, g.paddingRight, px(24))
            }
        }
        // Shared rule: breathing room under the last field so the pinned footer divider never touches it.
        if (pinned != null && scroll) content.setPadding(content.paddingLeft, content.paddingTop, content.paddingRight, maxOf(content.paddingBottom, px(20)))
        val body = if (scroll) object : SettleScroll(context) {
            // Typing makes EditText re-reveal its caret rect; always settle on the whole field plus its label (ImageSizing.focusScroll).
            override fun requestChildRectangleOnScreen(child: View, rect: android.graphics.Rect, immediate: Boolean): Boolean {
                val f = findFocus() as? EditText ?: return super.requestChildRectangleOnScreen(child, rect, immediate)
                settle(f); return true
            }
        }.apply { isVerticalScrollBarEnabled = true; scrollBarStyle = View.SCROLLBARS_OUTSIDE_OVERLAY; isVerticalFadingEdgeEnabled = false; addView(content) } else content
        val footer = (pinned ?: lifted)?.let { column(View(context).apply { setBackgroundColor(color(R.color.pos_cart_line)) }.also { v -> v.layoutParams = lp(-1, 1) }, it) }
        setContentView(DialogFrame(context, header, body, footer, px(4), ImageSizing.minBodyPx(density, context.resources.configuration.fontScale)).apply {
            background = shape(R.color.paper, radius = 25); outlineProvider = roundOutline(25); clipToOutline = true
        })
        window?.setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
        // The window is centered over the full screen height (status bar included): nudge it by half the status bar so it is centered in the visible area, margin 26dp/2 = 13dp above and below.
        // Keyboard up: the window sits flush under the status bar, so its own 12dp top padding is the status-bar air; the frame keeps only 4dp above the keyboard so a label + field + 48dp footer fit.
        window?.decorView?.setPadding(0, px(12), 0, px(6))
        window?.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
        // Shared rule: >=12dp of air above (status bar) and below (keyboard): the frame is 26dp shorter than its window and stays centered.
        window?.setLayout(minOf(px(widthDp), (context.resources.displayMetrics.widthPixels * 0.94f).toInt()), -2)
        setCanceledOnTouchOutside(false)
        noExtractUi(content)
        (pinned ?: lifted)?.let(::noExtractUi)
        if (ime) imeChain(content, (pinned ?: lifted))
    }

    /** Shared IME rule: every field but the last asks Next, the last asks Done (check mark / "Selesai") and closes the keyboard; Search keeps its own action. */
    private fun imeChain(vararg roots: View?) {
        val fields = ArrayList<EditText>()
        fun walk(v: View?) { if (v is EditText) fields.add(v) else (v as? ViewGroup)?.let { g -> for (i in 0 until g.childCount) walk(g.getChildAt(i)) } }
        roots.forEach(::walk)
        // Next must land on the next field, not on a clickable chip/tick the focus search would find first.
        fields.forEach { if (it.id == View.NO_ID) it.id = View.generateViewId() }
        fields.forEachIndexed { i, f -> if (i < fields.lastIndex) f.nextFocusForwardId = fields[i + 1].id }
        fields.forEachIndexed { i, f ->
            val action = f.imeOptions and android.view.inputmethod.EditorInfo.IME_MASK_ACTION
            if (action == android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH) return@forEachIndexed
            val last = i == fields.lastIndex
            val flags = f.imeOptions and android.view.inputmethod.EditorInfo.IME_MASK_ACTION.inv()
            f.imeOptions = flags or (if (last) android.view.inputmethod.EditorInfo.IME_ACTION_DONE else android.view.inputmethod.EditorInfo.IME_ACTION_NEXT)
            if (!last) f.setOnEditorActionListener { _, a, _ -> if (a == android.view.inputmethod.EditorInfo.IME_ACTION_NEXT || a == android.view.inputmethod.EditorInfo.IME_ACTION_UNSPECIFIED) { fields[i + 1].requestFocus(); true } else false }
            if (last) {
                // A multi-line field shows Enter, never Done: drop the multi-line input type but keep its wrapping and line range.
                if (f.inputType and android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE != 0) {
                    val min = f.minLines; val max = f.maxLines
                    f.inputType = f.inputType and android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE.inv()
                    f.setHorizontallyScrolling(false); f.minLines = min; f.maxLines = max
                }
                f.setOnEditorActionListener { v, a, _ ->
                    if (a != android.view.inputmethod.EditorInfo.IME_ACTION_DONE && a != android.view.inputmethod.EditorInfo.IME_ACTION_UNSPECIFIED) false
                    else { v.clearFocus(); (context.getSystemService(Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
                }
            }
        }
    }

    /** Right-aligned action row for a dialog footer: secondary first (left), primary last (right), 8dp apart. */
    /** Scrolls the dialog body to [field] and focuses it: the first invalid field must never stay below the fold. */
    fun reveal(field: View) {
        // A tick box cannot take focus in touch mode, so the open keyboard would keep the dialog squeezed with the box below the fold: close it instead (dialog regrows).
        if (field !is EditText) { field.isFocusableInTouchMode = true; val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager; field.requestFocus(); imm.hideSoftInputFromWindow(field.windowToken, 0); field.postDelayed({ imm.hideSoftInputFromWindow(field.windowToken, 0) }, 120); return }
        field.requestFocus(); field.post { field.requestRectangleOnScreen(android.graphics.Rect(0, -ImageSizing.labelReachPx(density), field.width, field.height + ImageSizing.airBelowPx(density))) } }

    fun footer(vararg actions: View): View = row(*actions.mapIndexed { i, v -> v.also { it.layoutParams = lp(-2, px(48), start = if (i == 0) 0 else 8) } }.toTypedArray(), gravity = Gravity.END or Gravity.CENTER_VERTICAL)
        .apply { setPadding(px(22), px(8), px(22), px(14)) }

    private fun isLabel(v: View?) = v is android.widget.TextView && v !is EditText || v is LinearLayout && v.childCount > 0 && v.getChildAt(0).let { it is android.widget.TextView && it !is EditText }

    private val hintPaint = android.graphics.Paint()
    private fun realBottom(c: View): Int {
        val g = c as? ViewGroup ?: return c.height
        for (i in g.childCount - 1 downTo 0) { val v = g.getChildAt(i); if (v.visibility == View.GONE || (v is android.widget.TextView && v !is EditText && v.text.isNullOrBlank())) continue; return v.bottom + (v.layoutParams as? ViewGroup.MarginLayoutParams)?.bottomMargin.let { it ?: 0 } }
        return 0
    }
    /** Shared scroll hint: a 16dp shadow fades in at the bottom edge of [sv] while content remains below; gone at the end. Call from dispatchDraw. */
    fun drawScrollHint(sv: ScrollView, canvas: android.graphics.Canvas) {
        val c = sv.getChildAt(0) ?: return
        val fade = px(16); val port = sv.height - sv.paddingTop - sv.paddingBottom
        val k = ImageSizing.scrollHint(realBottom(c), port, sv.scrollY, fade)  // bottom padding and empty error lines are air, not content
        if (k <= 0f) return
        val bottom = sv.scrollY + sv.height.toFloat(); val top = bottom - fade
        hintPaint.shader = android.graphics.LinearGradient(0f, top, 0f, bottom, 0x00203C2C, ((0x8C * k).toInt() shl 24) or 0x203C2C, android.graphics.Shader.TileMode.CLAMP)
        canvas.drawRect(0f, top, sv.width.toFloat(), bottom, hintPaint)
    }

    /** ScrollView that keeps the focused field whole, its label visible above it (>=LABEL_GAP_DP from the top edge) and air below. */
    private open inner class SettleScroll(context: Context) : ScrollView(context) {
        private val original = java.util.WeakHashMap<EditText, IntArray>()
        private val hiddenTitles = java.util.WeakHashMap<View, Int>()
        // Shared rule: any focus move (Next key, tap) settles the new field with its label, not only layout changes.
        private val onFocus = android.view.ViewTreeObserver.OnGlobalFocusChangeListener { _, now -> if (now is EditText && generateSequence(now.parent) { it.parent }.any { it === this }) { postDelayed({ settle(now) }, 60); postDelayed({ settle(now) }, 260) } }
        override fun dispatchDraw(canvas: android.graphics.Canvas) { super.dispatchDraw(canvas); drawScrollHint(this, canvas) }
        override fun onAttachedToWindow() { super.onAttachedToWindow(); viewTreeObserver.addOnGlobalFocusChangeListener(onFocus) }
        override fun onDetachedFromWindow() { viewTreeObserver.removeOnGlobalFocusChangeListener(onFocus); super.onDetachedFromWindow() }
        fun settle(f: EditText) {
            val c = getChildAt(0) ?: return
            val port = height - paddingTop - paddingBottom
            if (port <= 0) return
            // Multi-line field taller than the viewport minus its label: cap its lines while the keyboard squeezes the dialog, restore afterwards.
            if (f.minLines > 1 || (f.maxLines in 2..20) || original.containsKey(f)) {
                val o = original.getOrPut(f) { intArrayOf(f.minLines, f.maxLines) }
                // A wrapped hint ignores maxLines unless the field ellipsizes (TextView.getDesiredHeight caps the hint layout only then): without it a 2-line hint kept a 1-line field 183px tall.
                if (f.ellipsize == null) f.ellipsize = android.text.TextUtils.TruncateAt.END
                val lines = ImageSizing.fitLines(o[0], o[1], port - px(44) - px(ImageSizing.LABEL_GAP_DP + ImageSizing.AIR_DP) - f.compoundPaddingTop - f.compoundPaddingBottom, f.lineHeight)
                val min = minOf(o[0], lines)
                if (f.minLines != min || f.maxLines != lines) { f.minLines = min; f.maxLines = lines; f.requestLayout(); c.requestLayout(); requestLayout(); f.post { settle(f) } }
            }
            // A bordered wrapper (money box, search box) is the visible field: measure it, not the bare EditText.
            val fv: View = (f.parent as? View)?.takeIf { it !== c && it.background != null && it.height <= f.height + px(24) } ?: f
            val r = android.graphics.Rect(0, 0, fv.width, fv.height); offsetDescendantRectToMyCoords(fv, r)
            var labelTop = r.top; var v: View = fv
            while (v !== c && v.parent is ViewGroup) {
                val g = v.parent as ViewGroup; val prev = g.indexOfChild(v).let { if (it > 0) g.getChildAt(it - 1) else null }
                if (isLabel(prev) && prev!!.visibility == View.VISIBLE && prev.bottom <= v.top && v.top - prev.top < px(80)) {
                    val q = android.graphics.Rect(0, 0, prev.width, prev.height); offsetDescendantRectToMyCoords(prev, q); labelTop = q.top
                    // A section title right above the label comes along when everything still fits.
                    val gp = g.indexOfChild(prev).let { if (it > 0) g.getChildAt(it - 1) else null }
                    if (gp != null && isLabel(gp) && gp.visibility == View.VISIBLE) {
                        val t = android.graphics.Rect(0, 0, gp.width, gp.height); offsetDescendantRectToMyCoords(gp, t)
                        if (r.bottom - t.top + px(ImageSizing.LABEL_GAP_DP + ImageSizing.AIR_DP) <= port) labelTop = t.top
                        // Shared rule: a section title that cannot come along (keyboard squeeze) is hidden, never left half cut above the label; it returns when the room does.
                        else if (gp is android.widget.TextView && gp !is EditText) { hiddenTitles[gp] = gp.height + ((gp.layoutParams as? ViewGroup.MarginLayoutParams)?.let { it.topMargin + it.bottomMargin } ?: 0); gp.visibility = View.GONE; c.requestLayout(); post { settle(f) }; return }
                    } else if (gp != null && gp.visibility == View.GONE && hiddenTitles.containsKey(gp) && r.bottom - labelTop + hiddenTitles[gp]!! + px(ImageSizing.LABEL_GAP_DP + ImageSizing.AIR_DP) <= port) {
                        hiddenTitles.remove(gp); gp.visibility = View.VISIBLE; c.requestLayout(); post { settle(f) }; return
                    }
                    break
                }
                v = g
            }
            val to = ImageSizing.focusScroll(scrollY, labelTop, r.bottom, port, maxOf(0, c.height - port), px(ImageSizing.LABEL_GAP_DP), px(ImageSizing.AIR_DP))
            // Label still scrolled out although the field is whole: the estimate above was too generous, give up one more line (never below 1).
            if (to > labelTop && f.maxLines > 1 && (f.minLines > 1 || original.containsKey(f)) && r.bottom - labelTop + px(ImageSizing.LABEL_GAP_DP + ImageSizing.AIR_DP) > port) { f.minLines = minOf(f.minLines, f.maxLines - 1); f.maxLines = f.maxLines - 1; f.post { settle(f) }; return }
            if (to != scrollY) scrollTo(0, to)
        }
    }

    private class DialogFrame(context: Context, val header: View?, val body: View, val footer: View?, val margin: Int, val minBody: Int) : ViewGroup(context) {
        private var footerPad: IntArray? = null
        init { header?.let(::addView); addView(body); footer?.let(::addView) }

        override fun onMeasure(widthSpec: Int, heightSpec: Int) {
            val w = MeasureSpec.getSize(widthSpec)
            val screen = resources.displayMetrics.heightPixels
            val size = MeasureSpec.getSize(heightSpec).takeIf { MeasureSpec.getMode(heightSpec) != MeasureSpec.UNSPECIFIED } ?: screen
            val dens = resources.displayMetrics.density
            // Keyboard up (short window): the outer air shrinks to 2dp so label and field keep >=12px each side inside the body.
            val max = minOf(size, screen) - if (minOf(size, screen) - margin < (300 * dens).toInt()) minOf(margin, (2 * dens).toInt()) else margin
            val cw = MeasureSpec.makeMeasureSpec(w, MeasureSpec.EXACTLY)
            var used = 0
            val imeUp = Build.VERSION.SDK_INT >= 30 && (rootView.rootWindowInsets?.isVisible(android.view.WindowInsets.Type.ime()) == true)
            footer?.let {
                // Keyboard up on a short landscape screen: drop the footer's vertical padding (button keeps its 48dp hit area) so the focused field keeps room.
                val d = resources.displayMetrics.density
                val tight = Build.VERSION.SDK_INT >= 30 && (rootView.rootWindowInsets?.isVisible(android.view.WindowInsets.Type.ime()) == true)  // IME visibility is independent of our own padding: no layout feedback loop
                // Keyboard up: the status-bar air above the dialog drops 12dp -> 4dp so label + field keep >=12px each side inside the body.
                rootView.let { r -> val top = ((if (tight) 3 else 12) * d).toInt(); val bot = ((if (tight) 1 else 6) * d).toInt(); if (r.paddingTop != top || r.paddingBottom != bot) r.post { r.setPadding(0, top, 0, bot) } }   // keyboard up: 1dp above it too, so a 1.3x label + 48dp field + footer still keep >=12px each side
                (it as? ViewGroup)?.let { f -> val row = f.getChildAt(f.childCount - 1)
                    if (footerPad == null) footerPad = intArrayOf(row.paddingTop, row.paddingBottom)
                    row.setPadding(row.paddingLeft, if (tight) (ImageSizing.tightFooterPadDp(resources.configuration.fontScale) * d).toInt() else footerPad!![0], row.paddingRight, if (tight) (ImageSizing.tightFooterPadDp(resources.configuration.fontScale) * d).toInt() else footerPad!![1]) }
                it.measure(cw, MeasureSpec.makeMeasureSpec(maxOf(0, max), MeasureSpec.AT_MOST)); used += it.measuredHeight
            }
            header?.let {
                it.measure(cw, MeasureSpec.makeMeasureSpec(maxOf(0, max - used), MeasureSpec.AT_MOST))
                val natural = it.measuredHeight
                // Pure rule: full header, one title line, or hidden: a heading is never left half cut.
                val h = ImageSizing.headerHeight(max - used, natural, (34 * resources.displayMetrics.density).toInt(), minBody)
                if (h != natural) it.measure(cw, MeasureSpec.makeMeasureSpec(h, MeasureSpec.EXACTLY))
                used += it.measuredHeight
            }
            body.measure(cw, MeasureSpec.makeMeasureSpec(maxOf(0, max - used), MeasureSpec.AT_MOST))
            // Shared rule: an overflowing body ends between rows, never through a label or field (the scroll hint shows the rest). Not with the keyboard up: there focus-scroll rules.
            (((body as? ScrollView)?.getChildAt(0)) as? LinearLayout)?.takeIf { !imeUp && it.orientation == LinearLayout.VERTICAL && it.measuredHeight > body.measuredHeight }?.let { c ->
                // Row boundaries (bottom edge of each field row, descending into nested columns) + 12dp air: the cut falls in air, never through a field.
                val air = (ImageSizing.AIR_DP * resources.displayMetrics.density).toInt(); val bottoms = ArrayList<Int>()
                fun walk(g: LinearLayout, top: Int) {
                    var y = top + g.paddingTop; val kids = (0 until g.childCount).map { g.getChildAt(it) }.filter { it.visibility != View.GONE }
                    kids.forEachIndexed { i, v ->
                        val m = v.layoutParams as? ViewGroup.MarginLayoutParams; y += m?.topMargin ?: 0
                        if (v is LinearLayout && v.orientation == LinearLayout.VERTICAL && v.childCount > 1) walk(v, y)
                        else if (!isLabelOnly(v, kids.getOrNull(i + 1))) bottoms.add(y + v.measuredHeight + minOf(air, ((kids.getOrNull(i + 1)?.layoutParams as? ViewGroup.MarginLayoutParams)?.topMargin ?: air / 2) / 2 * 2 - 2))  // inside the gap to the next row, never into it
                        y += v.measuredHeight + (m?.bottomMargin ?: 0)
                    }
                }
                walk(c, 0)
                val snap = ImageSizing.snapPort(body.measuredHeight, c.measuredHeight, bottoms, maxOf(minBody, body.measuredHeight / 2))  // never gives up more than half the body
                if (snap != body.measuredHeight) body.measure(cw, MeasureSpec.makeMeasureSpec(snap, MeasureSpec.EXACTLY))
            }
            setMeasuredDimension(w, used + body.measuredHeight)
        }

        /** A caption whose field follows: cutting after it would strand the label above a hidden field. */
        private fun isLabelOnly(v: View, next: View?) = v is android.widget.TextView && v !is EditText && next != null && (next !is android.widget.TextView || next is EditText)

        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
            var y = 0
            header?.let { it.layout(0, y, r - l, y + it.measuredHeight); y += it.measuredHeight }
            body.layout(0, y, r - l, y + body.measuredHeight); y += body.measuredHeight
            footer?.layout(0, y, r - l, y + footer.measuredHeight)
            // Shared keyboard rule: whenever the frame resizes, the focused field scrolls into the body above the keyboard, with 44dp above it so its label stays visible.
            postDelayed({ (findFocus() as? EditText)?.let { f -> var p = f.parent; while (p != null && p !is SettleScroll) p = p.parent; (p as? SettleScroll)?.settle(f) } }, 120) // after the framework's own focus scroll
        }
    }

    /** Landscape keyboards go fullscreen and hide the dialog; keep typed text visible in place. */
    private fun noExtractUi(v: View) {
        if (v is EditText) v.imeOptions = v.imeOptions or android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        (v as? ViewGroup)?.let { g -> for (i in 0 until g.childCount) noExtractUi(g.getChildAt(i)) }
    }

    /** Mockup `.kc-moneyinput`: "Rp" sign + 28sp digits grouped with dots as typed. */
    fun moneyInput(description: String, onChange: () -> Unit = {}): Pair<View, EditText> {
        val input = EditText(context).apply {
            hint = "0"; setSingleLine(); includeFontPadding = false; background = null; gravity = Gravity.CENTER_VERTICAL; setPadding(px(11), px(if (dense) 8 else 12), px(11), px(if (dense) 8 else 12))
            textSize = sp(if (dense) 22 else 28); typeface = font(400); setTextColor(color(R.color.ink)); setHintTextColor(color(R.color.pos_hint))
            keyListener = android.text.method.DigitsKeyListener.getInstance("0123456789"); contentDescription = description
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        }
        centerDigits(input)
        input.addTextChangedListener(object : android.text.TextWatcher {
            private var busy = false
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) {
                if (busy) return
                busy = true
                val grouped = s.toString().filter(Char::isDigit).toLongOrNull()?.let { "%,d".format(it).replace(',', '.') }.orEmpty()
                if (grouped != s.toString()) { input.setText(grouped); input.setSelection(grouped.length) }
                busy = false; onChange()
            }
        })
        val box = row(text("Rp", 19, R.color.so_money_sign, 800).also { it.layoutParams = lp(-2, -2, start = 14) }, input.also { it.layoutParams = lp(0, -2, weight = 1f) })
            .apply { background = shape(R.color.paper, R.color.pos_field_line, 13, 1.5f) }
        return box to input
    }

    fun roundOutline(radius: Int) = object : ViewOutlineProvider() {
        override fun getOutline(view: View, outline: android.graphics.Outline) { outline.setRoundRect(0, 0, view.width, view.height, px(radius).toFloat()) }
    }

    /**
     * Photo is optional: empty URL keeps the placeholder. Relative paths resolve against the API host.
     * Decoded at thumbnail size on a worker; a reused [into] (new token in its tag) drops the stale result.
     */
    fun loadImage(path: String, into: ImageView, onFail: () -> Unit = {}, onLoaded: () -> Unit = {}) {
        if (path.isEmpty()) return
        val url = if (path.startsWith("http")) path else BuildConfig.API_BASE_URL.trimEnd('/') + path
        val token = Any()
        if (into.tag != null) into.setImageDrawable(null)
        into.tag = token
        val target = (if (into.width > 0) maxOf(into.width, into.height) else maxOf(into.layoutParams?.width ?: 0, into.layoutParams?.height ?: 0))
            .takeIf { it > 0 } ?: px(160)
        val key = url + "@" + ImageSizing.bucket(target)
        cache.get(key)?.let { into.setImageBitmap(it); onLoaded(); return }
        images.execute {
            if (into.tag !== token) return@execute
            val bitmap = runCatching { decodeSampled(URL(url).openStream().use { it.readBytes() }, target) }.getOrNull()
            if (bitmap != null) cache.put(key, bitmap)
            into.post { if (into.tag === token) if (bitmap != null) { into.setImageBitmap(bitmap); onLoaded() } else onFail() }
        }
    }

    private fun decodeSampled(bytes: ByteArray, target: Int): android.graphics.Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        val opts = BitmapFactory.Options().apply {
            inSampleSize = ImageSizing.sampleSize(bounds.outWidth, bounds.outHeight, target)
            if (bounds.outMimeType == "image/jpeg") inPreferredConfig = android.graphics.Bitmap.Config.RGB_565
        }
        return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, opts)
    }

    /** Small photo tile (CENTER_CROP, rounded clip); no photo or a failed load shows the dish initial on a soft block, never an icon. */
    /** No-photo block: soft green fading to cream, so it sits quietly beside real photos. */
    fun softBlock(radius: Int) = GradientDrawable(GradientDrawable.Orientation.TL_BR, intArrayOf(color(R.color.soft), color(R.color.cream))).apply { cornerRadius = px(radius).toFloat() }

    fun photoTile(imageUrl: String, name: String, wDp: Int, hDp: Int, radius: Int): View {
        val tile = FrameLayout(context).apply { layoutParams = lp(if (wDp > 0) px(wDp) else -1, px(hDp)); background = softBlock(radius) }
        fun fallback() { if (tile.childCount == 0) tile.addView(text(ImageSizing.initial(name), hDp / 2.8f, R.color.muted, 700, Gravity.CENTER).apply { alpha = 0.7f }, FrameLayout.LayoutParams(-1, -1)) }
        if (imageUrl.isEmpty()) { fallback(); return tile }
        val img = ImageView(context).apply { scaleType = ImageView.ScaleType.CENTER_CROP; clipToOutline = true; outlineProvider = roundOutline(radius) }
        tile.addView(img, FrameLayout.LayoutParams(-1, -1))
        loadImage(imageUrl, img, onFail = { fallback() })
        return tile
    }

    /** Loading placeholder: [count] soft bars, static (no motion) so a slow first fetch does not read as an empty list. */
    fun skeleton(count: Int, rowDp: Int = 56): View = column().apply {
        contentDescription = "Memuat"; importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        repeat(count) { addView(View(context).apply { background = shape(R.color.soft, radius = 13) }, lp(-1, px(rowDp), top = if (it == 0) 0 else 9)) }
    }

    fun emptyState(iconRes: Int, heading: String, message: String, minHeight: Int, small: Boolean = false): View = column(
        if (iconRes == 0) View(context).apply { layoutParams = lp(0, 0) } else icon(iconRes, R.color.pos_session_text, if (small) 18 else 30).apply { val p = if (small) 8 else 17; background = shape(R.color.pos_chip_bg, radius = 32); setPadding(px(p), px(p), px(p), px(p)); layoutParams = lp(px(if (small) 36 else 64), px(if (small) 36 else 64)) },
        text(heading, if (small) 14 else 16, R.color.ink, 900, Gravity.CENTER).also { it.layoutParams = lp(-2, -2, top = if (small) 4 else 12) },
        text(message, 12, R.color.muted, 400, Gravity.CENTER).also { it.layoutParams = lp(-2, -2, top = if (small) 0 else 4) },
    ).apply { gravity = Gravity.CENTER; minimumHeight = px(minHeight); background = shape(R.color.paper, R.color.line, 17) }

    /** Category/filter pills: [items] are id to label pairs. */
    fun chips(items: List<Pair<String, String>>, selected: String, onPick: (String) -> Unit): View {
        val row = row()
        items.forEachIndexed { i, (id, label) ->
            val on = id == selected
            row.addView(tall(button(label, 11, if (on) R.color.paper else R.color.pos_chip_text, if (on) R.color.leaf else R.color.pos_chip_bg, radius = 24) { onPick(id) }.also { it.layoutParams = lp(-2, px(48)) }), lp(-2, -2, start = if (i == 0) 0 else 2))
        }
        return HorizontalScrollView(context).apply { isHorizontalScrollBarEnabled = false; addView(row) }
    }

    fun pager(count: Int, page: Int, size: Int, topDp: Int, unit: String = "menu", compact: Boolean = false, onPage: (Int) -> Unit): View {
        val pages = maxOf(1, (count + size - 1) / size)
        val from = if (count == 0) 0 else page * size + 1
        val numbers = row()
        fun square(label: String, on: Boolean, enabled: Boolean, target: Int) = text(label, 12, if (on) R.color.paper else R.color.ink, 800, Gravity.CENTER).apply {
            background = shape(if (on) R.color.leaf else R.color.paper, if (on) R.color.leaf else R.color.line, 10)
            alpha = if (enabled) 1f else 0.4f; isClickable = enabled
            setOnClickListener { onPage(target) }
        }
        numbers.addView(tall(square("‹", false, page > 0, page - 1).also { it.layoutParams = lp(px(35), px(35)) }), lp(-2, -2))
        for (i in 0 until pages) numbers.addView(tall(square("${i + 1}", i == page, true, i).also { it.layoutParams = lp(px(35), px(35)) }), lp(-2, -2))
        numbers.addView(tall(square("›", false, page < pages - 1, page + 1).also { it.layoutParams = lp(px(35), px(35)) }), lp(-2, -2))
        if (compact && pages <= 1) return View(context).apply { visibility = View.GONE }
        if (compact) return row(
            tall(square("‹", false, page > 0, page - 1).also { it.layoutParams = lp(px(35), px(35)) }),
            text("${page + 1}/$pages", 12, R.color.muted, 800, Gravity.CENTER).also { it.layoutParams = lp(px(36), -2) },
            tall(square("›", false, page < pages - 1, page + 1).also { it.layoutParams = lp(px(35), px(35)) }),
        )
        return row(text("$from–${minOf(count, (page + 1) * size)} dari $count $unit", 11, R.color.muted), spacer(), numbers).apply { setPadding(0, px(topDp), 0, 0) }
    }

    private companion object {
        const val HEADER_TAG = "modal-header"
        const val FOOTER_TAG = "modal-footer"
        val fonts = HashMap<Int, Typeface>()
        val cache = object : android.util.LruCache<String, android.graphics.Bitmap>(ImageSizing.cacheBytes(Runtime.getRuntime().maxMemory())) {
            override fun sizeOf(key: String, value: android.graphics.Bitmap) = value.byteCount
        }
        val images = Executors.newFixedThreadPool(2) { r -> Thread(r, "images").apply { isDaemon = true } }
    }
}

/** Fixed-size card grid: every card gets an exact cell, so re-measure after a resize is cache hits (weighted nested rows re-measured every card text ~5x per pass). */
class CardGrid(context: android.content.Context, private val columns: Int, private val gap: Int, private val cardH: Int) : android.view.ViewGroup(context) {
    private fun cellW(w: Int) = (w - gap * (columns - 1)) / columns
    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val w = MeasureSpec.getSize(widthSpec)
        val cw = MeasureSpec.makeMeasureSpec(cellW(w), MeasureSpec.EXACTLY)
        val ch = MeasureSpec.makeMeasureSpec(cardH, MeasureSpec.EXACTLY)
        for (i in 0 until childCount) getChildAt(i).measure(cw, ch)
        val rows = (childCount + columns - 1) / columns
        setMeasuredDimension(w, if (rows == 0) 0 else rows * cardH + (rows - 1) * gap)
    }
    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val cw = cellW(r - l)
        for (i in 0 until childCount) {
            val x = (i % columns) * (cw + gap); val y = (i / columns) * (cardH + gap)
            getChildAt(i).layout(x, y, x + cw, y + cardH)
        }
    }
    override fun checkLayoutParams(p: LayoutParams?) = true
}

package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.CheckBox
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.MenuController
import com.thekujie.pos.application.MenuScreen
import com.thekujie.pos.application.MenuState
import com.thekujie.pos.domain.GroupDraft
import com.thekujie.pos.domain.MenuAdminRules
import com.thekujie.pos.domain.MenuDraft
import com.thekujie.pos.domain.OptionDraft
import com.thekujie.pos.domain.OptionGroup

/**
 * Admin popups of the Menu page, text 1:1 with mockup drawMenuEditor / libraryDialog / drawGroupEditor / menuactive.
 * Typing only touches the views; the controller draft is refreshed on save or when switching popup, so no redraw per key.
 * A popup is rebuilt only when screen or rev changes.
 */
class MenuEditors(private val activity: Activity, private val controller: MenuController, private val ui: PosUi) {
    private var dialog: Dialog? = null
    private var shown = ""
    private val errorViews = mutableListOf<TextView>()
    private var capture: () -> Unit = {}
    private val saveButtons = mutableListOf<View>()
    private var validate: () -> Unit = {}
    private var firstInvalid: () -> View? = { null }

    fun dismiss() { dialog?.setOnCancelListener(null); dialog?.dismiss(); dialog = null; shown = "" }

    fun render(state: MenuState) {
        if (state.screen == MenuScreen.NONE) return dismiss()
        val key = "${state.screen}:${state.rev}"
        if (key == shown) { errorViews.forEach { it.text = state.formError }; if (state.formError.isNotEmpty()) firstInvalid()?.let(ui::reveal); saveButtons.forEach { it.alpha = if (state.busy) 0.5f else 1f }; validate(); return }
        shown = key; saveButtons.clear(); errorViews.clear(); validate = {}; firstInvalid = { null }
        val old = dialog
        dialog = when (state.screen) {
            MenuScreen.MENU -> menuEditor(state)
            MenuScreen.LIBRARY -> library(state)
            MenuScreen.GROUP -> groupEditor(state)
            MenuScreen.GALLERY -> gallery(state)
            else -> confirm(state)
        }.also { d -> d.setOnCancelListener { controller.closeEditor() }; d.show() }
        old?.setOnDismissListener(null); old?.dismiss()
    }

    // ---------- pieces

    private fun field(hint: String, value: String, desc: String, max: Int = 80, number: Boolean = false) = EditText(activity).apply {
        this.hint = hint; setText(value); contentDescription = desc; setSingleLine(); textSize = ui.sp(14); typeface = ui.font(600)
        setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
        greenFocus(this, this); setPadding(ui.px(12), ui.px(6), ui.px(12), ui.px(6)); minHeight = ui.px(48)
        inputType = if (number) InputType.TYPE_CLASS_NUMBER else InputType.TYPE_CLASS_TEXT
        filters = arrayOf(android.text.InputFilter.LengthFilter(max))
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    /** Input ring turns leaf green on focus (framework default is the blue accent). */
    private fun greenFocus(box: View, input: EditText) {
        fun ring(on: Boolean) { box.background = ui.shape(R.color.paper, if (on) R.color.leaf else R.color.line, 13, 1.5f) }
        ring(input.hasFocus()); input.setOnFocusChangeListener { _, on -> ring(on) }
        if (android.os.Build.VERSION.SDK_INT >= 29) input.textCursorDrawable?.mutate()?.setTint(ui.color(R.color.leaf))
    }

    private fun label(text: String, required: String? = null): View = ui.row(ui.text(text, 11, R.color.muted, 800),
        *(required?.let { arrayOf<View>(ui.text(it, 10, R.color.pos_amber_text, 800).apply { background = ui.shape(R.color.pos_amber_badge, radius = 6); setPadding(ui.px(6), ui.px(2), ui.px(6), ui.px(2)); layoutParams = ui.lp(-2, -2, start = 6) }) } ?: emptyArray())).apply { minimumHeight = ui.px(22) }

    private fun section(title: String, vararg body: View): View = ui.column(ui.text(title, 13, R.color.ink, 900), *body.onEach { (it.layoutParams as? LinearLayout.LayoutParams)?.topMargin = ui.px(8) })
        .apply { background = ui.shape(R.color.soft, radius = 14); setPadding(ui.px(14), ui.px(12), ui.px(14), ui.px(14)) }

    private fun wide() = activity.resources.displayMetrics.let { minOf(700f, it.widthPixels / it.density * 0.94f) } >= 560f

    /** Title-less soft card: keeps the form fields at the very top of the scroll body. */
    private fun plain(body: View): View = ui.column(body).apply { background = ui.shape(R.color.soft, radius = 14); setPadding(ui.px(14), ui.px(12), ui.px(14), ui.px(14)) }

    private fun chipRow(options: List<Pair<String, String>>, selected: () -> Set<String>, single: Boolean, onChange: (Set<String>) -> Unit): View {
        val flow = FlowLayout(activity, ui.px(8))
        fun draw() {
            flow.removeAllViews()
            options.forEach { (id, name) ->
                val on = id in selected()
                flow.addView(ui.tall(ui.text(name, 12, if (on) R.color.paper else R.color.ink, 800, Gravity.CENTER).apply {
                    background = ui.shape(if (on) R.color.leaf else R.color.paper, if (on) R.color.leaf else R.color.line, 12); setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10))
                    contentDescription = name; setOnClickListener { onChange(if (single) setOf(id) else if (on) selected() - id else selected() + id); draw() }
                }, 48))
            }
        }
        draw(); return flow
    }

    private fun title(text: String, close: () -> Unit) = ui.modalHeader(ui.text(text, 22, R.color.ink, 900, lh = 1.2f), close)

    private fun errorLine(text: String) = ui.text(text, 11, R.color.pos_red_text, 700).also { errorViews.add(it); it.layoutParams = ui.lp(-1, -2) }

    private fun btn(label: String, primary: Boolean, icon: Int? = null, danger: Boolean = false, onClick: () -> Unit): View {
        val fg = if (primary || danger) R.color.paper else R.color.pos_outline_text
        val row = ui.row(gravity = Gravity.CENTER).apply {
            background = if (danger) ui.shape(R.color.pos_red_text, radius = 13) else if (primary) ui.shape(R.color.leaf, radius = 13) else ui.shape(R.color.paper, R.color.pos_outline_line, 13)
            setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true; contentDescription = label; setOnClickListener { onClick() }
        }
        if (icon != null) row.addView(ui.icon(icon, fg, 17), ui.lp(ui.px(17), ui.px(17)))
        row.addView(ui.text(label, 12, fg, 800), ui.lp(-2, -2, start = if (icon != null) 6 else 0))
        if (primary) saveButtons.add(row)
        return row
    }

    /** One-row footer (error text takes the free width, so it never adds height): secondary left, primary right; [end] puts both right. */
    private fun footer(secondary: View?, primary: View, error: String, state: MenuState, end: Boolean = false): View {
        val message = errorLine(error).also { it.layoutParams = ui.lp(0, -2, weight = 1f).apply { marginStart = ui.px(8); marginEnd = ui.px(8) } }
        secondary?.layoutParams = ui.lp(-2, ui.px(48))
        primary.layoutParams = ui.lp(-2, ui.px(48), start = if (end) 8 else 0)
        val views = if (end) listOfNotNull(message, secondary, primary) else listOfNotNull(secondary, message, primary)
        return ui.row(*views.toTypedArray()).apply { setPadding(ui.px(20), ui.px(8), ui.px(20), ui.px(8)); background = ui.shape(R.color.paper, radius = 0) }.also { if (state.busy) primary.alpha = 0.5f }
    }

    private fun body(vararg views: View) = ui.column(*views).apply { setPadding(ui.px(20), ui.px(14), ui.px(20), ui.px(8)) }

    // ---------- menu editor

    private fun watch(e: EditText, after: () -> Unit) = e.addTextChangedListener(object : android.text.TextWatcher {
        override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
        override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
        override fun afterTextChanged(s: android.text.Editable?) { after() }
    })

    private fun fieldError() = ui.text("", 11, R.color.pos_red_text, 700).apply { visibility = View.GONE }

    private fun fieldBox(label: View, input: View, error: TextView, weight: Float, start: Int): View = ui.column(label, input.also { it.layoutParams = ui.lp(-1, -2, top = 6) }, error.also { it.layoutParams = ui.lp(-1, -2, top = 3) })
        .apply { layoutParams = ui.lp(0, -2, start = start, weight = weight) }

    private fun radioDot(on: Boolean): View = View(activity).apply {
        layoutParams = ui.lp(ui.px(18), ui.px(18))
        val ring = ui.shape(R.color.paper, if (on) R.color.leaf else R.color.menu_radio_off, 9, 2f).also { it.shape = android.graphics.drawable.GradientDrawable.OVAL }
        background = if (!on) ring else android.graphics.drawable.LayerDrawable(arrayOf(ring, ui.shape(R.color.leaf, radius = 5).also { it.shape = android.graphics.drawable.GradientDrawable.OVAL })).also { it.setLayerInset(1, ui.px(5), ui.px(5), ui.px(5), ui.px(5)) }
    }

    private fun radioChips(options: List<Pair<String, String>>, selected: () -> String, error: TextView, onPick: (String) -> Unit): View {
        val flow = FlowLayout(activity, ui.px(8))
        fun draw() {
            flow.removeAllViews()
            options.forEach { (id, name) ->
                val on = id == selected()
                flow.addView(ui.row(radioDot(on), ui.text(name, 13, if (on) R.color.leaf else R.color.ink, 800).also { it.layoutParams = ui.lp(-2, -2, start = 8) }).apply {
                    background = ui.shape(if (on) R.color.cash_in_bg else R.color.paper, if (on) R.color.menu_radio_line else R.color.ks_btn_line, 24, 1.5f)
                    setPadding(ui.px(14), 0, ui.px(16), 0); minimumHeight = ui.px(48); isClickable = true; contentDescription = name
                    setOnClickListener { onPick(id); error.visibility = View.GONE; draw() }
                })
            }
        }
        draw(); return flow
    }

    private fun checkBox(on: Boolean, desc: String, toggle: (Boolean) -> Unit): View {
        var state = on
        val box = ui.icon(R.drawable.ic_check, R.color.paper, 14).apply { setPadding(ui.px(2), ui.px(2), ui.px(2), ui.px(2)); layoutParams = ui.lp(ui.px(18), ui.px(18)) }
        fun draw() { box.background = ui.shape(if (state) R.color.leaf else R.color.paper, if (state) R.color.leaf else R.color.menu_radio_off, 5, 2f); box.imageAlpha = if (state) 255 else 0 }
        draw()
        return ui.tall(box, 48).apply { contentDescription = desc; setOnClickListener { state = !state; draw(); toggle(state) } }
    }

    private fun menuEditor(state: MenuState): Dialog {
        var d = controller.menuDraft ?: MenuAdminRules.blankMenu("", 0)
        val tab = state.tab
        val name = field("Contoh: Nasi ayam sambal matah", d.name, "Nama menu")
        val (priceBox, price) = ui.moneyInput("Harga dasar")
        if (d.priceRp > 0) price.setText(d.priceRp.toString())
        price.textSize = ui.sp(16); price.setPadding(ui.px(8), 0, ui.px(11), 0); price.minHeight = ui.px(48); priceBox.minimumHeight = ui.px(48)
        greenFocus(priceBox, price); ((priceBox as ViewGroup).getChildAt(0) as TextView).setTextColor(ui.color(R.color.muted))
        val desc = field("Deskripsi singkat (opsional)", d.description, "Deskripsi menu", 500).apply { setSingleLine(false); minLines = 2; maxLines = 2; gravity = Gravity.TOP or Gravity.START; setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); minHeight = ui.px(64) }
        fun digits() = price.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0
        capture = {
            if (tab == "info") d = d.copy(name = name.text.toString(), priceRp = digits(), description = desc.text.toString())
            controller.menuDraft = d
        }
        // side panel (live preview)
        val pName = ui.text(d.name.ifBlank { "Nama menu" }, 14, if (d.name.isBlank()) R.color.pos_hint else R.color.ink, 900, lh = 1.2f).apply { maxLines = 2; ellipsize = android.text.TextUtils.TruncateAt.END }
        val pPrice = ui.money(ui.rupiah(d.priceRp), 14, R.color.menu_price, 800, lh = 1.2f)
        val pDesc = ui.text(d.description.ifBlank { "Deskripsi singkat tampil di sini." }, 11, if (d.description.isBlank()) R.color.pos_hint else R.color.muted, lh = 1.25f).apply { maxLines = 2; ellipsize = android.text.TextUtils.TruncateAt.END; if (d.description.isBlank()) setTypeface(typeface, android.graphics.Typeface.ITALIC) }
        fun live() { pName.text = name.text.toString().ifBlank { "Nama menu" }; pName.setTextColor(ui.color(if (name.text.isBlank()) R.color.pos_hint else R.color.ink))
            pPrice.text = ui.rupiah(digits()); val ds = desc.text.toString(); pDesc.text = ds.ifBlank { "Deskripsi singkat tampil di sini." }; pDesc.setTextColor(ui.color(if (ds.isBlank()) R.color.pos_hint else R.color.muted)); pDesc.setTypeface(null, if (ds.isBlank()) android.graphics.Typeface.ITALIC else android.graphics.Typeface.NORMAL) }
        val icon = ui.photoTile(d.imageUrl, d.name, 44, 44, 12)
        val toggle = if (d.isNew) null else btn(if (d.active) "Nonaktifkan menu" else "Aktifkan menu", false) { capture(); state.catalog.items.find { it.id == d.id }?.let(controller::askActive) }
            ?.also { v -> ((v as ViewGroup).getChildAt(v.childCount - 1) as TextView).setTextColor(ui.color(R.color.menu_deactivate)); v.background = null; v.layoutParams = ui.lp(-1, ui.px(48), top = 2) }
        val reason = ui.text("", 10, R.color.menu_amber_text, 700, lh = 1.2f).also { it.layoutParams = ui.lp(-1, -2, top = 4) }
        val nameErr = fieldError(); val priceErr = fieldError()
        val save = btn("Simpan", true, R.drawable.ic_check) {
            capture(); val x = controller.menuDraft ?: d
            // Dimmed but tappable: an incomplete form says what is missing and scrolls to the first bad field.
            if (x.name.isBlank() || x.priceRp <= 0) {
                val msg = if (x.name.isBlank()) "Nama menu wajib diisi." else "Harga wajib diisi."
                errorViews.forEach { it.text = msg }
                // Side panel is hidden while the keyboard is up, so the message also sits under the field itself.
                (if (x.name.isBlank()) nameErr else priceErr).apply { text = msg; visibility = View.VISIBLE }
                firstInvalid()?.let(ui::reveal)
            }
            else controller.saveMenu(x)
        }.also { it.contentDescription = "Simpan menu"; it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1f) }
        val cancel = btn("Batal", false) { controller.closeEditor() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) }
        val actions = ui.row(cancel, save, gravity = Gravity.END or Gravity.CENTER_VERTICAL)
        val head = ui.row(icon, ui.column(pName, pPrice.also { it.layoutParams = ui.lp(-1, -2, top = 1) }).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) })
        val side = ui.column(head, pDesc.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            errorLine(state.formError).also { it.layoutParams = ui.lp(-1, -2, top = 8) }, reason, actions.also { it.layoutParams = ui.lp(-1, -2, top = 4) })
            .apply { background = ui.shape(R.color.pos_side_bg, R.color.cash_aside_line, 17); setPadding(ui.px(12), ui.px(12), ui.px(12), ui.px(10)); layoutParams = ui.lp(ui.px(212), -2, start = 8) }
        // Separate danger zone: hairline + 14dp gap below Simpan; the tap opens a confirm dialog before anything changes.
        toggle?.let { side.addView(View(activity).apply { setBackgroundColor(ui.color(R.color.cash_aside_line)) }, ui.lp(-1, 1, top = 14)); side.addView(it.also { v -> v.layoutParams = ui.lp(-1, ui.px(48), top = 4) }) }
        // left column
        val segment = ui.row(segmentButton("Informasi menu", tab == "info") { capture(); controller.tab("info") },
            segmentButton("Pilihan ${d.optionGroupIds.size}", tab == "choices") { capture(); controller.tab("choices") }).apply { background = ui.shape(R.color.menu_filter_bg, radius = 14) }
        val content = ui.column(segment.also { it.layoutParams = ui.lp(-1, -2) })
        var arrange: (Boolean) -> Unit = {}
        val dummy = fieldError()
        fun valid(x: MenuDraft) = x.name.isNotBlank() && x.priceRp > 0 && x.categoryId.isNotEmpty() && x.workGroupId.isNotEmpty()
        validate = {
            val x = if (tab == "info") d.copy(name = name.text.toString(), priceRp = digits()) else d
            val ok = valid(x) && !state.busy
            ui.primaryState(save, ok); save.isEnabled = !state.busy; save.isClickable = !state.busy
            val missing = listOfNotNull("nama".takeIf { x.name.isBlank() }, "harga".takeIf { x.priceRp <= 0 }, "kategori".takeIf { x.categoryId.isEmpty() }, "dikerjakan oleh".takeIf { x.workGroupId.isEmpty() })
            reason.text = if (missing.isEmpty()) "" else "Lengkapi: " + missing.joinToString(", ") + "."
        }
        if (tab == "info") {
            val cats = state.catalog.categories.map { it.id to it.name }
            val works = state.workChoices.map { it.id to it.name }
            fun fb(label: View, input: View, weight: Float, start: Int): View = ui.column(label, input.also { it.layoutParams = ui.lp(-1, -2, top = 2) }).apply { layoutParams = ui.lp(0, -2, start = start, weight = weight) }
            val labels = mutableListOf<View>()
            fun lab(t: String, req: Boolean) = label(t, if (req) "Wajib" else null).also { labels.add(it) }
            // One field per row (user rule); Order: nama, harga, deskripsi, kategori, dikerjakan oleh, foto.
            val nameRow = fb(lab("Nama menu", true), name, 1f, 0)
            nameRow.let { it as ViewGroup }.addView(nameErr)
            val priceRow = fb(lab("Harga dasar", true), priceBox, 1f, 0)
            (priceRow as ViewGroup).addView(priceErr)
            val fields = fb(lab("Deskripsi", false), desc, 1f, 0)
            fun group(title: String, chips: View) = ui.column(lab(title, true), chips.also { it.layoutParams = ui.lp(-1, -2, top = 2) })
            // Dense (big font): Nama | Harga share one row so both stay whole above the keyboard.
            if (ui.dense) content.addView(ui.side(nameRow, priceRow, 12), ui.lp(-1, -2, top = 2))
            else { content.addView(nameRow, ui.lp(-1, -2, top = 2)); content.addView(priceRow, ui.lp(-1, -2, top = 4)) }
            // Both required choosers share one row so they stay above the fold on a 411dp-high screen.
            content.addView(ui.row(
                group("Kategori", radioChips(cats, { d.categoryId }, dummy) { d = d.copy(categoryId = it); validate() }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                group("Dikerjakan oleh", radioChips(works, { d.workGroupId }, dummy) { d = d.copy(workGroupId = it); validate() }).also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) }, gravity = Gravity.TOP), ui.lp(-1, -2, top = 4))
            content.addView(fields, ui.lp(-1, -2, top = 12))
            // Photo box: the picture itself, with the 48dp Ganti/Tambah foto button overlaid on its corner (centered when empty).
            val has = d.mediaId.isNotEmpty() || d.imageUrl.isNotEmpty()
            val pick = btn(if (has) "Ganti foto" else "Tambah foto", false) { capture(); controller.gallery() }.also { it.layoutParams = FrameLayout.LayoutParams(-2, ui.px(48), if (has) Gravity.BOTTOM or Gravity.END else Gravity.CENTER).apply { if (has) { marginEnd = ui.px(8); bottomMargin = ui.px(8) } } }
            val photo = FrameLayout(activity).apply {
                background = ui.shape(R.color.soft, R.color.line, 14)
                if (has) addView(ui.photoTile(d.imageUrl, d.name, 0, ImageSizing.photoBoxDp(activity.resources.displayMetrics.heightPixels / ui.density), 14), FrameLayout.LayoutParams(-1, -1))
                addView(pick)
            }
            content.addView(lab("Foto menu", false), ui.lp(-1, -2, top = 12)); content.addView(photo, ui.lp(-1, ui.px(ImageSizing.photoBoxDp(activity.resources.displayMetrics.heightPixels / ui.density)), top = 4))
            watch(name) { live(); validate(); nameErr.visibility = View.GONE }; watch(price) { live(); validate(); priceErr.visibility = View.GONE }; watch(desc) { live() }
            // keyboard up: hide the tab only; labels stay so the focused field keeps its label (the dialog frame scrolls it into view); no re-parenting keeps the keyboard.
            arrange = { c ->
                segment.visibility = if (c) View.GONE else View.VISIBLE
                // Keyboard up leaves ~200px of body: a one-line description box lets its label and the box fit together.
                val one = c || ui.dense; desc.minHeight = ui.px(if (one) 48 else 64); desc.minLines = if (one) 1 else 2; desc.maxLines = if (one) 1 else 2
            }
        } else {
            val count = ui.text("${d.optionGroupIds.size} grup dipilih", 13, R.color.ink, 800)
            val manage = ui.tall(ui.text("Kelola grup", 13, R.color.leaf, 800).apply { paint.isUnderlineText = true; contentDescription = "Kelola grup" }, 48, minWidth = 96).apply { setOnClickListener { capture(); controller.library(true) } }
            content.addView(ui.row(count.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, manage), ui.lp(-1, -2, top = 4))
            if (state.catalog.groups.isEmpty()) content.addView(ui.text("Belum ada grup pilihan.", 12, R.color.muted), ui.lp(-1, -2, top = 4))
            state.catalog.groups.forEach { g ->
                val on = g.id in d.optionGroupIds
                val summary = (if (g.required) "Wajib" else "Opsional") + " · " + MenuAdminRules.ruleHint(g.min, g.max) + " · " + g.choices.joinToString(", ") { it.name }
                val card = ui.row(checkBox(on, "Pilih grup ${g.name}") { c -> d = d.copy(optionGroupIds = if (c) d.optionGroupIds + g.id else d.optionGroupIds - g.id); count.text = "${d.optionGroupIds.size} grup dipilih" },
                    ui.column(ui.text(g.name, 14, R.color.ink, 900), ui.text(summary, 11, R.color.muted).apply { maxLines = 2; ellipsize = android.text.TextUtils.TruncateAt.END }).also { it.layoutParams = ui.lp(0, -2, start = 4, weight = 1f) },
                    btn("Salin", false) { capture(); controller.cloneGroup(g.id) }.also { it.contentDescription = "Salin grup ${g.name}"; it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
                    btn("Ubah", false) { capture(); controller.editGroup(g.id) }.also { it.contentDescription = "Ubah grup ${g.name}"; it.layoutParams = ui.lp(-2, ui.px(48), start = 8) })
                    .apply { background = ui.shape(R.color.paper, R.color.line, 14, 1.5f); setPadding(ui.px(6), ui.px(6), ui.px(10), ui.px(6)) }
                content.addView(card, ui.lp(-1, -2, top = 8))
            }
        }
        firstInvalid = { if (tab != "info") null else if (name.text.isBlank()) name else if (digits() <= 0) price else null }
        validate()
        content.setPadding(0, 0, 0, ui.px(8))
        val scroll = object : android.widget.ScrollView(activity) { override fun dispatchDraw(canvas: android.graphics.Canvas) { super.dispatchDraw(canvas); ui.drawScrollHint(this, canvas) } }.apply {
            viewTreeObserver.addOnGlobalFocusChangeListener { _, f -> if (f is android.widget.EditText) f.post { f.requestRectangleOnScreen(android.graphics.Rect(0, -ImageSizing.labelReachPx(ui.density), f.width, f.height + ImageSizing.labelReachPx(ui.density) / 2), false) } }
            post { scrollTo(0, 0) }
            isVerticalScrollBarEnabled = true; isScrollbarFadingEnabled = false; scrollBarSize = ui.px(4); isVerticalFadingEdgeEnabled = true; setFadingEdgeLength(ui.px(8)); addView(content); setPadding(ui.px(16), ui.px(4), ui.px(8), 0); clipToPadding = false; layoutParams = ui.lp(-1, 0, weight = 1f) }
        val left = ui.column(scroll).apply { layoutParams = ui.lp(0, -1, weight = 1f) }
        val bodyRow = ui.row(left, side, gravity = Gravity.TOP).apply { setPadding(0, ui.px(8), ui.px(16), ui.px(12)) }
        val header = ui.row(ui.text(if (d.isNew) "Buat menu baru" else d.name.ifBlank { "Ubah menu" }, 20, R.color.ink, 900, lh = 1.2f).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            gravity = Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(20), ui.px(4), ui.px(20), ui.px(4)); minimumHeight = ui.px(56); background = BottomLine() }
        return Dialog(activity).apply {
            requestWindowFeature(android.view.Window.FEATURE_NO_TITLE)
            setContentView(EditorFrame(activity, header, bodyRow, ui.px(12), ui.px(330)) { c -> arrange(c); for (i in 0 until side.childCount) side.getChildAt(i).visibility = if (!c || side.getChildAt(i) === actions) View.VISIBLE else View.GONE
                side.setPadding(ui.px(12), ui.px(if (c) 6 else 12), ui.px(12), ui.px(if (c) 6 else 10)); bodyRow.setPadding(0, ui.px(if (c) 4 else 8), ui.px(16), ui.px(if (c) 4 else 12)) }.apply { background = ui.shape(R.color.paper, radius = 25); outlineProvider = ui.roundOutline(25); clipToOutline = true })
            window?.setBackgroundDrawable(android.graphics.drawable.ColorDrawable(android.graphics.Color.TRANSPARENT))
            window?.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
            window?.setLayout(minOf(ui.px(790), (activity.resources.displayMetrics.widthPixels * 0.94f).toInt()), -2)
            setCanceledOnTouchOutside(false)
        }
    }

    private inner class BottomLine : android.graphics.drawable.Drawable() {
        private val paint = android.graphics.Paint().apply { color = ui.color(R.color.line) }
        override fun draw(c: android.graphics.Canvas) { c.drawRect(0f, bounds.bottom - ui.px(1).toFloat(), bounds.right.toFloat(), bounds.bottom.toFloat(), paint) }
        override fun setAlpha(a: Int) {}
        override fun setColorFilter(f: android.graphics.ColorFilter?) {}
        @Deprecated("Deprecated in Java") override fun getOpacity() = android.graphics.PixelFormat.TRANSLUCENT
    }

    /** Header + body fill the window height; with the keyboard up (short frame) header hides and the side panel shrinks to Save. */
    private class EditorFrame(context: android.content.Context, val header: View, val body: View, val margin: Int, val compactBelow: Int, val onCompact: (Boolean) -> Unit) : ViewGroup(context) {
        private var wasCompact = false
        init { addView(header); addView(body) }
        override fun onMeasure(widthSpec: Int, heightSpec: Int) {
            val w = MeasureSpec.getSize(widthSpec)
            val screen = resources.displayMetrics.heightPixels
            val size = MeasureSpec.getSize(heightSpec).takeIf { MeasureSpec.getMode(heightSpec) != MeasureSpec.UNSPECIFIED } ?: screen
            val max = minOf(size, screen) - margin
            val compact = max < compactBelow
            if (compact != wasCompact) { wasCompact = compact; onCompact(compact) }
            val vis = if (compact) View.GONE else View.VISIBLE
            if (header.visibility != vis) header.visibility = vis
            val cw = MeasureSpec.makeMeasureSpec(w, MeasureSpec.EXACTLY)
            // A GONE header must take no height (View.measure still reports one: that was a blank band above the form while typing).
            header.measure(cw, MeasureSpec.makeMeasureSpec(if (compact) 0 else maxOf(0, max), if (compact) MeasureSpec.EXACTLY else MeasureSpec.AT_MOST))
            body.measure(cw, MeasureSpec.makeMeasureSpec(maxOf(0, max - header.measuredHeight), MeasureSpec.EXACTLY))
            setMeasuredDimension(w, header.measuredHeight + body.measuredHeight)
        }
        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
            header.layout(0, 0, r - l, header.measuredHeight)
            body.layout(0, header.measuredHeight, r - l, header.measuredHeight + body.measuredHeight)
            // Same keyboard rule as PosUi.dialog: focused field scrolls into view with 44dp above it so its label stays visible.
            postDelayed({ (findFocus() as? android.widget.EditText)?.let { f -> f.requestRectangleOnScreen(android.graphics.Rect(0, -(resources.displayMetrics.density * 44).toInt(), f.width, f.height), true) } }, 120) // after the framework's own focus scroll
        }
    }

    private fun segmentButton(text: String, on: Boolean, click: () -> Unit) = ui.tall(ui.text(text, 13, if (on) R.color.paper else R.color.ink, 800, Gravity.CENTER).apply {
        if (on) background = ui.shape(R.color.leaf, radius = 11); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)); contentDescription = text; setOnClickListener { click() }
    }, 48, fillWidth = true).apply { layoutParams = ui.lp(0, -2, weight = 1f); setPadding(ui.px(3), ui.px(3), ui.px(3), ui.px(3)) }

    private fun chips(g: OptionGroup): View {
        val flow = FlowLayout(activity, ui.px(6))
        g.choices.forEach { o -> flow.addView(ui.row(ui.text(o.name, 10, R.color.menu_chip_text, 600), ui.money(if (o.priceRp > 0) "+" + ui.rupiah(o.priceRp) else "Gratis", 10, R.color.leaf, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
            .apply { background = ui.shape(R.color.menu_chip_bg, R.color.menu_chip_line, 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5)) }) }
        return flow
    }

    // ---------- library

    private fun library(state: MenuState): Dialog {
        capture = {}
        val col = body(title("Grup pilihan") { controller.closeEditor() },
            ui.text("Satu grup, beberapa menu. Salin grup bila pilihan atau harganya berbeda.", 12, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 2) })
        if (state.catalog.groups.isEmpty()) col.addView(ui.text("Belum ada grup pilihan.", 12, R.color.muted), ui.lp(-1, -2, top = 12))
        state.catalog.groups.forEach { g ->
            val meta = "${controller.usedBy(g.id)} menu · ${if (g.required) "Wajib" else "Opsional"} · ${MenuAdminRules.ruleHint(g.min, g.max)}"
            val head = ui.row(ui.column(ui.text(g.name, 14, R.color.ink, 900), ui.text(meta, 10, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                btn("Salin", false, R.drawable.ic_square_pen) { controller.cloneGroup(g.id) }.also { it.contentDescription = "Salin untuk aturan berbeda: ${g.name}"; it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
                btn("Ubah", false, R.drawable.ic_square_pen) { controller.editGroup(g.id) }.also { it.contentDescription = "Ubah grup ${g.name}"; it.layoutParams = ui.lp(-2, ui.px(48), start = 8) })
            col.addView(ui.column(head, chips(g).also { it.layoutParams = ui.lp(-1, -2, top = 6) }).apply { background = ui.shape(R.color.soft, radius = 14); setPadding(ui.px(14), ui.px(8), ui.px(10), ui.px(12)) }, ui.lp(-1, -2, top = 8))
        }
        val back = if (state.fromMenu) btn("Kembali ke menu", false) { controller.backToMenu() } else null
        return ui.dialog(col, 700, pinned = footer(back, btn("Grup baru", true, R.drawable.ic_plus) { controller.newGroup() }, state.formError, state))
    }

    // ---------- group editor

    private fun groupEditor(state: MenuState): Dialog {
        var g = controller.groupDraft ?: MenuAdminRules.blankGroup("", "")
        val name = field("Contoh: Ukuran minuman", g.name, "Nama grup", 100)
        val min = field("0", g.min.toString(), "Minimal", 2, number = true)
        val max = field("1", g.max.toString(), "Maksimal", 2, number = true)
        val required = CheckBox(activity).apply { isChecked = g.required; text = "Pelanggan wajib memilih"; textSize = ui.sp(12); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); minHeight = ui.px(48)
            setOnCheckedChangeListener { _, on -> if (on && min.text.toString() == "0") min.setText("1") else if (!on) min.setText("0") } }
        val names = g.options.map { field("Contoh: Large", it.name, "Nama pilihan", 100) }
        val prices = g.options.map { ui.moneyInput("Tambahan harga pilihan").also { (_, e) -> e.textSize = ui.sp(16) } }
        g.options.forEachIndexed { i, o -> if (o.priceRp > 0) prices[i].second.setText(o.priceRp.toString()) }
        capture = {
            g = g.copy(name = name.text.toString(), required = required.isChecked, min = min.text.toString().toIntOrNull() ?: -1, max = max.text.toString().toIntOrNull() ?: 0,
                options = g.options.mapIndexed { i, o -> OptionDraft(o.id, names[i].text.toString(), prices[i].second.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0) })
            controller.groupDraft = g
        }
        val rows = ui.column()
        g.options.forEachIndexed { i, _ ->
            rows.addView(ui.row(ui.text("${i + 1}", 11, R.color.muted, 800).also { it.layoutParams = ui.lp(ui.px(18), -2) }, names[i].also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, prices[i].first.also { it.layoutParams = ui.lp(ui.px(120), -2, start = 8) }), ui.lp(-1, -2, top = 8))
        }
        val uses = controller.usedBy(g.id)
        val col = body(title(if (g.isNew) "Grup pilihan baru" else "Ubah grup pilihan") { controller.closeEditor() })
        val minMax = ui.column(
            ui.column(label("Minimal"), min),
            ui.column(label("Maksimal"), max).apply { layoutParams = ui.lp(-1, -2, top = 8) })
        val hint = ui.text("Opsional: minimal 0. Wajib: minimal 1. Maksimal ${MenuAdminRules.MAX_OPTIONS} pilihan.", 10, R.color.muted)
        val heads = ui.row(
            ui.text("Nama pilihan", 10, R.color.muted, 800).apply { layoutParams = ui.lp(0, -2, start = 26, weight = 1f) },
            ui.text("Tambahan harga", 10, R.color.muted, 800).apply { layoutParams = ui.lp(ui.px(120), -2, start = 8) })
        val add = btn("Tambah pilihan", false, R.drawable.ic_plus) { capture(); controller.addOption() }.apply { layoutParams = ui.lp(-2, ui.px(48), top = 8) }
        val identity = section("Identitas grup", label("Nama grup"), name)
        val rules = section("Aturan pilihan", required, minMax, hint)
        val choices = section("Pilihan & tambahan harga", heads, rows, add)
        // One field per row (like the menu form); every field on its own row.
        col.addView(identity, ui.lp(-1, -2, top = 2)); col.addView(rules, ui.lp(-1, -2, top = 10)); col.addView(choices, ui.lp(-1, -2, top = 10))
        if (uses > 1) col.addView(ui.text("Dipakai $uses menu. Salin untuk aturan berbeda.", 11, R.color.menu_amber_text, 700).apply { background = ui.shape(R.color.kq_amber_icon_bg, radius = 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)) }, ui.lp(-1, -2, top = 10))
        val save = btn(if (uses > 1) "Simpan untuk $uses menu" else "Simpan grup", true) { capture(); controller.saveGroup(controller.groupDraft ?: g) }
        // Simpan stays off until the draft passes the same rules the controller enforces.
        fun live(): GroupDraft = g.copy(name = name.text.toString(), required = required.isChecked, min = min.text.toString().toIntOrNull() ?: -1, max = max.text.toString().toIntOrNull() ?: 0,
            options = g.options.mapIndexed { i, o -> OptionDraft(o.id, names[i].text.toString(), 0) })
        firstInvalid = { if (name.text.isBlank()) name else names.firstOrNull { it.text.isBlank() } ?: if (MenuAdminRules.groupError(live()) != null) min else null }
        validate = { val why = MenuAdminRules.groupError(live()); val ok = why == null; save.isEnabled = ok; save.isClickable = ok; ui.primaryState(save, ok); if (ok && state.busy) save.alpha = 0.5f; errorViews.forEach { it.text = why ?: state.formError } }
        (listOf(name, min, max) + names).forEach { watch(it) { validate() } }
        required.setOnCheckedChangeListener { _, on -> if (on && min.text.toString() == "0") min.setText("1") else if (!on) min.setText("0"); validate() }
        val foot = footer(btn("Kembali", false) { controller.backToLibrary() }, save, state.formError, state)
        validate()
        return ui.dialog(col, 700, pinned = foot)
    }

    // ---------- photo + confirm

    private fun gallery(state: MenuState): Dialog {
        capture = {}
        val upload = ui.column(ui.text("Unggah foto sendiri", 14, R.color.ink, 900), ui.text("JPG, PNG, WebP · maksimal 500 KB", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).apply {
            background = ui.shape(R.color.soft, R.color.line, 14); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)); minimumHeight = ui.px(48); isClickable = true; contentDescription = "Unggah foto sendiri"
            setOnClickListener { activity.startActivityForResult(android.content.Intent(android.content.Intent.ACTION_OPEN_DOCUMENT).setType("image/*").addCategory(android.content.Intent.CATEGORY_OPENABLE).putExtra(android.content.Intent.EXTRA_MIME_TYPES, MenuAdminRules.PHOTO_TYPES.toTypedArray()), PICK_PHOTO) }
        }
        val col = body(title("Pilih foto menu") { controller.closeEditor() }, upload.also { it.layoutParams = ui.lp(-1, -2, top = 4) })
        if (state.busy) col.addView(ui.text("Mengunggah foto…", 11, R.color.muted), ui.lp(-1, -2, top = 10))
        return ui.dialog(col, 480, pinned = footer(btn("Kembali", false) { controller.backToMenu() }, View(activity), state.formError, state))
    }

    private fun confirm(state: MenuState): Dialog {
        capture = {}
        val e = state.confirm
        val off = e?.active != false
        val col = body(title(if (off) "Nonaktifkan menu?" else "Aktifkan menu?") { controller.closeEditor() },
            ui.text(e?.name.orEmpty(), 14, R.color.ink, 900).also { it.layoutParams = ui.lp(-1, -2, top = 4) },
            ui.text(if (off) "Menu tidak muncul pada pesanan baru. Transaksi lama tetap tersimpan." else "Menu ditawarkan lagi. Status tersedia/habis tetap mengikuti pengaturan sebelumnya.", 12, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 8) })
        return ui.dialog(col, 420, pinned = footer(btn("Batal", false) { controller.closeEditor() }, btn(if (off) "Nonaktifkan" else "Aktifkan", !off, danger = off) { controller.confirmActive() }, state.formError, state, end = true))
    }

    companion object { const val PICK_PHOTO = 4711 }
}

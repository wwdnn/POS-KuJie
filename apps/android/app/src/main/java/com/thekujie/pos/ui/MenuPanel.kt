package com.thekujie.pos.ui

import com.thekujie.pos.domain.readCapped
import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.PopupWindow
import android.widget.Toast
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import com.thekujie.pos.R
import com.thekujie.pos.application.MenuController
import com.thekujie.pos.application.MenuState
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.MenuFilter
import com.thekujie.pos.domain.MenuRules

/**
 * Menu page: one toolbar row (search, categories, status, Grup pilihan, +) over a card grid; each card has a 3-dot popover.
 * Admin editors (Ubah, Menu baru, Grup pilihan, aktif/nonaktif) live in [MenuEditors].
 */
class MenuPanel(private val activity: Activity, private val controller: MenuController, private val host: FrameLayout) {
    private val ui = PosUi(activity)
    private val search = EditText(activity)
    private val filters = LinearLayout(activity)
    private val chipsHost = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val gridHost = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val gridScroll = ScrollView(activity)
    private var shortScreen = false
    private var built = false
    private var compact = false
    private var detailDialog: Dialog? = null
    private var lastMessage = ""
    private var popup: PopupWindow? = null
    private val editors = MenuEditors(activity, controller, ui)

    fun start() = controller.load()
    fun dismiss() { cancelSearch(); popup?.dismiss(); detailDialog?.dismiss(); editors.dismiss() }

    /** Photo chosen in the system picker: read off the main thread, size-capped before the controller sees it. */
    fun onPhoto(uri: android.net.Uri?) {
        uri ?: return
        com.thekujie.pos.data.PosServices.network.execute {
            val mime = activity.contentResolver.getType(uri).orEmpty()
            val bytes = runCatching { activity.contentResolver.openInputStream(uri)?.use { it.readCapped(com.thekujie.pos.domain.MenuAdminRules.MAX_PHOTO_BYTES) } }.getOrNull() ?: ByteArray(0)
            controller.pickPhoto(com.thekujie.pos.domain.PickedPhoto(bytes, mime))
        }
    }
    private var cancelSearch = {}

    fun render(state: MenuState) {
        if (!built) build(state)
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        compact = widthDp <= 900f
        filters.removeAllViews()
        listOf(MenuFilter.ACTIVE to "Aktif", MenuFilter.SOLD to "Habis", MenuFilter.INACTIVE to "Nonaktif").forEachIndexed { i, (f, label) ->
            filters.addView(filterButton(f, label, state), ui.lp(-2, -2, start = if (i == 0) 0 else 2))
        }
        chipsHost.removeAllViews()
        chipsHost.addView(ui.chips(listOf("" to "Semua") + state.catalog.categories.map { it.id to it.name }, state.categoryId) { controller.category(it) })
        val scroller = gridScroll
        val top = scroller.scrollY
        gridHost.removeAllViews()
        gridHost.addView(grid(state))
        scroller.post { scroller.scrollTo(0, top) }
        dialog(state)
        editors.render(state)
        if (state.message.isNotEmpty() && state.message != lastMessage) { PosToast.show(activity, state.message); controller.clearMessage() }
        lastMessage = state.message
    }

    private fun build(state: MenuState) {
        built = true
        host.removeAllViews()
        shortScreen = activity.resources.displayMetrics.let { it.heightPixels / it.density } < 480f
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        val side = if (widthDp <= 900f) 15 else 22
        val body = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL; setPadding(ui.px(side), ui.px(8), ui.px(side), ui.px(4)) }
        search.apply {
            hint = "Cari menu…"; contentDescription = "Cari menu yang dikelola"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
            textSize = ui.sp(12); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
            inputType = InputType.TYPE_CLASS_TEXT
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH
            setOnEditorActionListener { v, _, _ -> v.clearFocus(); (activity.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
            cancelSearch = onDebouncedTextChange(SEARCH_DELAY_MS, controller::search)
        }
        val box = ui.row(ui.icon(R.drawable.ic_search, R.color.ink, 19), search.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.line, 14); setPadding(ui.px(12), 0, ui.px(12), 0)
        }
        filters.apply { orientation = LinearLayout.HORIZONTAL; background = ui.shape(R.color.menu_filter_bg, radius = 12); setPadding(ui.px(2), 0, ui.px(2), 0) }
        ui.focusOnTap(box, search)
        // Order, left to right: search, category chips, Aktif/Habis/Nonaktif, Grup pilihan, + (admin only). Narrow screens wrap into two rows.
        val group = if (state.admin) toolbarButton("Grup pilihan", R.drawable.ic_tune, "Grup pilihan") { controller.library(false) } else null
        val add = if (state.admin) ui.row(ui.icon(R.drawable.ic_plus, R.color.paper, 20), gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.leaf, radius = 13); isClickable = true; isFocusable = true; contentDescription = "Menu baru"; setOnClickListener { controller.newMenu() }
        } else null
        if (widthDp >= 760f) {
            body.addView(ui.row(*listOfNotNull(
                box.also { it.layoutParams = ui.lp(ui.px(200), ui.px(48)) },
                chipsHost.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) },
                filters.also { it.layoutParams = ui.lp(-2, -2, start = 8) },
                group?.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
                add?.also { it.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 6) }).toTypedArray()), ui.lp(-1, -2))
        } else {
            body.addView(ui.row(*listOfNotNull(box.also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) },
                group?.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }, add?.also { it.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 6) }).toTypedArray()), ui.lp(-1, -2))
            body.addView(ui.row(chipsHost.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, filters.also { it.layoutParams = ui.lp(-2, -2, start = 8) }), ui.lp(-1, -2, top = 4))
        }
        gridScroll.apply { isVerticalScrollBarEnabled = false; isVerticalFadingEdgeEnabled = true; setFadingEdgeLength(ui.px(24)); addView(gridHost) }
        body.addView(gridScroll, ui.lp(-1, 0, top = 8, weight = 1f))
        host.addView(body, FrameLayout.LayoutParams(-1, -1))
    }

    private fun toolbarButton(label: String, icon: Int, desc: String, onClick: () -> Unit): View =
        ui.row(ui.icon(icon, R.color.pos_outline_text, 16), ui.text(label, 11, R.color.pos_outline_text, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            background = ui.shape(R.color.paper, R.color.pos_outline_line, 13); minimumHeight = ui.px(48); setPadding(ui.px(12), 0, ui.px(12), 0)
            isClickable = true; isFocusable = true; contentDescription = desc; setOnClickListener { onClick() }
        }

    private fun filterButton(filter: MenuFilter, label: String, state: MenuState): View {
        val on = state.filter == filter
        val c = state.counts
        val n = when (filter) { MenuFilter.ACTIVE -> c.active; MenuFilter.SOLD -> c.sold; MenuFilter.INACTIVE -> c.inactive }
        val size = if (compact) 10 else 11
        return ui.tapArea(ui.row(ui.text(label, size, if (on) R.color.leaf else R.color.ink, 800), ui.text("$n", 10, R.color.menu_filter_count, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            if (on) background = ui.shape(R.color.paper, radius = 9)
            setPadding(ui.px(if (compact) 8 else 10), 0, ui.px(if (compact) 8 else 10), 0)
            contentDescription = "Filter $label"; setOnClickListener { controller.filter(filter) }
            layoutParams = ui.lp(-2, ui.px(37))
        })
    }

    private fun grid(state: MenuState): View {
        val shown = state.visible
        if (shown.isEmpty() && !state.loaded) return ui.skeleton(4, 96)
        if (shown.isEmpty()) {
            val searching = state.query.isNotBlank()
            return ui.emptyState(if (searching) R.drawable.ic_search else R.drawable.ic_utensils, if (searching) "Menu tidak ditemukan" else "Belum ada menu",
                if (searching) "Coba nama atau kategori lainnya." else "Tambahkan menu dengan tombol + di atas.", 300)
        }
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        val cols = (widthDp / 210f).toInt().coerceIn(3, 5)
        val gap = if (shortScreen) 10 else 14
        val grid = ui.column().apply { setPadding(0, 0, 0, ui.px(8)) }
        shown.chunked(cols).forEachIndexed { r, group ->
            val row = ui.row(gravity = Gravity.TOP).apply { weightSum = cols.toFloat(); isBaselineAligned = false }
            for (c in 0 until cols) row.addView(group.getOrNull(c)?.let { card(it, state) } ?: View(activity), ui.lp(0, -2, weight = 1f).apply { if (c > 0) marginStart = ui.px(gap) })
            grid.addView(row, ui.lp(-1, -2, top = if (r == 0) 0 else gap))
        }
        return grid
    }

    private fun photo(entry: MenuEntry, state: MenuState, widthDp: Int, heightDp: Int, radius: Int, gray: Boolean = false): View {
        // One neutral placeholder style everywhere (matches the cashier cards).
        val hasPhoto = entry.imageUrl.isNotEmpty()
        val fallbackBg = R.color.soft
        val art = FrameLayout(activity).apply { background = ui.shape(R.color.soft, radius = radius) }
        val iconSize = if (heightDp < 50) 22 else 28
        fun placeholder() = art.addView(ui.icon(R.drawable.ic_utensils, R.color.muted, iconSize), 0, FrameLayout.LayoutParams(ui.px(iconSize), ui.px(iconSize), Gravity.CENTER))
        if (hasPhoto) {
            val img = ImageView(activity).apply { scaleType = ImageView.ScaleType.CENTER_CROP; clipToOutline = true; outlineProvider = ui.roundOutline(radius); if (gray) alpha = 0.6f }
            art.addView(img, FrameLayout.LayoutParams(-1, -1))
            ui.loadImage(entry.imageUrl, img, onFail = { art.background = ui.shape(fallbackBg, radius = radius); placeholder() })
        } else placeholder()
        art.layoutParams = ui.lp(if (widthDp > 0) ui.px(widthDp) else -1, ui.px(heightDp))
        return art
    }

    private fun groupRow(entry: MenuEntry, state: MenuState, size: Int, icon: Int, showCount: Boolean): View {
        val label = MenuRules.groupLabel(entry.workGroupId)
        val n = entry.optionGroupIds.count { id -> state.catalog.groups.any { it.id == id } }
        return ui.row(ui.icon(if (entry.workGroupId == "bar") R.drawable.ic_coffee else R.drawable.ic_cooking_pot, R.color.menu_em, icon),
            ui.text(label + if (showCount) " · $n pilihan" else "", size, R.color.menu_em).also { it.layoutParams = ui.lp(-2, -2, start = 4) })
    }

    /** Photo on top, name, then category tag left and price right. Everything else lives in the 3-dot popover. */
    private fun card(entry: MenuEntry, state: MenuState): View {
        val ok = MenuRules.available(entry, state.pending) && entry.active
        val waiting = entry.id in state.pending
        val cat = state.catalog.categories.find { it.id == entry.categoryId }?.name.orEmpty()
        val art = AspectFrame(activity, if (shortScreen) 0.55f else 0.65f).apply { background = ui.shape(R.color.soft, radius = 14); clipToOutline = true; outlineProvider = ui.roundOutline(14) }
        val placeholder = { art.addView(ui.icon(R.drawable.ic_utensils, R.color.muted, 28), FrameLayout.LayoutParams(ui.px(28), ui.px(28), Gravity.CENTER)) }
        if (entry.imageUrl.isNotEmpty()) {
            val img = ImageView(activity).apply { scaleType = ImageView.ScaleType.CENTER_CROP; if (!entry.active) alpha = 0.55f }
            art.addView(img, FrameLayout.LayoutParams(-1, -1))
            ui.loadImage(entry.imageUrl, img, onFail = { art.removeView(img); placeholder() })
        } else placeholder()
        val badge = when { !entry.active -> "Nonaktif" to R.color.menu_foot; !ok -> "Habis" to R.color.menu_amber_text; waiting -> "Menunggu sinkron" to R.color.menu_amber_text; else -> null }
        badge?.let { (text, color) ->
            art.addView(ui.text(text, 10, color, 800).apply { background = ui.shape(R.color.paper, radius = 8); setPadding(ui.px(8), ui.px(4), ui.px(8), ui.px(4)) },
                FrameLayout.LayoutParams(-2, -2, Gravity.TOP or Gravity.START).apply { setMargins(ui.px(8), ui.px(8), 0, 0) })
        }
        val more = FrameLayout(activity).apply {
            isClickable = true; isFocusable = true; contentDescription = "Opsi ${entry.name}"
            addView(ui.icon(R.drawable.ic_ellipsis, R.color.ink, 20).apply { background = ui.shape(R.color.paper, radius = 16); setPadding(ui.px(6), ui.px(6), ui.px(6), ui.px(6)) },
                FrameLayout.LayoutParams(ui.px(32), ui.px(32), Gravity.CENTER))
            setOnClickListener { popover(it, entry, state, ok) }
        }
        art.addView(more, FrameLayout.LayoutParams(ui.px(48), ui.px(48), Gravity.TOP or Gravity.END))
        val i = Math.floorMod(entry.categoryId.hashCode(), TAGS.size)
        val tag = ui.text(cat.ifEmpty { "Menu" }, 11, TAGS[i].second, 700).apply {
            background = ui.shape(TAGS[i].first, radius = 12); setPadding(ui.px(10), ui.px(4), ui.px(10), ui.px(4)); maxLines = 1; ellipsize = TextUtils.TruncateAt.END
        }
        val name = ui.text(entry.name, 15, R.color.ink, 800, lh = 1.3f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END }
        val foot = ui.row(tag.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, ui.money(ui.rupiah(entry.priceRp), 16, R.color.menu_price, 900).also { it.layoutParams = ui.lp(-2, -2, start = 8) })
        return ui.column(art.also { it.layoutParams = ui.lp(-1, -2) }, name.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, foot.also { it.layoutParams = ui.lp(-1, -2, top = 8) }).apply {
            setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(12))
            background = ui.shape(if (!entry.active) R.color.menu_off_bg else R.color.paper, if (!entry.active) R.color.menu_off_line else R.color.menu_card_line, 18)
            isClickable = true; isFocusable = true; contentDescription = "${if (state.admin) "Ubah" else "Lihat detail"} ${entry.name}"; setOnClickListener { if (state.admin) controller.editMenu(entry) else controller.detail(entry.id) }
        }
    }

    /** Card popover: Tandai habis, and for admin Aktif/Nonaktif. Tapping the card itself opens the editor (admin) or detail. */
    private fun popover(anchor: View, entry: MenuEntry, state: MenuState, ok: Boolean) {
        popup?.dismiss()
        val pop = PopupWindow(activity).apply { isOutsideTouchable = true; isFocusable = true; setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT)); elevation = ui.px(10).toFloat() }
        val box = ui.column().apply { background = ui.shape(R.color.paper, R.color.pos_pop_line, 14); setPadding(ui.px(10), ui.px(6), ui.px(10), ui.px(10)) }
        fun item(label: String, icon: Int, run: () -> Unit) = ui.row(ui.icon(icon, R.color.pos_outline_text, 18), ui.text(label, 12, R.color.pos_outline_text, 700).also { it.layoutParams = ui.lp(-2, -2, start = 10) }, gravity = Gravity.CENTER_VERTICAL).apply {
            minimumHeight = ui.px(48); setPadding(ui.px(10), 0, ui.px(10), 0); isClickable = true; isFocusable = true; contentDescription = "$label, ${entry.name}"
            setOnClickListener { pop.dismiss(); run() }
        }
        // ponytail: "Lihat detail" is off for now; bring back with item("Lihat detail", R.drawable.ic_eye) { controller.detail(entry.id) }.
        if (entry.active) box.addView(item(if (ok) "Tandai habis" else "Jadikan tersedia", if (ok) R.drawable.ic_circle_minus else R.drawable.ic_check_circle) { controller.toggle(entry) }, ui.lp(-1, -2, top = 4))
        if (state.admin) {
            box.addView(item(if (entry.active) "Nonaktifkan" else "Aktifkan", if (entry.active) R.drawable.ic_eye_off else R.drawable.ic_eye) { controller.askActive(entry) }, ui.lp(-1, -2, top = 4))
        }
        pop.contentView = box; pop.width = ui.px(220); pop.height = -2
        pop.showAsDropDown(anchor, 0, ui.px(2), Gravity.END)
        popup = pop
    }

    // ---------- detail dialog (mockup showMenuDetail)

    private fun dialog(state: MenuState) {
        val entry = state.detail?.let { id -> state.catalog.items.find { it.id == id } }
        if (entry == null) { detailDialog?.dismiss(); detailDialog = null; return }
        detailDialog?.dismiss()
        detailDialog = detail(entry, state).also { it.show() }
    }

    private fun detail(entry: MenuEntry, state: MenuState): Dialog {
        val ok = MenuRules.available(entry, state.pending)
        val cat = state.catalog.categories.find { it.id == entry.categoryId }?.name.orEmpty()
        val dm = activity.resources.displayMetrics
        val screenDp = dm.heightPixels / dm.density
        val gridH = minOf(435f, screenDp * 0.92f - 40 - 46).toInt().coerceAtLeast(200)
        val photoW = if (compact) 240 else 290
        val photoH = minOf(if (compact) 300 else 340, gridH)
        val art = FrameLayout(activity).apply { addView(photo(entry, state, 0, photoH, 17).also { it.layoutParams = FrameLayout.LayoutParams(-1, ui.px(photoH)) })
        }
        val pill = ui.text(if (!entry.active) "Nonaktif" else if (ok) "Tersedia" else "Habis", 10, if (ok) R.color.menu_pill_text else R.color.menu_amber_text, 800).apply {
            background = ui.shape(if (ok) R.color.menu_pill_bg else R.color.kq_amber_icon_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5))
        }
        val priceBlock = ui.column(ui.text("Harga dasar", 11, R.color.menu_price_sub), ui.money(ui.rupiah(entry.priceRp), 32, R.color.menu_price, 900, lh = 1.5f).also { it.layoutParams = ui.lp(-2, -2, top = 3) })
            .apply { background = ui.shape(R.color.soft, radius = 14); setPadding(ui.px(14), ui.px(14), ui.px(14), ui.px(14)) }
        val meta = ui.row(groupRow(entry, state, 12, 17, false).also { (it as LinearLayout).getChildAt(1).let { t -> (t as TextView).setTextColor(ui.color(R.color.menu_meta)) } }, ui.spacer(), pill)
        val scrolling = ui.column(
            ui.text(cat.uppercase(), 10, R.color.menu_eyebrow, 800),
            priceBlock.also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            meta.also { it.layoutParams = ui.lp(-1, -2, top = 13) },
            optionGroups(entry, state).also { it.layoutParams = ui.lp(-1, -2, top = 11) })
        val actions = ui.row(*listOfNotNull(
            detailButton("Tutup", null, false) { controller.detail(null) },
            if (state.admin) detailButton("Ubah menu", R.drawable.ic_square_pen, true) { controller.editMenu(entry) }
            else detailButton(if (ok) "Tandai habis" else "Jadikan tersedia", null, false) { controller.toggle(entry) },
        ).toTypedArray(), gravity = Gravity.END or Gravity.CENTER_VERTICAL)
        actions.getChildAt(0).layoutParams = ui.lp(-2, ui.px(48))
        actions.getChildAt(1).layoutParams = ui.lp(-2, ui.px(48), start = 8)
        val body = ui.column(ScrollView(activity).apply { isVerticalScrollBarEnabled = false; addView(scrolling) }.also { it.layoutParams = ui.lp(-1, 0, weight = 1f) }, actions.also { it.layoutParams = ui.lp(-1, -2, top = 14) })
        val grid = ui.row(art.also { it.layoutParams = ui.lp(ui.px(photoW), -2) }, body.also { it.layoutParams = ui.lp(0, -1, start = if (compact) 16 else 22, weight = 1f) }, gravity = Gravity.TOP)
        val root = ui.column(ui.modalHeader(ui.text(entry.name, 22, R.color.ink, 900, lh = 1.2f)) { controller.detail(null) }.also { it.setPadding(0, 0, 0, ui.px(12)) }, grid.also { it.layoutParams = ui.lp(-1, ui.px(gridH)) })
            .apply { background = ui.shape(R.color.paper, radius = 25); setPadding(ui.px(20), ui.px(20), ui.px(20), ui.px(20)) }
        return ui.dialog(root, 810, scroll = false).apply { setOnCancelListener { controller.detail(null) } }
    }

    private fun detailButton(label: String, icon: Int?, primary: Boolean, onClick: () -> Unit): View {
        val fg = if (primary) R.color.paper else R.color.pos_outline_text
        val row = ui.row(gravity = Gravity.CENTER).apply {
            background = if (primary) ui.shape(R.color.leaf, radius = 13) else ui.shape(R.color.paper, R.color.pos_outline_line, 13)
            setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true; setOnClickListener { onClick() }
        }
        if (icon != null) row.addView(ui.icon(icon, fg, 17), ui.lp(ui.px(17), ui.px(17)))
        row.addView(ui.text(label, 12, fg, 800), ui.lp(-2, -2, start = if (icon != null) 6 else 0))
        return row
    }

    private fun optionGroups(entry: MenuEntry, state: MenuState): View {
        val groups = entry.optionGroupIds.mapNotNull { id -> state.catalog.groups.find { it.id == id } }
        if (groups.isEmpty()) return ui.text("Menu ini tanpa variasi atau tambahan.", 11, R.color.muted).apply { background = ui.shape(R.color.menu_notice_bg, radius = 12); setPadding(ui.px(12), ui.px(12), ui.px(12), ui.px(12)) }
        val col = ui.column()
        groups.forEach { g ->
            val tag = ui.text(if (g.required) "Wajib" else "Opsional", 10, if (g.required) R.color.pos_amber_text else R.color.pos_blue, if (g.required) 900 else 800).apply {
                background = ui.shape(if (g.required) R.color.pos_amber_badge else R.color.menu_opt_bg, radius = 6); setPadding(ui.px(6), ui.px(2), ui.px(6), ui.px(2))
            }
            val head = ui.row(ui.icon(R.drawable.ic_tune, R.color.menu_group_icon, 17), ui.text(g.name, 12, R.color.ink, 800).also { it.layoutParams = ui.lp(-2, -2, start = 7) }, tag.also { it.layoutParams = ui.lp(-2, -2, start = 5) })
            val chips = FlowLayout(activity, ui.px(6))
            g.choices.forEach { o ->
                chips.addView(ui.row(ui.text(o.name, 10, R.color.menu_chip_text, 600, lh = 1.3f), ui.money(if (o.priceRp > 0) "+" + ui.rupiah(o.priceRp) else "Gratis", 10, R.color.leaf, 800, lh = 1.3f).also { it.layoutParams = ui.lp(-2, -2, start = 7) }).apply {
                    background = ui.shape(R.color.menu_chip_bg, R.color.menu_chip_line, 8); setPadding(ui.px(8), ui.px(6), ui.px(8), ui.px(6))
                })
            }
            col.addView(ui.column(head.also { it.layoutParams = ui.lp(-1, -2) }, chips.also { it.layoutParams = ui.lp(-1, -2, top = 8) }).apply {
                background = android.graphics.drawable.LayerDrawable(arrayOf(android.graphics.drawable.ColorDrawable(ui.color(R.color.line)))).apply { setLayerHeight(0, maxOf(1, ui.px(1))); setLayerGravity(0, Gravity.TOP) }
                setPadding(0, ui.px(11), 0, ui.px(11))
            }, ui.lp(-1, -2))
        }
        return col
    }
}

/** Frame whose height follows its width, so every card photo has the same shape. */
private class AspectFrame(ctx: android.content.Context, private val ratio: Float) : FrameLayout(ctx) {
    override fun onMeasure(w: Int, h: Int) {
        val width = MeasureSpec.getSize(w)
        super.onMeasure(MeasureSpec.makeMeasureSpec(width, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec((width * ratio).toInt(), MeasureSpec.EXACTLY))
    }
}

/** Category tag colours (background, text), picked by the category id so a category keeps its colour. */
private val TAGS = listOf(R.color.menu_tag0_bg to R.color.menu_tag0_fg, R.color.menu_tag1_bg to R.color.menu_tag1_fg, R.color.menu_tag2_bg to R.color.menu_tag2_fg,
    R.color.menu_tag3_bg to R.color.menu_tag3_fg, R.color.menu_tag4_bg to R.color.menu_tag4_fg, R.color.menu_tag5_bg to R.color.menu_tag5_fg)

/** Left-to-right chips that wrap; the framework has no wrapping layout and a dependency is not worth it for this. */
class FlowLayout(context: android.content.Context, private val gap: Int) : ViewGroup(context) {
    override fun onMeasure(wSpec: Int, hSpec: Int) {
        val maxW = MeasureSpec.getSize(wSpec)
        var x = 0; var y = 0; var rowH = 0
        for (i in 0 until childCount) {
            val c = getChildAt(i); c.measure(MeasureSpec.makeMeasureSpec(maxW, MeasureSpec.AT_MOST), MeasureSpec.UNSPECIFIED)
            if (x > 0 && x + c.measuredWidth > maxW) { x = 0; y += rowH + gap; rowH = 0 }
            x += c.measuredWidth + gap; rowH = maxOf(rowH, c.measuredHeight)
        }
        setMeasuredDimension(maxW, y + rowH)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        val maxW = r - l
        var x = 0; var y = 0; var rowH = 0
        for (i in 0 until childCount) {
            val c = getChildAt(i)
            if (x > 0 && x + c.measuredWidth > maxW) { x = 0; y += rowH + gap; rowH = 0 }
            c.layout(x, y, x + c.measuredWidth, y + c.measuredHeight)
            x += c.measuredWidth + gap; rowH = maxOf(rowH, c.measuredHeight)
        }
    }
}

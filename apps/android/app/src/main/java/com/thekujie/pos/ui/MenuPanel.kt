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
import android.widget.Toast
import com.thekujie.pos.R
import com.thekujie.pos.application.MenuController
import com.thekujie.pos.application.MenuState
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.MenuFilter
import com.thekujie.pos.domain.MenuRules

/**
 * Menu page, 1:1 with mockup `.mm-*` / `.mv-*`: hero, search + status filter, categories, 4 cards per page, detail dialog.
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
    private val editors = MenuEditors(activity, controller, ui)

    fun start() = controller.load()
    fun dismiss() { cancelSearch(); detailDialog?.dismiss(); editors.dismiss() }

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
        if (state.message.isNotEmpty() && state.message != lastMessage) { Toast.makeText(activity, state.message, Toast.LENGTH_SHORT).show(); controller.clearMessage() }
        lastMessage = state.message
    }

    private fun build(state: MenuState) {
        built = true
        host.removeAllViews()
        // Under 480dp tall: hero+toolbar merge into one 56dp row and cards shrink so two full card rows fit; only the grid scrolls.
        shortScreen = activity.resources.displayMetrics.let { it.heightPixels / it.density } < 480f
        val widthDp = activity.resources.displayMetrics.let { it.widthPixels / it.density }
        val side = if (shortScreen) 16 else if (widthDp <= 900f) 15 else 22
        val body = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL; setPadding(ui.px(side), ui.px(if (shortScreen) 4 else 8), ui.px(side), ui.px(if (shortScreen) 4 else 8)) }
        if (!shortScreen) body.addView(hero(state.admin, widthDp <= 900f), ui.lp(-1, -2))
        search.apply {
            hint = "Cari nama menu…"; contentDescription = "Cari menu yang dikelola"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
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
        if (shortScreen) body.addView(shortHeader(state.admin, box, filters), ui.lp(-1, ui.px(56)))
        else body.addView(ui.row(box.also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, filters.also { it.layoutParams = ui.lp(-2, -2, start = if (widthDp <= 900f) 8 else 12) }), ui.lp(-1, -2, top = 8))
        body.addView(chipsHost, ui.lp(-1, -2, top = if (shortScreen) 2 else 8))
        val foot = ui.row(ui.icon(R.drawable.ic_info, R.color.menu_foot, 13), ui.text("Menu nonaktif tidak muncul pada pesanan baru; transaksi lama tetap tersimpan.", 10, R.color.menu_foot).also { it.layoutParams = ui.lp(-2, -2, start = 6) }).apply { minimumHeight = ui.px(25) }
        gridScroll.apply { isVerticalScrollBarEnabled = false; isVerticalFadingEdgeEnabled = true; setFadingEdgeLength(ui.px(24)); addView(gridHost) }
        body.addView(gridScroll, ui.lp(-1, 0, top = 4, weight = 1f))
        if (!shortScreen) body.addView(foot, ui.lp(-1, -2, top = 4))
        host.addView(body, FrameLayout.LayoutParams(-1, -1))
    }

    /** Short screens: title | search | status filter | buttons in one green 56dp bar. */
    private fun shortHeader(admin: Boolean, box: View, filters: View): View {
        val title = ui.text("Kelola menu", 18, R.color.paper, 900, lh = 1.2f)
        val icon = ui.icon(R.drawable.ic_utensils, R.color.paper, 18).apply { background = ui.shape(R.color.menu_hero_chip, radius = 10); setPadding(ui.px(7), ui.px(7), ui.px(7), ui.px(7)); layoutParams = ui.lp(ui.px(32), ui.px(32)) }
        title.layoutParams = ui.lp(-2, -2, start = 8)
        val views = mutableListOf<View>(icon, title, box.also { it.layoutParams = ui.lp(0, ui.px(44), start = 12, weight = 1f) }, filters.also { it.layoutParams = ui.lp(-2, -2, start = 8) })
        if (admin) {
            views += heroButton("Grup pilihan", R.drawable.ic_tune, 11, R.color.paper, R.color.menu_hero_btn, R.color.menu_hero_btn_line, true) { controller.library(false) }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }
            views += heroButton("Menu baru", R.drawable.ic_plus, 11, R.color.menu_add_text, R.color.paper, null, true) { controller.newMenu() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 6) }
        } else views += ui.text("Kasir", 11, R.color.paper, 800).apply { background = ui.shape(R.color.menu_hero_chip, radius = 10); setPadding(ui.px(11), ui.px(8), ui.px(11), ui.px(8)); layoutParams = ui.lp(-2, -2, start = 8) }
        return ui.row(*views.toTypedArray()).apply { background = ui.shape(R.color.leaf, radius = 16); setPadding(ui.px(10), ui.px(4), ui.px(4), ui.px(4)) }
    }

    private fun hero(admin: Boolean, compact: Boolean): View {
        val title = ui.column(
            ui.text("Kelola menu", if (compact) 22 else 23, R.color.paper, 900, lh = 1.2f),
            ui.text(if (admin) "Menu, harga & pilihan pelanggan" else "Perbarui tersedia / habis", 11, R.color.menu_hero_sub).also { it.layoutParams = ui.lp(-2, -2, top = 4) })
        val left = ui.row(*(if (compact) emptyArray() else arrayOf<View>(
            ui.icon(R.drawable.ic_utensils, R.color.paper, 23).apply { background = ui.shape(R.color.menu_hero_chip, radius = 14); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)); layoutParams = ui.lp(ui.px(44), ui.px(44)) })),
            title.also { it.layoutParams = ui.lp(-2, -2, start = if (compact) 0 else 12) })
        val pad = 8
        val right: View = if (!admin) ui.text("Kasir", 11, R.color.paper, 800).apply { background = ui.shape(R.color.menu_hero_chip, radius = 10); setPadding(ui.px(11), ui.px(8), ui.px(11), ui.px(8)) }
        else ui.row(
            heroButton("Grup pilihan", R.drawable.ic_tune, 11, R.color.paper, R.color.menu_hero_btn, R.color.menu_hero_btn_line, compact) { controller.library(false) },
            heroButton("Menu baru", R.drawable.ic_plus, if (compact) 10 else 12, R.color.menu_add_text, R.color.paper, null, compact) { controller.newMenu() }.also { it.layoutParams = ui.lp(-2, -2, start = if (compact) 5 else 8) })
        return ui.row(left.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, right).apply {
            background = ui.shape(R.color.leaf, radius = 18); setPadding(ui.px(if (compact) 13 else 18), ui.px(pad), ui.px(if (compact) 13 else 18), ui.px(pad))
        }
    }

    private fun heroButton(label: String, icon: Int, size: Int, fg: Int, bg: Int, line: Int?, compact: Boolean, onClick: () -> Unit): View =
        ui.row(ui.icon(icon, fg, size + 5), ui.text(label, size, fg, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) }, gravity = Gravity.CENTER).apply {
            background = ui.shape(bg, line, 13); minimumHeight = ui.px(48); minimumWidth = ui.px(48)
            setPadding(ui.px(if (compact) 10 else 14), ui.px(if (compact) 9 else 10), ui.px(if (compact) 10 else 14), ui.px(if (compact) 9 else 10))
            isClickable = true; setOnClickListener { onClick() }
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
        if (shown.isEmpty()) {
            val searching = state.query.isNotBlank()
            return ui.emptyState(if (searching) R.drawable.ic_search else R.drawable.ic_utensils, if (searching) "Menu tidak ditemukan" else "Belum ada menu",
                if (searching) "Coba nama atau kategori lainnya." else "Tambahkan menu melalui tombol Menu baru.", 300)
        }
        val cols = 3
        val grid = ui.column()
        shown.chunked(cols).forEachIndexed { r, group ->
            val row = ui.row(gravity = Gravity.TOP).apply { weightSum = cols.toFloat(); isBaselineAligned = false }
            for (c in 0 until cols) row.addView(group.getOrNull(c)?.let { card(it, state) } ?: View(activity), ui.lp(0, -2, weight = 1f).apply { if (c > 0) marginStart = ui.px(if (shortScreen) 8 else 12) })
            grid.addView(row, ui.lp(-1, -2, top = if (r == 0) 0 else if (shortScreen) 4 else 12))
        }
        return grid
    }

    private fun photo(entry: MenuEntry, state: MenuState, widthDp: Int, heightDp: Int, radius: Int, gray: Boolean = false): View {
        // Same fallback as the cashier cards: drinks get the cup on green, food the utensils on tan.
        val drink = !state.catalog.categories.find { it.id == entry.categoryId }?.name.orEmpty().contains("makan", ignoreCase = true)
        val hasPhoto = entry.imageUrl.isNotEmpty()
        val fallbackBg = if (drink) R.color.menu_art_drink_bg else R.color.pos_art_bg
        val art = FrameLayout(activity).apply { background = ui.shape(if (hasPhoto) R.color.soft else fallbackBg, radius = radius) }
        val iconSize = if (heightDp < 50) 22 else 28
        fun placeholder() = art.addView(ui.icon(if (drink) R.drawable.ic_coffee else R.drawable.ic_utensils, if (drink) R.color.menu_art_drink_icon else R.color.pos_art_icon, iconSize), 0, FrameLayout.LayoutParams(ui.px(iconSize), ui.px(iconSize), Gravity.CENTER))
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

    private fun card(entry: MenuEntry, state: MenuState): View = if (shortScreen) compactCard(entry, state) else fullCard(entry, state)

    /** <=150dp: art+identity+Ubah, price line, toggle + Nonaktifkan. */
    private fun compactCard(entry: MenuEntry, state: MenuState): View {
        val ok = MenuRules.available(entry, state.pending) && entry.active
        val waiting = entry.id in state.pending
        val cat = state.catalog.categories.find { it.id == entry.categoryId }?.name.orEmpty()
        val n = entry.optionGroupIds.count { id -> state.catalog.groups.any { it.id == id } }
        val info = ui.column(
            ui.text(entry.name, 13, R.color.ink, 900, lh = 1.2f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END; layoutParams = ui.lp(-1, -2) },
            ui.money(ui.rupiah(entry.priceRp) + "  ·  $n pilihan", 13, R.color.menu_price, 900, lh = 1.2f).apply { maxLines = 1; layoutParams = ui.lp(-1, -2, top = 1) },
            ui.row(groupRow(entry, state, 10, 12, false), ui.text(" · " + cat + if (waiting) " · menunggu sinkron" else "", 10, if (waiting) R.color.menu_amber_text else R.color.menu_sub, lh = 1.2f).apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END }).also { it.layoutParams = ui.lp(-1, -2, top = 1) })
        val top = ui.row(photo(entry, state, 44, 44, 12, gray = !entry.active), info.also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) }).apply {
            isClickable = true; contentDescription = "Lihat detail ${entry.name}"; setOnClickListener { controller.detail(entry.id) }
        }
        if (state.admin) top.addView(ui.tapArea(ui.icon(R.drawable.ic_square_pen, R.color.pos_blue, 17).apply {
            background = ui.shape(R.color.pos_blue_bg, radius = 10); setPadding(ui.px(9.5f), ui.px(10.5f), ui.px(9.5f), ui.px(10.5f)); contentDescription = "Ubah ${entry.name}"
            setOnClickListener { controller.editMenu(entry) }
            layoutParams = ui.lp(ui.px(36), ui.px(38))
        }), ui.lp(ui.px(48), ui.px(48)))
        val bottom = ui.row()
        if (entry.active) bottom.addView(ui.tapArea(availability(entry, ok).also { it.layoutParams = ui.lp(-1, ui.px(40)) }, 48, fillWidth = true), ui.lp(0, -2, weight = 1f))
        else bottom.addView(ui.row(ui.icon(R.drawable.ic_eye_off, R.color.menu_foot, 16), ui.text("Nonaktif", 11, R.color.menu_foot).also { it.layoutParams = ui.lp(-2, -2, start = 5) }).apply { minimumHeight = ui.px(48) }, ui.lp(0, -2, weight = 1f))
        if (state.admin) bottom.addView(ui.tapArea(ui.button(if (entry.active) "Nonaktifkan" else "Aktifkan", 11, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, 11, padH = 11, padV = 8) { controller.askActive(entry) }
            .also { it.contentDescription = (if (entry.active) "Nonaktifkan " else "Aktifkan ") + entry.name; it.layoutParams = ui.lp(-2, ui.px(40)) }, 48), ui.lp(-2, -2, start = 6))
        return ui.column(top.also { it.layoutParams = ui.lp(-1, -2) }, bottom.also { it.layoutParams = ui.lp(-1, -2) }).apply {
            setPadding(ui.px(10), ui.px(2), ui.px(10), ui.px(2))
            background = ui.shape(if (!entry.active) R.color.menu_off_bg else if (ok) R.color.paper else R.color.menu_sold_bg, if (!entry.active) R.color.menu_off_line else if (ok) R.color.menu_card_line else R.color.menu_sold_line, 14)
        }
    }

    private fun fullCard(entry: MenuEntry, state: MenuState): View {
        val ok = MenuRules.available(entry, state.pending) && entry.active
        val waiting = entry.id in state.pending
        val cat = state.catalog.categories.find { it.id == entry.categoryId }?.name.orEmpty()
        val art = photo(entry, state, if (shortScreen) 44 else 47, if (shortScreen) 44 else 56, 14, gray = !entry.active)
        val info = ui.column(
            ui.text(cat + if (waiting) " · menunggu sinkron" else "", 10, if (waiting) R.color.menu_amber_text else R.color.menu_sub).also { it.layoutParams = ui.lp(-1, -2) },
            ui.text(entry.name, 13, R.color.ink, 900, lh = 1.35f).apply { maxLines = 2; ellipsize = TextUtils.TruncateAt.END; layoutParams = ui.lp(-1, -2, top = 3) },
            groupRow(entry, state, 10, 12, false).also { it.layoutParams = ui.lp(-1, -2, top = 5) })
        val top = ui.row(art, info.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, gravity = Gravity.TOP).apply {
            minimumHeight = ui.px(68); isClickable = true; contentDescription = "Lihat detail ${entry.name}"; setOnClickListener { controller.detail(entry.id) }
        }
        if (state.admin) top.addView(ui.tapArea(ui.icon(R.drawable.ic_square_pen, R.color.pos_blue, 17).apply {
            background = ui.shape(R.color.pos_blue_bg, radius = 10); setPadding(ui.px(9.5f), ui.px(10.5f), ui.px(9.5f), ui.px(10.5f)); contentDescription = "Ubah ${entry.name}"
            setOnClickListener { controller.editMenu(entry) }
            layoutParams = ui.lp(ui.px(36), ui.px(38))
        }), ui.lp(ui.px(48), ui.px(48)))
        val n = entry.optionGroupIds.count { id -> state.catalog.groups.any { it.id == id } }
        val meta = ui.row(ui.money(ui.rupiah(entry.priceRp), 15, R.color.menu_price, 900), ui.spacer(), ui.text("$n pilihan", 10, R.color.menu_sub))
        val bottom = ui.row().apply { setPadding(0, ui.px(10), 0, 0) }
        if (entry.active) bottom.addView(ui.tapArea(availability(entry, ok).also { it.layoutParams = ui.lp(-1, ui.px(41)) }, 48, fillWidth = true), ui.lp(0, -2, weight = 1f))
        else bottom.addView(ui.row(ui.icon(R.drawable.ic_eye_off, R.color.menu_foot, 16), ui.text("Nonaktif", 11, R.color.menu_foot).also { it.layoutParams = ui.lp(-2, -2, start = 5) }).apply { minimumHeight = ui.px(48) }, ui.lp(0, -2, weight = 1f))
        if (state.admin) bottom.addView(ui.tapArea(ui.button(if (entry.active) "Nonaktifkan" else "Aktifkan", 11, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, 11, padH = 11, padV = 10) { controller.askActive(entry) }
            .also { it.contentDescription = (if (entry.active) "Nonaktifkan " else "Aktifkan ") + entry.name; it.layoutParams = ui.lp(-2, ui.px(38)) }, 48), ui.lp(-2, -2, start = 6))
        val divider = View(activity).apply { setBackgroundColor(ui.color(R.color.menu_divider)) }
        return ui.column(top.also { it.layoutParams = ui.lp(-1, -2) }, meta.also { it.layoutParams = ui.lp(-1, -2, top = 13) },
            divider.also { it.layoutParams = ui.lp(-1, maxOf(1, ui.px(1)), top = 11) }, bottom.also { it.layoutParams = ui.lp(-1, -2) }).apply {
            setPadding(ui.px(13), ui.px(13), ui.px(13), ui.px(8))
            background = ui.shape(if (!entry.active) R.color.menu_off_bg else if (ok) R.color.paper else R.color.menu_sold_bg, if (!entry.active) R.color.menu_off_line else if (ok) R.color.menu_card_line else R.color.menu_sold_line, 17)
        }
    }

    private fun availability(entry: MenuEntry, ok: Boolean): View {
        val fg = if (ok) R.color.leaf else R.color.menu_amber_text
        val knob = View(activity).apply { background = ui.shape(R.color.paper, radius = 6).also { it.shape = android.graphics.drawable.GradientDrawable.OVAL } }
        val sw = FrameLayout(activity).apply { background = ui.shape(if (ok) R.color.menu_switch_on else R.color.menu_switch_off, radius = 20) }
        sw.addView(knob, FrameLayout.LayoutParams(ui.px(11), ui.px(11), Gravity.CENTER_VERTICAL or (if (ok) Gravity.END else Gravity.START)).apply { marginStart = ui.px(3); marginEnd = ui.px(3) })
        return ui.row(ui.icon(if (ok) R.drawable.ic_check_circle else R.drawable.ic_circle_minus, fg, 16), ui.text(if (ok) "Tersedia" else "Habis", 11, fg, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) },
            ui.spacer(), sw.also { it.layoutParams = ui.lp(ui.px(29), ui.px(17)) }).apply {
            background = ui.shape(if (ok) R.color.soft else R.color.kq_amber_icon_bg, radius = 11); setPadding(ui.px(10), 0, ui.px(10), 0)
            isClickable = true; contentDescription = (if (ok) "Tandai habis " else "Jadikan tersedia ") + entry.name
            setOnClickListener { controller.toggle(entry) }
        }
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
            addView(ui.text("Foto menu", 10, R.color.menu_photo_label_text).apply { background = ui.shape(R.color.menu_photo_label_bg, radius = 7); setPadding(ui.px(9), ui.px(5), ui.px(9), ui.px(5)) },
                FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.START).apply { marginStart = ui.px(12); bottomMargin = ui.px(12) }) }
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

package com.thekujie.pos.ui

import android.app.Activity
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.GradientDrawable
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.ItemDraft
import com.thekujie.pos.application.PosCashController
import com.thekujie.pos.application.PosState
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OptionGroup
import com.thekujie.pos.domain.PosRules
import java.text.NumberFormat
import java.util.Locale

/** Cashier POS workspace, pixel-matched to mockup/kujie-cashier.html (see [PosUi] for the scale rule). */
class PosPanel(private val activity: Activity, private val controller: PosCashController, private val host: FrameLayout) {
    private val ui = PosUi(activity)
    private val search = EditText(activity)
    private val body = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private var itemDialog: ItemDialog? = null
    private var payDialog: PayDialog? = null
    private var spare: PayDialog? = null
    private var spareQueued = false
    /** Set by the host: active QRIS image for the pay dialog's QRIS tab. */
    var qrisPreview: com.thekujie.pos.application.QrisPreviewController? = null
        set(value) { field?.onState = {}; field = value; value?.onState = { st -> activity.runOnUiThread { payDialog?.showQris(st) } } }
    private var removeDialog: android.app.Dialog? = null
    private var reviewDialog: android.app.Dialog? = null
    private var resultDialog: android.app.Dialog? = null
    private var lastMessage = ""
    private var built = false

    private fun build() {
        built = true
        host.removeAllViews()
        host.addView(body, FrameLayout.LayoutParams(-1, -1))
        body.addOnLayoutChangeListener { _, _, t, _, b, _, _, _, _ ->
            val hide = (b - t) / activity.resources.displayMetrics.density < KEYBOARD_BODY_DP
            chipRow?.let { if ((it.visibility == View.GONE) != hide) it.visibility = if (hide) View.GONE else View.VISIBLE }
        }
        search.apply {
            hint = "Cari menu favorit pelanggan…"; contentDescription = "Cari menu"; setSingleLine(); background = null; setPadding(0, 0, 0, 0)
            textSize = ui.sp(12); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
            inputType = InputType.TYPE_CLASS_TEXT; imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_DONE
            // Live filter: grid only is refreshed (no panel rebuild) so focus, caret and keyboard stay put.
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
                override fun afterTextChanged(s: Editable?) { clearButton.visibility = if (s.isNullOrEmpty()) View.GONE else View.VISIBLE; refreshGrid() }
            })
        }
    }

    private val gridHolder = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private val clearButton = TextView(activity)
    private var lastState: PosState? = null
    private val headerChipTag = "session-chip"

    private var chipRow: View? = null

    private fun refreshGrid() { val state = lastState ?: return; val view = grid(state); gridHolder.removeAllViews(); gridHolder.addView(view, ui.lp(-1, -2)); gridHolder.post { warmCompact(state) } }

    private var warmed: Any? = null
    /** Keyboard flips the grid to compact cards; build and text-measure that set in idle so the first focus finds it ready. */
    private fun warmCompact(state: PosState) {
        val key = state.catalog.items to state.catalog.categories
        if (cardDp < MIN_CARD_DP || warmed == key || gridHolder.width == 0) return
        warmed = key
        android.os.Looper.myQueue().addIdleHandler {
            if (!activity.isFinishing && lastState?.catalog?.items === state.catalog.items) {
                val keep = cardDp; cardDp = COMPACT_CARD_DP
                try {
                    val w = (gridHolder.width - ui.px(ROW_GAP) * (columns - 1)) / columns
                    filterMenu(state.catalog.items, state.catalog.categories, state.categoryId, "").forEach { cachedCard(it, state).measure(View.MeasureSpec.makeMeasureSpec(w, View.MeasureSpec.EXACTLY), View.MeasureSpec.makeMeasureSpec(ui.px(COMPACT_CARD_DP), View.MeasureSpec.EXACTLY)) }
                } finally { cardDp = keep }
            }
            false
        }
    }

    /** Mockup kc-head: session status chip lives in the top bar next to the account chip. */
    private fun placeHeaderChip(chip: View?) {
        val anchor = activity.findViewById<View>(R.id.user_button) ?: return
        val bar = anchor.parent as? ViewGroup ?: return
        bar.findViewWithTag<View>(headerChipTag)?.let(bar::removeView)
        if (chip == null) return
        chip.tag = headerChipTag
        bar.addView(chip, bar.indexOfChild(anchor), LinearLayout.LayoutParams(-2, ui.px(48)).apply { marginEnd = ui.px(10) })
    }

    var printActions: com.thekujie.pos.application.PrintActions? = null
    private fun toast(text: String) = PosToast.show(activity, text)

    private var compact = false
    private var short = false
    private var columns = 3
    private var thumbs = true
    private var cardDp = 156
    private var cardW = 150f

    var status = com.thekujie.pos.domain.SessionStatus.BELUM_DIBUKA
    var canOpen = false
    var onOpen: () -> Unit = {}
    var onSessionChanged: () -> Unit = {}
    private val gate = SessionGate(activity)
    private val dialogs = SessionDialogs(activity, { controller.startClosing() }, {}, { controller.confirmSwitch() })

    fun render(state: PosState) {
        if (!built) build()
        // Dialog-only state changes (item picks, qty, pay fields) must not touch the panel: only the parts whose inputs changed are rebuilt.
        if (shellReady && status == shellStatus && lastState?.accepting == state.accepting && state.accepting) update(state)
        else search.keepFocusAcross { draw(state) }
    }

    private var shellReady = false
    private var shellStatus: com.thekujie.pos.domain.SessionStatus? = null
    private var sessionKey: Any? = null
    private var chipsKey: Any? = null
    private var gridKey: Any? = null
    private var cartKey: Any? = null
    private val chipsHolder by lazy { FrameLayout(activity) }
    private val cartHolder by lazy { FrameLayout(activity) }

    /** Incremental pass: each section is rebuilt only when its own inputs differ from the last render. */
    private fun update(state: PosState) {
        lastState = state
        refreshSections(state)
        syncDialogs(state)
        if (state.message.isNotEmpty() && state.message != lastMessage && state.item == null) toast(state.message)
        lastMessage = state.message
        closingDialogs(state)
    }

    private fun refreshSections(state: PosState) {
        val session = state.accepting to state.openingCashRp
        if (session != sessionKey) { sessionKey = session; placeHeaderChip(sessionBar(state)) }
        val chips = state.catalog.categories to state.categoryId
        if (chips != chipsKey) { chipsKey = chips; chipsHolder.removeAllViews(); chipsHolder.addView(ui.chips(listOf("" to "Semua") + state.catalog.categories.map { it.id to it.name }, state.categoryId) { controller.selectCategory(it) }) }
        val grid = Triple(state.catalog.items, state.catalog.categories, state.categoryId)
        if (grid != gridKey) { gridKey = grid; refreshGrid() }
        val cart = listOf(state.cart, state.takeaway, state.settings, state.busy)
        if (cart != cartKey) { cartKey = cart; cartHolder.removeAllViews(); cartHolder.addView(cart(state), FrameLayout.LayoutParams(-1, -1)) }
    }

    private fun draw(state: PosState) {
        lastState = state
        shellReady = false; shellStatus = status; sessionKey = null; chipsKey = null; gridKey = null; cartKey = null
        body.removeAllViews()
        if (status != com.thekujie.pos.domain.SessionStatus.AKTIF || !state.accepting) {
            placeHeaderChip(null)
            val stopped = status == com.thekujie.pos.domain.SessionStatus.BERHENTI_MENERIMA || status == com.thekujie.pos.domain.SessionStatus.CLOSING_TERTUNDA
            body.setPadding(0, 0, 0, 0)
            body.gravity = Gravity.CENTER_VERTICAL
            val gateView = gate.view(stopped, com.thekujie.pos.domain.SessionRules.label(status), state.sessionCode, canOpen, onOpen, onGoQueue, { controller.startClosing() }, { dialogs.info(state) }, { controller.confirmSwitch() })
            body.addView(ScrollView(activity).apply { isFillViewport = true; isVerticalScrollBarEnabled = false; addView(FrameLayout(activity).apply { addView(gateView, FrameLayout.LayoutParams(-1, -2, Gravity.CENTER_VERTICAL)) }) }, ui.lp(-1, -1))
            if (state.message.isNotEmpty() && state.message != lastMessage) toast(state.message)
            lastMessage = state.message
            closingDialogs(state)
            return
        }
        body.gravity = Gravity.TOP
        val dm = activity.resources.displayMetrics
        val widthDp = dm.widthPixels / dm.density
        compact = widthDp <= 900f
        val side = if (compact) 15 else 22
        val cartDp = if (widthDp < 700f) 256 else if (compact) 280 else 315
        // Mockup kc-products: repeat(3, minmax(0,1fr)) — three equal columns regardless of leftover width.
        columns = 3
        // Short phones: tighter chrome. The menu column scrolls on its own; the cart fills the viewport so total and pay stay pinned.
        short = dm.heightPixels / dm.density < 480f
        val top = if (short) 10 else 12
        body.setPadding(ui.px(side), ui.px(top), ui.px(side), ui.px(if (short) 8 else if (compact) 15 else 22))
        body.orientation = LinearLayout.VERTICAL
        val menuScroll = left(state)
        val leftPane = ui.column().apply { addView(menuScroll, ui.lp(-1, 0, weight = 1f)) }
        val panes = ui.row(leftPane.also { it.layoutParams = ui.lp(0, -1, weight = 1f) }, cartHolder.also { (it.parent as? ViewGroup)?.removeView(it); it.layoutParams = ui.lp(ui.px(cartDp), -1, start = 18) }, gravity = Gravity.TOP)
        body.addView(panes.also { it.layoutParams = ui.lp(-1, 0, weight = 1f) }, ui.lp(-1, 0, weight = 1f))
        shellReady = true
        refreshSections(state)
        syncDialogs(state)
        if (state.message.isNotEmpty() && state.message != lastMessage && state.item == null) toast(state.message)
        lastMessage = state.message
        closingDialogs(state)
    }

    private var closingShown: Any? = null
    private var closedShown: Any? = null
    var onGoQueue: () -> Unit = {}
    /** Closing form lists tickets whose handover is unconfirmed (failed or unknown print, not manual). */
    var unresolvedTickets: () -> List<String> = { emptyList() }

    private fun closingDialogs(state: PosState) {
        val closing = state.closing
        if (closing != null && closing !== closingShown) {
            if (closing.stopFirst) { dialogs.stopFirst(); controller.dismissDialogs() }
            else dialogs.closing(closing, { controller.dismissDialogs() }, { controller.dismissDialogs(); onGoQueue() }, { t, n -> controller.dismissDialogs(); controller.saveCount(t, n) }, { t, n, paper -> controller.dismissDialogs(); controller.finalClose(t, n, paper) }, unresolvedTickets())
        }
        closingShown = closing
        val closed = state.closed
        if (closed != null && closed !== closedShown) dialogs.closed(closed.code, closed.physicalRp) { controller.dismissClosed(); onSessionChanged() }
        closedShown = closed
    }

    fun dismiss() { placeHeaderChip(null); itemDialog?.dismiss(); payDialog?.dismiss(); removeDialog?.dismiss(); reviewDialog?.dismiss(); resultDialog?.dismiss() }

    private fun syncDialogs(state: PosState) {
        val draft = state.item
        if (draft == null) { itemDialog?.dismiss(); itemDialog = null }
        else {
            val shown = itemDialog
            if (shown == null || !shown.matches(draft)) { shown?.dismiss(); itemDialog = ItemDialog(draft).also { it.show() } }
            itemDialog?.refresh(state)
        }
        if (state.removing != null && removeDialog == null) removeDialog = confirmRemove(state).also { it.show() }
        if (state.removing == null) { removeDialog?.dismiss(); removeDialog = null }
        if (state.review && reviewDialog == null) reviewDialog = reviewSold().also { it.show() }
        if (!state.review) { reviewDialog?.dismiss(); reviewDialog = null }
        if (state.result != null && resultDialog == null) resultDialog = successDialog(state.result).also { it.show() }
        if (state.result == null) { resultDialog?.dismiss(); resultDialog = null }
        if (state.paying) { if (payDialog == null) { payDialog = (spare ?: PayDialog()).also { it.show() }; spare = null; qrisPreview?.load() }; payDialog?.refresh(state) }
        else {
            payDialog?.dismiss(); payDialog = null
            if (state.itemCount == 0) { spare?.dismiss(); spare = null }
            // Build the next pay dialog off the tap path: constructing it costs ~40ms on the UI thread.
            if (spare == null && state.itemCount > 0 && !spareQueued) {
                spareQueued = true
                android.os.Looper.myQueue().addIdleHandler { spareQueued = false; if (spare == null && payDialog == null && !activity.isFinishing) spare = PayDialog().also { it.prewarm(controller.state) }; false }
            }
        }
    }

    // ---------- left column

    private fun left(state: PosState): View {
        val column = ui.column()
        (search.parent as? ViewGroup)?.removeView(search)
        (clearButton.parent as? ViewGroup)?.removeView(clearButton)
        clearButton.apply {
            text = "×"; textSize = ui.sp(22); setTextColor(ui.color(R.color.ink)); gravity = Gravity.CENTER; includeFontPadding = false
            contentDescription = "Hapus pencarian"; isClickable = true; isFocusable = true
            visibility = if (search.text.isNullOrEmpty()) View.GONE else View.VISIBLE
            setOnClickListener { search.setText(""); search.requestFocus() }
        }
        // Mockup .kc-search: 48dp row, search icon, field, clear button (48dp) while it has text.
        val box = ui.row(icon(R.drawable.ic_search, R.color.ink, 19), search, clearButton, gravity = Gravity.CENTER_VERTICAL).apply {
            background = ui.shape(R.color.paper, R.color.line, 14); setPadding(ui.px(12), 0, 0, 0); ui.focusOnTap(this, search)
        }
        search.layoutParams = ui.lp(0, -1, start = 8, weight = 1f)
        clearButton.layoutParams = ui.lp(ui.px(48), ui.px(48))
        search.gravity = Gravity.CENTER_VERTICAL
        if (search.text.isNullOrEmpty()) box.setPadding(ui.px(12), 0, ui.px(12), 0)
        val chips = chipsHolder.also { (it.parent as? ViewGroup)?.removeView(it) }
        // Chips are 40dp visual inside a 48dp tap row, so 4dp margins give the 8dp visual rhythm header > search > chips > grid.
        // Search and categories share one 48dp row: the grid gets the height for two full photo rows.
        column.addView(ui.row(box.also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f) }, chips.also { it.layoutParams = ui.lp(0, ui.px(48), start = 8, weight = 1.35f) }), ui.lp(-1, ui.px(48)))
        // Keyboard open (resized window): drop the chip row so the filtered grid keeps room; it returns with the keyboard gone.
        chipRow = chips
        // Search and chips stay fixed; only the grid scrolls.
        gridHolder.removeAllViews(); (gridHolder.parent as? ViewGroup)?.removeView(gridHolder)
        gridHolder.setPadding(0, 0, 0, ui.px(16))
        // Card height = (grid area - row gap) / 2 so two full rows always fit; more rows scroll under a fading edge.
        val scroll = ScrollView(activity).apply { isVerticalScrollBarEnabled = false; isVerticalFadingEdgeEnabled = true; setFadingEdgeLength(ui.px(20)); overScrollMode = View.OVER_SCROLL_NEVER; addView(gridHolder) }
        scroll.addOnLayoutChangeListener { _, l, t, r, b, _, _, _, _ ->
            val areaDp = (b - t) / activity.resources.displayMetrics.density
            // Keyboard open leaves little grid: 48dp one-line cards (name + price). Otherwise cards keep a 4:3 photo and the grid scrolls.
            cardW = ((r - l) / activity.resources.displayMetrics.density - ROW_GAP * (columns - 1)) / columns
            val fit = if (ImageSizing.compactGrid(areaDp)) COMPACT_CARD_DP else ImageSizing.cardHeightDp(cardW, areaDp, ROW_GAP)
            if (fit != cardDp) { cardDp = fit; scroll.post { refreshGrid() } }
        }
        column.addView(scroll, ui.lp(-1, 0, top = 4, weight = 1f))
        return column
    }

    private fun sessionBar(state: PosState): View {
        val label = ui.row(
            ui.text(if (state.accepting) "Menerima pesanan" else "Pemesanan dihentikan", 11, R.color.pos_session_text, 800),
        )
        return label.apply {
            background = ui.shape(R.color.pos_session_bg, R.color.pos_session_line, 11); setPadding(ui.px(10), 0, ui.px(10), 0); minimumHeight = ui.px(48); minimumWidth = ui.px(48)
            isClickable = true; setOnClickListener { SessionDialogs(activity, { controller.startClosing() }, {}, { controller.confirmSwitch() }).info(controller.state) }
            contentDescription = "Detail sesi dan closing. Kas awal " + ui.rupiah(state.openingCashRp)
        }
    }

    private fun grid(state: PosState): View {
        val items = filterMenu(state.catalog.items, state.catalog.categories, state.categoryId, search.text.toString())
        val grid = ui.column()
        if (items.isEmpty()) {
            val searching = search.text.isNotBlank()
            val empty = ui.emptyState(0, if (searching) "Tidak ada menu yang cocok" else "Belum ada menu", if (searching) "Coba nama atau kategori lainnya." else "Menu yang tersedia akan tampil di sini.", if (short) 0 else 300, small = short).also { it.setPadding(ui.px(12), ui.px(20), ui.px(12), ui.px(20)) }
            if (searching) empty.let { it as ViewGroup }.addView(ui.button("Hapus pencarian", 12, R.color.paper, R.color.leaf, radius = 13, padH = 16, padV = 12) { search.setText("") }.also { it.minHeight = ui.px(48) }, ui.lp(-2, -2, top = 12))
            grid.addView(empty, ui.lp(-1, -2))
        }
        if (items.isNotEmpty()) grid.addView(CardGrid(activity, columns, ui.px(ROW_GAP), ui.px(cardDp)).also { g -> items.forEach { g.addView(cachedCard(it, state)) } }, ui.lp(-1, -2))
        return grid
    }

    /** Cards survive filtering: re-parenting a measured card skips text layout, which dominated every keystroke. */
    private val cards = HashMap<String, View>()
    private var cardsKey: Any? = null
    private fun cachedCard(entry: MenuEntry, state: PosState): View {
        val key = listOf(state.catalog.items, state.catalog.categories)
        if (key != cardsKey) { cardsKey = key; cards.clear() }
        // Variant (text-only / tall) is part of the key so the keyboard resize flips between cached card sets instead of rebuilding them.
        val view = cards.getOrPut("${entry.id}|${cardDp < MIN_CARD_DP}|$cardDp") { card(entry, state) }
        (view.parent as? ViewGroup)?.removeView(view)
        return view
    }

    private fun card(entry: MenuEntry, state: PosState): View {
        val ok = entry.available && entry.active
        val textOnly = cardDp < MIN_CARD_DP
        // Photo, name, price only. Everything else lives in the detail popup opened by tapping the card. One small + stays for quick add.
        val art = FrameLayout(activity).apply { background = ui.softBlock(12) }
        // Neutral block: the dish initial in muted ink, no icon.
        fun placeholder() { if (art.childCount == 0) art.addView(ui.text(ImageSizing.initial(entry.name), 24, R.color.muted, 700, Gravity.CENTER).apply { alpha = 0.7f }, FrameLayout.LayoutParams(-1, -1)) }
        if (entry.imageUrl.isNotEmpty()) {
            val photo = ImageView(activity).apply { scaleType = ImageView.ScaleType.CENTER_CROP; clipToOutline = true; outlineProvider = ui.roundOutline(12); importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO; if (!ok) { alpha = 0.75f; colorFilter = android.graphics.ColorMatrixColorFilter(android.graphics.ColorMatrix().apply { setSaturation(0f) }) } }
            art.addView(photo, 0, FrameLayout.LayoutParams(-1, -1))
            ui.loadImage(entry.imageUrl, photo, onFail = { placeholder() }, onLoaded = {})
        } else placeholder()
        if (!ok) art.addView(ui.text("Habis", 11, R.color.paper, 900, Gravity.CENTER).apply { background = ui.shape(R.color.pos_sold_text, radius = 8); setPadding(ui.px(8), ui.px(3), ui.px(8), ui.px(3)); importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO },
            FrameLayout.LayoutParams(-2, -2, Gravity.TOP or Gravity.START).apply { setMargins(ui.px(6), ui.px(6), 0, 0) })
        val price = ui.rupiah(entry.priceRp)
        val card = if (textOnly) ui.row(ui.text(entry.name, 13, R.color.ink, 900, lh = 1.2f).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, ui.money(price, 12, R.color.pos_price, 900, lh = 1.2f).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
        else ui.column(
            art.also { it.layoutParams = ui.lp(-1, ui.px(ImageSizing.mediaHeightDp(cardDp))) },
            // Name + price left, the + sits beside them under the photo: it never covers the picture. 36dp circle inside a 48dp hit box.
            ui.row(
                ui.column(
                    ui.text(entry.name, 13, R.color.ink, 900, lh = 1.15f).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(-1, -2) },
                    ui.money(price, 13, if (ok) R.color.pos_price else R.color.pos_sold_text, 900, lh = 1.15f).also { it.layoutParams = ui.lp(-1, -2, top = 2) },
                ).also { it.layoutParams = ui.lp(0, -2, start = 4, weight = 1f) },
                *(if (ok) arrayOf(ui.tall(ui.text("+", 20, R.color.paper, 900, Gravity.CENTER).apply { background = ui.shape(R.color.leaf, radius = 17).also { it.shape = GradientDrawable.OVAL }; layoutParams = ui.lp(ui.px(34), ui.px(34)); setOnClickListener { controller.openItem(entry) } }, gravity = Gravity.CENTER).also { it.contentDescription = "Tambah ${entry.name}"; it.layoutParams = ui.lp(ui.px(48), ui.px(48)) }) else emptyArray()),
                gravity = Gravity.CENTER_VERTICAL,
            ).apply { clipChildren = false; clipToPadding = false; layoutParams = ui.lp(-1, ui.px(ImageSizing.TEXT_DP)) },
        )
        return card.apply {
            background = if (ok) ui.shape(R.color.paper, R.color.pos_card_line, 16) else GradientDrawable().apply { setColor(ui.color(R.color.pos_sold_bg)); cornerRadius = ui.px(16).toFloat(); setStroke(maxOf(1, ui.px(1)), ui.color(R.color.pos_card_line)) }
            if (textOnly) setPadding(ui.px(8), 0, ui.px(8), 0) else setPadding(ui.px(ImageSizing.PAD_DP), ui.px(ImageSizing.PAD_DP), ui.px(ImageSizing.PAD_DP), ui.px(ImageSizing.PAD_DP))
            layoutParams = ui.lp(0, ui.px(cardDp), weight = 1f)
                        isClickable = true; isFocusable = true
            contentDescription = "${entry.name}, ${ui.rupiah(entry.priceRp)}" + if (ok) "" else ", habis"
            setOnClickListener { controller.openItem(entry) } // sold out: openItem answers with a warning toast
        }
    }

    // ---------- cart

    private fun cart(state: PosState): View {
        val head = ui.row(
            ui.text("Ringkasan pesanan", if (short) 14 else 16, R.color.ink, 900),
            ui.text("${state.itemCount} item", 10, R.color.pos_session_text, 800).apply {
                background = ui.shape(R.color.pos_pill_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5)); layoutParams = ui.lp(-2, -2, start = 8)
            },
        ).apply { setBackgroundColor(ui.color(R.color.pos_cart_head)); setPadding(ui.px(16), ui.px(if (short) 4 else 14), ui.px(16), ui.px(if (short) 4 else 14)) }

        val segment = ui.row(
            segmentButton("Dine in", !state.takeaway) { controller.toggleTakeaway(false) },
            segmentButton("Takeaway", state.takeaway) { controller.toggleTakeaway(true) },
        ).apply { background = ui.shape(R.color.pos_segment_bg, radius = 12); setPadding(ui.px(4), ui.px(4), ui.px(4), ui.px(4)) }
        (segment.getChildAt(0)).layoutParams = ui.lp(0, ui.px(42), weight = 1f)
        (segment.getChildAt(1)).layoutParams = ui.lp(0, ui.px(42), start = 4, weight = 1f)

        // Service type stays fixed above the scrolling lines; the label is dropped on short screens (buttons say it already).
        val service = ui.column().apply {
            if (!short) addView(ui.text("Jenis layanan", 11, R.color.ink, 800))
            addView(segment, ui.lp(-1, -2, top = if (short) 0 else 7))
        }
        val lines = ui.column().apply { if (state.cart.isEmpty()) gravity = Gravity.CENTER_VERTICAL }
        if (state.cart.isEmpty()) lines.addView(ui.emptyState(0, "Belum ada pesanan", "Pilih menu di sebelah kiri untuk mulai.", 0, small = short).also { it.background = null; it.setPadding(ui.px(4), ui.px(if (short) 6 else 16), ui.px(4), ui.px(6)) }, ui.lp(-1, -2, top = 0))
        state.cart.forEachIndexed { i, line -> lines.addView(lineView(i, line), ui.lp(-1, -2, top = 0)) }
        if (state.cart.isNotEmpty() && !short) lines.addView(ui.text("Jumlah bisa diketik langsung pada kotak biru.", 11, R.color.muted), ui.lp(-1, -2, top = 6))
        val scroll = ScrollView(activity).apply { isFillViewport = true; isVerticalScrollBarEnabled = false; setPadding(0, ui.px(if (short) 6 else 10), 0, 0); clipToPadding = false; addView(lines) }

        val totals = state.totals
        // Mockup .kc-total: info box (#eaf3df) with label left and a 23sp amount; takeaway fee row sits above it.
        val totalBox = (if (short) ui.column(ui.text("Total tagihan", 11, R.color.pos_change_text, 800), ui.money(ui.rupiah(totals.afterRp), 22, R.color.pos_change_text, 900))
            else ui.row(ui.text("Total tagihan", 15, R.color.pos_change_text, 900), ui.spacer(), ui.money(ui.rupiah(totals.afterRp), 23, R.color.pos_change_text, 900))).apply {
            background = ui.shape(R.color.pos_total_bg, R.color.pos_change_line, 13); setPadding(ui.px(12), ui.px(if (short) 4 else 12), ui.px(12), ui.px(if (short) 4 else 12)); minimumHeight = ui.px(48); gravity = if (short) Gravity.CENTER_VERTICAL else gravity
        }
        val extras = ui.column()
        if (state.takeaway && state.settings.takeawayFeeRp > 0) extras.addView(extra("Biaya takeaway", ui.rupiah(state.settings.takeawayFeeRp)), ui.lp(-1, -2, top = 0))
        if (totals.deltaRp != 0L) extras.addView(extra("Pembulatan", (if (totals.deltaRp > 0) "+" else "−") + ui.rupiah(kotlin.math.abs(totals.deltaRp))), ui.lp(-1, -2, top = 4))
        val pay = ui.button("Pembayaran", 13, R.color.paper, R.color.leaf, radius = 13, padV = 10) { controller.openPay() }.apply {
            // Empty cart: the button looks disabled but stays tappable, so the tap answers with an error toast instead of nothing.
            isEnabled = !state.busy
            if (state.cart.isEmpty() || state.busy) { background = ui.shape(R.color.pos_chip_bg, R.color.pos_outline_line, 13); setTextColor(ui.color(R.color.pos_chip_text)) }
        }

        // Extra rows always sit above and span the full width, so total box and button keep one position/width in both modes.
        val bottom: View = if (short) ui.column(
            extras.also { it.layoutParams = ui.lp(-1, -2) },
            ui.row(
                totalBox.also { it.layoutParams = ui.lp(0, -1, weight = 1f) },
                pay.also { it.layoutParams = ui.lp(-2, -1, start = 8); it.minimumHeight = ui.px(48); it.minWidth = ui.px(124); it.maxLines = 1 },   // wrap_content: a fixed 124dp broke 'Pembayaran' mid-word at font 1.3
            ).also { it.layoutParams = ui.lp(-1, -2, top = if (extras.childCount == 0) 0 else 6) },
        ).apply { setPadding(0, ui.px(4), 0, 0) } else ui.column(
            extras.also { it.layoutParams = ui.lp(-1, -2) },
            totalBox.also { it.layoutParams = ui.lp(-1, -2, top = if (extras.childCount == 0) 0 else 6) },
            pay.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 10) },
        ).apply { setPadding(0, ui.px(10), 0, 0) }
        val bodyColumn = ui.column(
            service.also { it.layoutParams = ui.lp(-1, -2) },
            scroll.also { it.layoutParams = ui.lp(-1, 0, weight = 1f) },
            bottom.also { it.layoutParams = ui.lp(-1, -2) },
        ).apply { setPadding(ui.px(16), ui.px(if (short) 6 else 14), ui.px(16), ui.px(if (short) 12 else 14)) }
        // Divider above the total row (1px line, like the mockup border-top).
        return ui.column(head, bodyColumn.also { it.layoutParams = ui.lp(-1, 0, weight = 1f) }).apply {
            background = ui.shape(R.color.paper, R.color.pos_cart_line, 22); clipToOutline = true; outlineProvider = ui.roundOutline(22)
        }
    }

    private fun extra(label: String, value: String) = ui.row(ui.text(label, 11, R.color.muted), ui.spacer(), ui.money(value, 11, R.color.muted, 700))

    private fun segmentButton(label: String, on: Boolean, click: () -> Unit): View {
        val tint = if (on) R.color.paper else R.color.ink
        return ui.row(ui.text(label, 12, tint, 800), gravity = Gravity.CENTER).apply {
            background = ui.shape(if (on) R.color.leaf else android.R.color.transparent, radius = 9)
            isClickable = true; setOnClickListener { click() }
        }
    }

    private fun lineView(index: Int, line: com.thekujie.pos.domain.PosRules.CartLine): View {
        val imageUrl = controller.state.catalog.items.find { it.id == line.menuId }?.imageUrl.orEmpty()
        val note = listOf(line.optionLabel, line.notes).filter { it.isNotEmpty() }.joinToString(" · ")
        // Thumbnail 56dp; name + variant stacked beside it, price right-aligned in the name row.
        val names = ui.column(ui.row(ui.text(line.name, 13, R.color.ink, 800, lh = 1.25f).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.money(ui.rupiah(line.lineTotalRp), 13, R.color.ink, 800).also { it.layoutParams = ui.lp(-2, -2, start = 8) }))
        if (note.isNotEmpty()) names.addView(ui.text(note, 11, R.color.pos_note, 500, lh = 1.25f), ui.lp(-1, -2, top = 2))
        val edit = ui.button(if (activity.resources.configuration.fontScale > 1.15f) "Ubah" else "Ubah pilihan", 11, R.color.pos_outline_text, R.color.pos_chip_bg, radius = 9, padH = 6, padV = 7) { controller.editLine(index) }.apply { contentDescription = "Ubah pilihan" }
        val step = stepper(line.quantity, { controller.step(index, -1) }, { controller.step(index, 1) }) { controller.setLineQuantity(index, it) }
        names.addView(ui.row(ui.tall(edit, gravity = Gravity.START or Gravity.CENTER_VERTICAL), ui.spacer(), step), ui.lp(-1, -2, top = 2))
        return ui.row(ui.photoTile(imageUrl, line.name, 56, 56, 12).also { it.layoutParams = ui.lp(ui.px(56), ui.px(56)) }, names.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, gravity = Gravity.TOP).apply {
            setPadding(0, ui.px(10), 0, ui.px(6)); background = bottomLine()
        }
    }

    private fun stepper(value: Int, minus: () -> Unit, plus: () -> Unit, typed: (String) -> Unit): View {
        fun step(label: String, click: () -> Unit) = ui.text(label, 18, R.color.pos_outline_text, 800, Gravity.CENTER).apply {
            background = ui.shape(R.color.pos_chip_bg, R.color.pos_outline_line, 9); isClickable = true; setOnClickListener { click() }
            contentDescription = if (label == "+") "Tambah jumlah" else "Kurangi jumlah"
        }
        val box = qtyField(value.toString(), typed)
        val down = step("−", minus).also { it.layoutParams = ui.lp(ui.px(32), ui.px(36)) }
        val up = step("+", plus).also { it.layoutParams = ui.lp(ui.px(32), ui.px(36)) }
        return ui.row(ui.tall(down, minWidth = 36), box.also { it.layoutParams = ui.lp(ui.px(38), ui.px(36)) }, ui.tall(up, minWidth = 36), gravity = Gravity.CENTER_VERTICAL)
    }

    /** Typeable quantity box (mockup number input). Commits on Done or focus loss. */
    private fun qtyField(value: String, commit: (String) -> Unit): EditText = EditText(activity).apply {
        setText(value); gravity = Gravity.CENTER; setSingleLine(); includeFontPadding = false
        textSize = ui.sp(15); setTextColor(ui.color(R.color.ink)); typeface = ui.font(900)
        inputType = InputType.TYPE_CLASS_NUMBER; imeOptions = android.view.inputmethod.EditorInfo.IME_ACTION_DONE
        background = ui.shape(R.color.paper, R.color.pos_outline_line, 9); setPadding(0, 0, 0, 0)
        contentDescription = "Jumlah item"
        setOnEditorActionListener { v, _, _ -> v.clearFocus(); true }
        setOnFocusChangeListener { v, focus -> if (!focus && (v as EditText).text.toString() != value) commit(v.text.toString()) }
    }

    /** Mockup show(): 520dp white card, 22sp title, 12sp muted copy, 24dp padding. */
    private fun plainCard(vararg children: View) = ui.card(*children)

    private fun confirmRemove(state: PosState): android.app.Dialog {
        val name = state.cart.getOrNull(state.removing ?: -1)?.name.orEmpty()
        val actions = ui.row(
            ui.button("Batal", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 13, padH = 14, padV = 10) { controller.cancelRemove() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) },
            ui.button("Hapus item", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.confirmRemove() }.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) },
            gravity = Gravity.END or Gravity.CENTER_VERTICAL)
        val root = plainCard(modalHeader(ui.text("Hapus item?", 22, R.color.ink, 900)) { controller.cancelRemove() }, ui.text("Hapus $name dari draf pesanan?", 12, R.color.muted))
        return newDialog(root, 520, pinned = actions.apply { setPadding(ui.px(24), ui.px(10), ui.px(24), ui.px(18)) }).apply { setOnCancelListener { controller.cancelRemove() } }
    }

    private fun reviewSold(): android.app.Dialog {
        val actions = ui.row(ui.button("Kembali ke pesanan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 14, padV = 10) { controller.closeReview() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) }, gravity = Gravity.END or Gravity.CENTER_VERTICAL)
        val root = plainCard(
            modalHeader(ui.text("Periksa pesanan", 22, R.color.ink, 900)) { controller.closeReview() },
            ui.text("Ada menu yang baru saja habis. Tinjau item sebelum membayar.", 12, R.color.muted),
        )
        return newDialog(root, 520, pinned = actions.apply { setPadding(ui.px(24), ui.px(10), ui.px(24), ui.px(18)) }).apply { setOnCancelListener { controller.closeReview() } }
    }

    private fun iconButton(label: String, icon: Int?, size: Int, h: Int, primary: Boolean, padH: Int, padV: Int, onClick: () -> Unit): View {
        val fg = if (primary) R.color.paper else R.color.pos_outline_text
        val row = ui.row(gravity = Gravity.CENTER).apply {
            background = if (primary) ui.shape(R.color.leaf, radius = 13) else ui.shape(R.color.paper, R.color.pos_outline_line, 13)
            setPadding(ui.px(padH), ui.px(padV), ui.px(padH), ui.px(padV)); isClickable = true; isFocusable = true; setOnClickListener { onClick() }
        }
        if (icon != null) row.addView(icon(icon, fg, size + 1).also { it.layoutParams = ui.lp(ui.px(size + 1), ui.px(size + 1)) })
        row.addView(ui.text(label, size, fg, 800).also { it.layoutParams = ui.lp(-2, -2, start = if (icon != null) 7 else 0) })
        row.minimumHeight = ui.px(h)
        return row
    }

    /** Mockup successPayment(): status, queue number, change handoff, print actions, collapsible details. */
    private fun successDialog(result: com.thekujie.pos.application.SaleResult): android.app.Dialog {
        var printed = false
        val qris = result.method == "QRIS"
        val status = ui.row(icon(R.drawable.ic_check_circle, R.color.leaf, 17), ui.text(if (result.queue != null) "Lunas · ${result.method}" else "Tersimpan lokal · ${result.method}", 12, R.color.leaf, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
        // Change first (the cashier's immediate task), queue number as one slim row; no number yet -> small waiting note, no empty card.
        val queue = if (result.queue != null) ui.row(
            ui.text("Nomor antrean", 12, R.color.pos_qty_text, 700).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.text(result.queue, 34, R.color.pos_qty_text, 900, lh = 1.1f),
        ).apply { background = ui.shape(R.color.pos_blue_bg, radius = 14); setPadding(ui.px(16), ui.px(8), ui.px(16), ui.px(8)) }
        else ui.text("Menunggu nomor antrean", 11, R.color.pos_queue_sub)
        val root = plainCard(modalHeader(ui.text("Pembayaran berhasil", 21, R.color.ink, 900)) { controller.closeResult() }, status.also { it.layoutParams = ui.lp(-1, -2, top = 3) })
        (root.getChildAt(0) as View).setPadding(0, 0, 0, ui.px(5))
        if (!qris && result.changeRp > 0) root.addView(ui.row(
            ui.text("Serahkan kembalian", 12, R.color.pos_finish_text, 800).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.money(ui.rupiah(result.changeRp), 26, R.color.pos_finish_text, 900),
        ).apply { background = ui.shape(R.color.pos_finish_bg, R.color.pos_finish_line, 13); setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)) }, ui.lp(-1, -2, top = 10))
        root.addView(queue, ui.lp(-1, -2, top = 8))
        val printNote = ui.text("Tiket kerja belum dicetak", 11, R.color.muted).also { it.minimumHeight = ui.px(40); it.gravity = Gravity.CENTER_VERTICAL;  it.layoutParams = ui.lp(-2, -2, start = 6) }
        root.addView(ui.row(icon(R.drawable.ic_printer, R.color.muted, 15), printNote, gravity = Gravity.CENTER).apply { accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE }, ui.lp(-1, -2, top = 4))
        val actions = ui.row(gravity = Gravity.END or Gravity.CENTER_VERTICAL).apply { setPadding(ui.px(24), ui.px(6), ui.px(24), ui.px(10)) }
        lateinit var drawActions: () -> Unit
        fun printTicket() {
            val work = result.work ?: return toast("Tiket tidak dapat dicetak.")
            printed = true
            printActions?.apply {
                watch(work) { n -> activity.runOnUiThread { printNote.text = if (n.bluetoothFix) n.text + " Ketuk di sini." else n.text; printNote.isClickable = n.bluetoothFix; printNote.setOnClickListener(if (n.bluetoothFix) View.OnClickListener { openBluetoothSettings() } else null) } }
                tickets(work)
            }
            drawActions()
        }
        drawActions = {
            actions.removeAllViews()
            val done = iconButton("Pesanan baru", if (printed) R.drawable.ic_arrow_right else null, 12, 48, printed, 10, 11) { controller.closeResult() }
            val print = if (printed) iconButton("Cetak ulang tiket", null, 12, 48, false, 10, 11) { printTicket() } else iconButton("Cetak tiket kerja", R.drawable.ic_printer, 12, 48, true, 10, 11) { printTicket() }
            val first = if (printed) done else print
            val second = if (printed) print else done
            actions.addView(second.also { it.layoutParams = ui.lp(-2, ui.px(48)) })
            actions.addView(first.also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8) })
        }
        drawActions()
        val line = { label: String, value: String -> ui.row(ui.text(label, 12, R.color.ink).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, ui.money(value, 12, R.color.ink, 700)) }
        val body = ui.column(
            line("Total", ui.rupiah(result.totalRp)).also { it.layoutParams = ui.lp(-1, -2, top = 2) },
            line(if (qris) "QRIS diterima" else "Tunai diterima", ui.rupiah(result.tenderedRp)),
        ).apply { visibility = View.GONE }
        if (result.reference.isNotEmpty()) body.addView(ui.text("Ref: ${result.reference}", 11, R.color.muted), ui.lp(-1, -2, top = 6))
        body.addView(ui.row(
            iconButton("Cetak struk", null, 11, 48, false, 11, 8) { result.receipt?.let { printActions?.receiptOf(it) } ?: toast("Struk tidak dapat dicetak.") },
            iconButton("Lihat antrean", null, 11, 48, false, 11, 8) { controller.closeResult(); onGoQueue() }.also { it.layoutParams = ui.lp(-2, -2, start = 8) },
        ), ui.lp(-1, -2, top = 12))
        val summary = ui.text("Detail pembayaran & struk", 11, R.color.muted, 700).apply {
            setPadding(0, ui.px(4), 0, ui.px(4)); isClickable = true; minimumHeight = ui.px(48); gravity = Gravity.CENTER_VERTICAL
            setOnClickListener { body.visibility = if (body.visibility == View.GONE) View.VISIBLE else View.GONE }
        }
        root.addView(ui.column(summary, body).apply {
            background = android.graphics.drawable.LayerDrawable(arrayOf(ColorDrawable(ui.color(R.color.pos_cart_line)), ColorDrawable(ui.color(R.color.paper)))).apply { setLayerInset(1, 0, 1, 0, 0); setLayerGravity(0, Gravity.TOP); setLayerHeight(0, 1) }
            setPadding(0, ui.px(2), 0, 0)
        }, ui.lp(-1, -2, top = 4))
        return newDialog(root, 440, pinned = actions).apply { setOnCancelListener { controller.closeResult() } }
    }

    private fun bottomLine() = android.graphics.drawable.LayerDrawable(arrayOf(ColorDrawable(ui.color(R.color.pos_cart_line)), ColorDrawable(ui.color(R.color.paper)))).apply {
        setLayerInset(1, 0, 0, 0, 1)
        setLayerGravity(0, Gravity.BOTTOM); setLayerHeight(0, 1)
    }

    // ---------- shared view helpers

    private fun icon(res: Int, color: Int, size: Int) = ui.icon(res, color, size)

    private fun afterChange(block: (String) -> Unit) = object : TextWatcher {
        override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
        override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
        override fun afterTextChanged(s: Editable?) = block(s.toString())
    }

    private fun newDialog(content: View, widthDp: Int, scroll: Boolean = true, pinned: View? = null) = ui.dialog(content, widthDp, scroll, pinned)

    private fun modalHeader(title: View, onClose: () -> Unit) = ui.modalHeader(title, onClose)

    // ---------- item dialog (options)

    private inner class ItemDialog(private val draft: ItemDraft) {
        private val dialog: android.app.Dialog
        private val rows = mutableMapOf<String, Triple<View, View, TextView?>>()
        private val groupHints = mutableMapOf<String, TextView>()
        private val notes = EditText(activity)
        private lateinit var quantity: EditText
        private val price = ui.text("", 20, R.color.ink, 900)
        private val status = ui.text("", 12, R.color.pos_attention_text, 800, Gravity.END)
        private val save = ui.button(if (draft.index == null) "Tambah ke pesanan" else "Simpan perubahan", 12, R.color.paper, R.color.leaf, radius = 13, padH = 18, padV = 10) { controller.saveItem() }
        private var groups = emptyList<OptionGroup>()

        fun matches(other: ItemDraft) = other.entry.id == draft.entry.id && other.index == draft.index
        fun show() = dialog.show()
        fun dismiss() = dialog.dismiss()

        init {
            val state = controller.state
            groups = state.groupsOf(draft.entry)
            val category = state.catalog.categories.find { it.id == draft.entry.categoryId }?.name.orEmpty()
            val heading = ui.row(
                *(if (draft.entry.imageUrl.isEmpty()) emptyArray() else arrayOf(ui.photoTile(draft.entry.imageUrl, draft.entry.name, 48, 48, 12))),
                ui.text(draft.entry.name, 20, R.color.ink, 900).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(-2, -2, start = if (draft.entry.imageUrl.isEmpty()) 0 else 10) },
                ui.text("$category · ${ui.rupiah(draft.entry.priceRp)} / porsi", 12, R.color.muted).apply { maxLines = 1; ellipsize = android.text.TextUtils.TruncateAt.END }.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) },
                gravity = Gravity.CENTER_VERTICAL,
            )
            val left = ui.column()
            // Detail popup: description lives here, not on the card.
            if (draft.entry.description.isNotBlank()) left.addView(ui.text(draft.entry.description, 12, R.color.muted, lh = 1.4f), ui.lp(-1, -2, top = 0).apply { bottomMargin = ui.px(10) })
            groups.forEachIndexed { i, g -> left.addView(fieldset(g), ui.lp(-1, -2, top = if (i == 0) 0 else 10)) }
            notes.apply {
                hint = "Catatan untuk dapur / bar"; setText(draft.notes); minLines = 1; maxLines = 3; gravity = Gravity.TOP
                textSize = ui.sp(14); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
                typeface = ui.font(800)
                background = ui.shape(R.color.paper, R.color.pos_field_line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE
                addTextChangedListener(afterChange { controller.setNotes(it) })
            }
            val optionScroll = left.apply { setPadding(0, ui.px(3), ui.px(12), ui.px(8)) }

            fun step(label: String, desc: String, delta: Int) = ui.text(label, 20, R.color.ink, 900, Gravity.CENTER).apply {
                background = ui.shape(R.color.paper, R.color.pos_optional_line, 24).also { it.shape = GradientDrawable.OVAL }
                isClickable = true; setOnClickListener { controller.setDraftQuantity(delta) }; contentDescription = desc
                layoutParams = ui.lp(ui.px(48), ui.px(48))
            }
            quantity = qtyField("1") { }.apply { setOnFocusChangeListener(null); setOnEditorActionListener(null); addTextChangedListener(afterChange { controller.typeDraftQuantity(it) }) }
            quantity.layoutParams = ui.lp(ui.px(56), ui.px(48), start = 8)
            val qty = ui.row(step("−", "Kurangi jumlah", -1), quantity, step("+", "Tambah jumlah", 1).also { it.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 8) }, gravity = Gravity.CENTER)
            val side = ui.column(
                ui.text("Jumlah", 12, R.color.ink, 800),
                qty.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
                ui.text("Catatan (opsional)", 12, R.color.ink, 800).also { it.layoutParams = ui.lp(-2, -2, top = 12) },
                notes.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
            )
            val sidePane = side.apply { background = ui.shape(R.color.pos_side_bg, R.color.pos_side_line, 18); setPadding(ui.px(14), ui.px(14), ui.px(14), ui.px(14)) }
            val grid = ui.row(optionScroll.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, sidePane.also { it.layoutParams = ui.lp(ui.px(250), -2, start = 16) }, gravity = Gravity.TOP)
            val root = ui.column(modalHeader(heading) { controller.closeItem() }, grid).apply {
                background = ui.shape(R.color.paper, radius = 25); setPadding(ui.px(22), ui.px(6), ui.px(22), ui.px(8))
            }
            val subtotal = ui.column(ui.text("Subtotal item", 11, R.color.muted), price.also { it.layoutParams = ui.lp(-2, -2) })
            val foot = (ui.footer(save) as ViewGroup).apply {
                addView(subtotal, 0, ui.lp(-2, -2))
                addView(status, 1, ui.lp(0, -2, start = 12, weight = 1f))
                save.layoutParams = ui.lp(-2, ui.px(48), start = 12)
            }
            dialog = newDialog(root, 790, pinned = foot).apply { setOnCancelListener { controller.closeItem() } }
        }

        private fun badge(label: String, required: Boolean) = ui.text(label, 10, if (required) R.color.pos_amber_text else R.color.pos_blue, if (required) 900 else 800, Gravity.CENTER).apply {
            background = ui.shape(if (required) R.color.pos_amber_badge else R.color.pos_optional_badge, radius = 6)
            setPadding(ui.px(6), ui.px(2), ui.px(6), ui.px(2)); layoutParams = ui.lp(-2, -2, start = 6)
        }

        private fun fieldset(group: OptionGroup): View {
            val required = group.required
            val hint = ui.text(if (required) "Pilih salah satu agar pesanan dapat ditambahkan." else "Boleh dilewati. Harga ditambahkan per porsi.", 11, R.color.muted)
            groupHints[group.id] = hint
            val list = ui.column()
            group.choices.forEach { choice ->
                val indicator = View(activity)
                val label = ui.text(choice.name, 12, R.color.ink, 700)
                val priceText = ui.money(if (choice.priceRp == 0L) "Gratis" else "+ ${ui.rupiah(choice.priceRp)}", 11, R.color.ink, 700)
                val row = ui.row(indicator.also { it.layoutParams = ui.lp(ui.px(18), ui.px(18)) }, label.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, priceText).apply {
                    setPadding(ui.px(11), ui.px(10), ui.px(11), ui.px(10)); minimumHeight = ui.px(48); isClickable = true
                    setOnClickListener { controller.pick(group, choice.id) }
                }
                rows[choice.id] = Triple(row, indicator, priceText)
                list.addView(row, ui.lp(-1, -2, top = if (list.childCount == 0) 0 else 7))
            }
            val legend = ui.row(ui.text(group.name, 14, R.color.ink, 900), badge(if (required) "Wajib · pilih ${group.min}" else "Opsional", required))
            return ui.column(legend, hint.also { it.layoutParams = ui.lp(-1, -2, top = 6) }, list.also { it.layoutParams = ui.lp(-1, -2, top = 9) }).apply {
                background = ui.shape(if (required) R.color.pos_amber_bg else R.color.pos_optional_bg, if (required) R.color.pos_amber_line else R.color.pos_optional_line, 16)
                setPadding(ui.px(13), ui.px(13), ui.px(13), ui.px(13))
            }
        }

        fun refresh(state: PosState) {
            val d = state.item ?: return
            groups.forEach { group ->
                val chosen = group.choices.filter { it.id in d.picked }
                group.choices.forEach { c ->
                    val (row, indicator, _) = rows.getValue(c.id)
                    val on = c.id in d.picked
                    row.background = if (on) selectedRow() else ui.shape(R.color.paper, R.color.pos_choice_line, 11)
                    indicator.background = indicatorShape(on, group.max == 1)
                }
                groupHints.getValue(group.id).text = when {
                    chosen.isNotEmpty() && group.required -> "✓ Terpilih: " + chosen.joinToString { it.name }
                    group.required -> "Pilih salah satu agar pesanan dapat ditambahkan."
                    group.max > 0 -> "Boleh dilewati. Maksimal ${group.max}. Harga ditambahkan per porsi."
                    else -> "Boleh dilewati. Harga ditambahkan per porsi."
                }
            }
            if (quantity.text.toString() != d.qtyText) quantity.setText(d.qtyText)
            quantity.background = ui.shape(R.color.paper, if (d.quantityValid) R.color.pos_optional_line else R.color.error, 12)
            price.text = if (d.quantityValid) ui.rupiah(state.draftUnitRp * d.quantity) else "—"
            val missing = com.thekujie.pos.domain.PosRules.brokenGroup(groups, d.picked)
            val ok = missing == null && d.quantityValid
            save.isEnabled = ok
            ui.primaryState(save, ok)
            status.text = when {
                !d.quantityValid -> "Jumlah harus 1–999"
                missing != null -> "Pilih $missing dulu"
                else -> ""
            }
            quantity.setTextColor(ui.color(R.color.ink))
        }

        private fun selectedRow() = android.graphics.drawable.LayerDrawable(arrayOf(ui.shape(R.color.pos_method_bg, R.color.pos_method_line, 11), ui.shape(R.color.leaf, radius = 0))).apply {
            setLayerInset(1, 0, ui.px(8), ui.px(1000), ui.px(8)); setLayerWidth(1, ui.px(3)); setLayerGravity(1, Gravity.START or Gravity.CENTER_VERTICAL)
        }

        private fun indicatorShape(on: Boolean, radio: Boolean) = GradientDrawable().apply {
            if (radio) shape = GradientDrawable.OVAL else cornerRadius = ui.px(4).toFloat()
            if (on) { setColor(ui.color(R.color.paper)); setStroke(ui.px(5), ui.color(R.color.leaf)) } else { setColor(ui.color(R.color.paper)); setStroke(ui.px(2), ui.color(R.color.pos_hint)) }
        }

        private fun semantic(message: String, ok: Boolean) = ui.row(ui.text(message, 12, if (ok) R.color.pos_change_text else R.color.pos_attention_text)).apply {
            background = ui.shape(if (ok) R.color.pos_change_bg else R.color.pos_attention_bg, if (ok) R.color.pos_change_line else R.color.pos_amber_line, 13)
            setPadding(ui.px(9), ui.px(9), ui.px(9), ui.px(9))
        }
    }

    // ---------- payment dialog

    private inner class PayDialog {
        private val dialog: android.app.Dialog
        private val money = EditText(activity)
        private val labelField = EditText(activity)
        private val labelTitle = ui.text("Nomor meja", 12, R.color.pos_pay_label, 800)
        private val labelError = ui.text("", 12, R.color.error)
        private val reference = EditText(activity)
        private val qrisMoney = EditText(activity)
        private val verified = android.widget.CheckBox(activity)
        private val error = ui.text("", 12, R.color.error)
        private val qrisError = ui.text("", 12, R.color.error)
        private val summary = ui.text("", 11, R.color.muted)
        private val footerTotal = ui.text("", 12, R.color.muted, 800, lh = 1.2f)
        private val footerTitle = ui.money("Pembayaran", 14, R.color.ink, 900, lh = 1.2f)
        private var shortScreen = false
        private var moneyCol: View? = null
        private val cashTotal = ui.money("", 24, R.color.ink, 900)
        private val cashChangeLabel = ui.text("Kembalian", 11, R.color.pos_change_text)
        private val cashChange = ui.money("—", 24, R.color.pos_change_text, 900)
        private val cashChangeBox = ui.column(cashChangeLabel, cashChange)
        private fun statBox(label: Any, value: View): View {
            val l = if (label is View) label else ui.text(label.toString(), 11, R.color.muted)
            return if (l === cashChangeLabel) cashChangeBox.apply { removeAllViews(); addView(cashChangeLabel); addView(value); background = ui.shape(R.color.pos_change_bg, R.color.pos_change_line, 14); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)) }
            else ui.column(l, value).apply { background = ui.shape(R.color.soft, R.color.line, 14); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)) }
        }
        private val total = ui.money("", 32, R.color.paper, 900)
        private lateinit var changeBox: View
        private lateinit var sidePane: View
        private lateinit var cashFields: View
        private lateinit var qrisFields: View
        private lateinit var qrisOutcome: View
        private lateinit var cashTab: View
        private lateinit var qrisTab: View
        private val qrisStatusIcon = ImageView(activity)
        private val qrisStatus = ui.text("", 12, R.color.pos_attention_text)
        private val changeLabel = ui.text("Kembalian", 11, R.color.pos_change_text)
        private val change = ui.money("—", 27, R.color.pos_change_text, 900)
        private val confirm = ui.button("Konfirmasi pembayaran", 12, R.color.paper, R.color.leaf, radius = 13, padH = 18, padV = 10) { controller.submit() }
        private val presets = ui.row()
        private var presetKey = ""
        private var formatting = false

        private val qrisImage = ImageView(activity).apply { scaleType = ImageView.ScaleType.FIT_CENTER; layoutParams = ui.lp(ui.px(200), ui.px(200)) }
        private val qrisMerchant = ui.text("", 12, R.color.pos_pay_label, 800)
        private val qrisHint = ui.text("", 12, R.color.muted)
        private val qrisImageBox = ui.column(qrisImage, qrisMerchant.also { it.layoutParams = ui.lp(-2, -2, top = 6) }, qrisHint).apply {
            gravity = Gravity.CENTER_HORIZONTAL; background = ui.shape(R.color.paper, R.color.line, 15); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        }
        private var qrisShown = ""

        /** Display only: payment stays possible while the image is missing or offline. */
        fun showQris(st: com.thekujie.pos.application.QrisPreviewState) {
            val v = com.thekujie.pos.application.QrisPreviewRules.view(st)
            val img = v as? com.thekujie.pos.application.QrisView.Image
            qrisImage.visibility = if (img != null) View.VISIBLE else View.GONE
            qrisMerchant.visibility = if (img != null) View.VISIBLE else View.GONE
            qrisHint.visibility = if (img == null) View.VISIBLE else View.GONE
            qrisHint.text = when (v) { is com.thekujie.pos.application.QrisView.Missing -> v.text; is com.thekujie.pos.application.QrisView.Loading -> "Memuat gambar QRIS…"; else -> "" }
            if (img != null) {
                qrisMerchant.text = img.merchant; qrisImage.contentDescription = "Gambar QRIS ${img.merchant}"
                if (qrisShown != img.path) { qrisShown = img.path; ui.loadImage(img.path, qrisImage) }
            }
        }

        private var hidden = false
        fun show() {
            if (hidden) {
                // Window already added and laid out while invisible: reveal it instead of paying add + relayout on the tap.
                hidden = false
                dialog.window?.apply {
                    setDimAmount(0.6f); attributes = attributes.apply { alpha = 1f }
                    // Focus (IME/autofill start) costs ~40ms; take it one frame after the dialog is visible.
                    decorView.postDelayed({ if (dialog.isShowing) dialog.window?.clearFlags(android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) }, 50)
                }
            }
            dialog.show()
        }
        fun dismiss() = dialog.dismiss()

        /** Lay the views out once before the tap so the first visible frame reuses text layouts and shapes. */
        fun prewarm(state: PosState) {
            refresh(state)
            val dm = activity.resources.displayMetrics
            val w = minOf(ui.px(710), (dm.widthPixels * 0.94f).toInt())
            val decor = dialog.window?.decorView ?: return
            decor.measure(View.MeasureSpec.makeMeasureSpec(w, View.MeasureSpec.EXACTLY), View.MeasureSpec.makeMeasureSpec(dm.heightPixels, View.MeasureSpec.AT_MOST))
            // Add the window now, fully transparent and untouchable, so show() on tap is only a flag flip.
            dialog.window?.apply {
                addFlags(android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE or android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE)
                setDimAmount(0f); attributes = attributes.apply { alpha = 0f }
            }
            hidden = true; dialog.show()
        }

        private fun methodTab(label: String, iconRes: Int, method: String): View {
            // Mockup .kc-methods: big card, icon + bold title + muted subtext, centered.
            val on = false
            val tint = R.color.ink
            return ui.column(
                ui.text(label, 14, tint, 900, Gravity.CENTER),
                ui.text(if (method == "Tunai") "Hitung kembalian" else "Pindai kode QR", 11, R.color.muted).also { it.gravity = Gravity.CENTER_HORIZONTAL; it.layoutParams = ui.lp(-2, -2, top = 2) },
            ).apply {
                gravity = Gravity.CENTER
                isClickable = true; isFocusable = true; contentDescription = label
                tag = method
                setOnClickListener { controller.setMethod(method) }
            }
        }

        private fun styleTab(view: View, on: Boolean) { view.background = ui.shape(if (on) R.color.pos_method_bg else R.color.paper, if (on) R.color.pos_method_line else R.color.line, 14); view.isSelected = on }

        private fun moneyBox(field: EditText, size: Int, onDigits: (String) -> Unit): View {
            field.apply {
                setSingleLine(); includeFontPadding = false; gravity = Gravity.CENTER_VERTICAL; setPadding(0, 0, 0, 0); inputType = InputType.TYPE_CLASS_NUMBER; keyListener = android.text.method.DigitsKeyListener.getInstance("0123456789"); background = null; hint = "0"
                imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_DONE
                setOnEditorActionListener { v, _, _ -> v.clearFocus(); (v.context.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
                textSize = ui.sp(size); setTextColor(ui.color(R.color.pos_pay_label)); setHintTextColor(ui.color(R.color.pos_hint))
                typeface = ui.font(900)
                addTextChangedListener(afterChange { raw -> if (!formatting) { formatting = true; val digits = raw.filter(Char::isDigit).take(12); setText(group(digits)); setSelection(text.length); formatting = false; onDigits(digits) } })
            }
            ui.centerDigits(field)
            return ui.row(ui.text("Rp", 18, R.color.pos_pay_label, 800), field.also { it.layoutParams = ui.lp(0, -1, start = 6, weight = 1f) }).apply {
                background = ui.shape(R.color.paper, R.color.pos_field_line, 13, 1.5f); setPadding(ui.px(13), 0, ui.px(13), 0); ui.focusOnTap(this, field)
            }
        }

        init {
            cashTab = methodTab("Tunai", R.drawable.ic_banknote, "Tunai"); qrisTab = methodTab("QRIS", R.drawable.ic_scan_line, "QRIS")
            shortScreen = activity.resources.displayMetrics.let { it.heightPixels / it.density < 480f }
            val methods = ui.row(cashTab.also { it.layoutParams = ui.lp(0, if (shortScreen) -1 else ui.px(52), weight = 1f) }, qrisTab.also { it.layoutParams = ui.lp(0, if (shortScreen) -1 else ui.px(52), start = 9, weight = 1f) })

            val field = moneyBox(money, 22) { controller.setTendered(it) }
            // Short screens: no label, field and quick amounts share one row so both stay above the keyboard.
            money.contentDescription = "Uang tunai diterima"
            cashFields = if (shortScreen) ui.column(
                ui.row(
                    statBox("Total tagihan", cashTotal).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                    statBox(cashChangeLabel, cashChange).also { it.layoutParams = ui.lp(0, -2, start = 8, weight = 1f) },
                ),
                presets.also { it.layoutParams = ui.lp(-1, -2, top = 8) },
                error.also { it.layoutParams = ui.lp(-1, -2, top = 4); it.textSize = 11f },
            ).apply { background = ui.shape(R.color.pos_pay_box_bg, R.color.pos_pay_box_line, 15); setPadding(ui.px(10), ui.px(8), ui.px(10), ui.px(8)) }
            else ui.column(
                ui.text("Uang tunai diterima", 13, R.color.pos_pay_label, 800),
                field.also { it.layoutParams = ui.lp(-1, ui.px(60), top = 8) },
                presets.also { it.layoutParams = ui.lp(-1, -2, top = 10) },
                error.also { it.layoutParams = ui.lp(-1, -2, top = 9) },
            ).apply { background = ui.shape(R.color.pos_pay_box_bg, R.color.pos_pay_box_line, 15); setPadding(ui.px(14), ui.px(14), ui.px(14), ui.px(14)) }

            val note = ui.row(icon(R.drawable.ic_shield_check, R.color.pos_attention_text, 16), ui.text("Cocokkan nominal, waktu, dan referensi di ShopeePay.", 12, R.color.pos_attention_text).also { it.layoutParams = ui.lp(0, -2, start = 7, weight = 1f) }, gravity = Gravity.TOP).apply {
                background = ui.shape(R.color.pos_attention_bg, R.color.pos_amber_line, 13); setPadding(ui.px(13), ui.px(11), ui.px(13), ui.px(11))
            }
            reference.apply {
                setSingleLine(); inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS; background = null; hint = "SP-241026-001"
                imeOptions = android.view.inputmethod.EditorInfo.IME_ACTION_DONE
                setOnEditorActionListener { v, _, _ -> v.clearFocus(); (v.context.getSystemService(android.content.Context.INPUT_METHOD_SERVICE) as android.view.inputmethod.InputMethodManager).hideSoftInputFromWindow(v.windowToken, 0); true }
                textSize = ui.sp(14); setTextColor(ui.color(R.color.pos_pay_label)); setHintTextColor(ui.color(R.color.pos_hint)); typeface = ui.font(800)
                contentDescription = "Referensi penerimaan"
                addTextChangedListener(afterChange { controller.setQrisRef(it) })
            }
            val refBox = ui.row(reference.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }).apply {
                background = ui.shape(R.color.paper, R.color.pos_field_line, 13, 1.5f); setPadding(ui.px(13), 0, ui.px(13), 0); ui.focusOnTap(this, reference)
            }
            val amountBox = moneyBox(qrisMoney, 22) { controller.setQrisAmount(it) }
            // Nominal then Referensi: Next from the amount (Done only on the last field).
            qrisMoney.imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or android.view.inputmethod.EditorInfo.IME_ACTION_NEXT
            qrisMoney.setOnEditorActionListener { _, _, _ -> reference.requestFocus(); true }
            verified.apply {
                text = "Penerimaan sudah saya cocokkan."; textSize = ui.sp(12); setTextColor(ui.color(R.color.pos_attention_text)); typeface = ui.font(400)
                buttonTintList = android.content.res.ColorStateList.valueOf(ui.color(R.color.leaf)); minimumHeight = ui.px(48)
                setOnCheckedChangeListener { _, on -> controller.setQrisChecked(on) }
            }
            // Nominal + referensi side by side at the top so the amount shows without scrolling; the hint note sits below.
            val amountCol = ui.column(
                ui.text("Nominal QRIS masuk", 12, R.color.pos_pay_label, 800),
                amountBox.also { it.layoutParams = ui.lp(-1, ui.px(52), top = 6) },
            )
            val refCol = ui.column(
                ui.text("Referensi penerimaan", 12, R.color.pos_pay_label, 800),
                refBox.also { it.layoutParams = ui.lp(-1, ui.px(52), top = 6) },
            )
            qrisFields = ui.column(
                qrisImageBox.also { it.layoutParams = ui.lp(-1, -2) },
                ui.column(
                    ui.row(amountCol.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, refCol.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }, gravity = Gravity.TOP),
                    qrisError.also { it.layoutParams = ui.lp(-1, -2, top = 6) },
                ).apply { background = ui.shape(R.color.pos_pay_box_bg, R.color.pos_pay_box_line, 15); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)) },
                ui.row(verified).apply { background = ui.shape(R.color.pos_attention_bg, null, 12); setPadding(ui.px(9), 0, ui.px(12), 0) }.also { it.layoutParams = ui.lp(-1, -2, top = 8) },
                note.also { it.layoutParams = ui.lp(-1, -2, top = 8) },
            )
            labelField.apply {
                setSingleLine(); includeFontPadding = false; gravity = Gravity.CENTER_VERTICAL; setPadding(0, 0, 0, 0); inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS; background = null
                filters = arrayOf(android.text.InputFilter { src, st, en, dest, ds, de -> com.thekujie.pos.domain.TextRules.clip(src, st, en, PosRules.LABEL_MAX - com.thekujie.pos.domain.TextRules.length(dest.subSequence(0, ds)) - com.thekujie.pos.domain.TextRules.length(dest.subSequence(de, dest.length))) })
                imeOptions = android.view.inputmethod.EditorInfo.IME_ACTION_NEXT
                textSize = ui.sp(22); setTextColor(ui.color(R.color.pos_pay_label)); setHintTextColor(ui.color(R.color.pos_hint)); typeface = ui.font(900)  // same size and weight as the money field
                contentDescription = "Identitas pesanan"
                addTextChangedListener(afterChange { controller.setCustomerLabel(it) })
            }
            val labelBox = ui.row(labelField.also { it.layoutParams = ui.lp(0, -1, weight = 1f) }).apply {
                background = ui.shape(R.color.paper, R.color.pos_field_line, 13, 1.5f); setPadding(ui.px(13), 0, ui.px(13), 0); ui.focusOnTap(this, labelField)
            }
            // IME "Berikutnya" from the order label must land in the cash field; default order picked the Tunai tab and scrolled the sheet away.
            labelField.setOnEditorActionListener { _, _, _ -> (if (qrisFields.visibility == View.VISIBLE) qrisMoney else money).let { it.requestFocus(); true } }
            val labelCol = ui.column(labelTitle, labelBox.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) }, labelError.also { it.layoutParams = ui.lp(-1, -2, top = 4) })
            // Methods on their own row (Tunai | QRIS equal width), order label full width on the next row, then the method fields.
            // Short landscape (411dp): methods and order label share one row so cash field + quick amounts fit without scrolling.
            // Short landscape: Nomor meja and Uang diterima sit side by side at the very top, so with the keyboard open both (label + field) stay in the small viewport.
            if (shortScreen) moneyCol = ui.column(ui.text("Uang diterima", 12, R.color.ink, 800), field.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 6) })
            val top = if (shortScreen && ui.dense) ui.column(labelCol.also { it.layoutParams = ui.lp(-1, -2) }, moneyCol!!.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, methods.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 10) })
            else if (shortScreen) ui.column(
                ui.row(labelCol.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, moneyCol!!.also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) }, gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2) },
                methods.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 10) })
            else ui.column(methods.also { it.layoutParams = ui.lp(-1, -2) }, labelCol.also { it.layoutParams = ui.lp(-1, -2, top = 10) })
            val leftSide = ui.column(top, cashFields.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, qrisFields.also { it.layoutParams = ui.lp(-1, -2, top = 10) })

            changeBox = ui.column(changeLabel, change).apply {
                background = ui.shape(R.color.pos_change_bg, R.color.pos_change_line, 14); setPadding(ui.px(12), ui.px(12), ui.px(12), ui.px(12))
            }
            qrisOutcome = ui.row(qrisStatusIcon.also { it.layoutParams = ui.lp(ui.px(16), ui.px(16)) }, qrisStatus.also { it.layoutParams = ui.lp(0, -2, start = 7, weight = 1f) }, gravity = Gravity.CENTER_VERTICAL).apply {
                setPadding(ui.px(12), ui.px(11), ui.px(12), ui.px(11)); accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            }
            val side = ui.column(
                summary,
                // Mockup .kc-paytotal: dark green panel (#327a32), big total, confirm button beneath.
                ui.column(
                    ui.text("Total tagihan", 11, R.color.pos_pay_total_sub),
                    total,
                ).apply { background = ui.shape(R.color.pos_pay_total_bg, radius = 15); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)); layoutParams = ui.lp(-1, -2, top = 8) },
                changeBox, qrisOutcome,
            ).apply { background = ui.shape(R.color.pos_pay_side_bg, R.color.pos_pay_side_line, 18); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)) }

            sidePane = side
            val grid = ui.row(leftSide.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, side.also { it.layoutParams = ui.lp(ui.px(240), -2, start = 20) }, gravity = Gravity.TOP)
            val content = ui.column(modalHeader(ui.text("Pembayaran", 23, R.color.ink, 900)) { controller.closePay() }, grid).apply { setPadding(ui.px(22), ui.px(if (shortScreen) 12 else 22), ui.px(22), ui.px(8)) }
            // Primary action pinned right under the scrolling body: always visible, right-aligned.
            // Title + total live in the footer line too: the header collapses under the keyboard, this one never does.
            val footer = ui.row(
                ui.column(footerTitle.also { it.layoutParams = ui.lp(-2, -2) }, footerTotal.also { it.layoutParams = ui.lp(-2, -2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                confirm.also { it.layoutParams = ui.lp(-2, ui.px(48)) }, gravity = Gravity.END or Gravity.CENTER_VERTICAL,
            ).apply { setPadding(ui.px(22), ui.px(4), ui.px(22), ui.px(8)) }
            dialog = ui.dialog(content, 710, pinned = footer, ime = false).apply { setOnCancelListener { controller.closePay() } }
        }

        fun refresh(state: PosState) {
            labelTitle.text = PosRules.labelTitle(state.takeaway)
            labelField.hint = if (state.takeaway) "Nama pelanggan" else "Nomor meja, mis. 12"
            if (state.customerLabel.isEmpty() && labelField.text.isNotEmpty()) labelField.setText("")
            labelError.text = if (state.customerLabel.isNotEmpty() && !state.labelOk) "Isi ${PosRules.labelTitle(state.takeaway).lowercase()}." else ""
            labelError.visibility = if (labelError.text.isEmpty()) View.GONE else View.VISIBLE
            val qris = state.method == "QRIS"
            styleTab(cashTab, !qris); styleTab(qrisTab, qris)
            cashFields.visibility = if (qris) View.GONE else View.VISIBLE
            moneyCol?.visibility = if (qris) View.GONE else View.VISIBLE
            qrisFields.visibility = if (qris) View.VISIBLE else View.GONE
            changeBox.visibility = if (qris || shortScreen) View.GONE else View.VISIBLE
            sidePane.visibility = if (shortScreen && !qris) View.GONE else View.VISIBLE
            qrisOutcome.visibility = if (qris) View.VISIBLE else View.GONE
            val due = state.dueRp
            summary.text = "${if (state.takeaway) "Takeaway" else "Dine in"} · ${state.itemCount} item"
            total.text = ui.rupiah(due); footerTitle.text = "Pembayaran · Total " + ui.rupiah(due)
            footerTotal.text = summary.text
            if (qris) {
                val check = state.qris
                val shown = if (state.payError.isNotEmpty()) state.payError else check.error
                qrisError.text = shown; qrisError.visibility = if (shown.isEmpty()) View.GONE else View.VISIBLE
                val ready = check.ok
                qrisOutcome.background = ui.shape(if (ready) R.color.pos_change_bg else R.color.pos_attention_bg, if (ready) R.color.pos_change_line else R.color.pos_amber_line, 13)
                val tone = if (ready) R.color.pos_change_text else R.color.pos_attention_text
                qrisStatus.setTextColor(ui.color(tone)); qrisStatusIcon.setImageResource(if (ready) R.drawable.ic_check_circle else R.drawable.ic_clock); qrisStatusIcon.setColorFilter(ui.color(tone))
                qrisStatus.text = if (state.busy) "Memeriksa pembayaran QRIS…" else if (ready) "Siap disahkan" else "Menunggu pemeriksaan"
                confirm.text = "Sahkan pembayaran QRIS"
                confirm.isEnabled = ready && state.labelOk && !state.busy
                if (state.qrisAmountText.isEmpty() && qrisMoney.text.isNotEmpty()) qrisMoney.setText("")
                if (state.qrisRef.isEmpty() && reference.text.isNotEmpty()) reference.setText("")
                if (verified.isChecked != state.qrisChecked) verified.isChecked = state.qrisChecked
            } else {
                val tendered = state.tenderedRp
                val short = tendered != null && tendered in 1 until due
                val ok = tendered != null && !short && tendered > 0
                changeLabel.text = if (short) "Kekurangan" else "Kembalian"
                changeBox.background = ui.shape(if (short) R.color.pos_attention_bg else R.color.pos_change_bg, if (short) R.color.pos_amber_line else R.color.pos_change_line, 14)
                val tone = ui.color(if (short) R.color.pos_attention_text else R.color.pos_change_text)
                changeLabel.setTextColor(tone); change.setTextColor(tone)
                cashChangeLabel.text = changeLabel.text; cashChangeLabel.setTextColor(tone); cashChange.setTextColor(tone)
                cashChangeBox.background = ui.shape(if (short) R.color.pos_attention_bg else R.color.pos_change_bg, if (short) R.color.pos_amber_line else R.color.pos_change_line, 14)
                change.text = when { tendered == null || tendered <= 0 -> "—"; short -> ui.rupiah(due - tendered); else -> ui.rupiah(tendered - due) }
                error.text = if (state.tenderedText.isNotEmpty() && tendered == 0L) "Nominal harus lebih dari Rp0." else if (short) "Kurang ${ui.rupiah(due - tendered!!)}." else if (state.busy) state.message else if (state.message.startsWith("Penjualan") || state.message.contains("gagal")) state.message else ""
                cashChange.text = change.text; cashTotal.text = ui.rupiah(due)
                confirm.text = "Konfirmasi pembayaran"
                confirm.isEnabled = ok && state.labelOk && !state.busy
                if (state.tenderedText.isEmpty() && money.text.isNotEmpty()) money.setText("")
            }
            val reason = when {
                state.busy -> ""
                !state.labelOk -> "Isi ${PosRules.labelTitle(state.takeaway).lowercase()} dulu."
                qris -> if (confirm.isEnabled) "" else (state.payError.ifEmpty { state.qris.error }.ifEmpty { "Isi nominal, referensi, lalu centang." })
                state.tenderedRp == null || state.tenderedRp == 0L -> "Isi uang diterima."
                state.tenderedRp!! < due -> "Uang kurang ${ui.rupiah(due - state.tenderedRp!!)}."
                else -> ""
            }
            // Cash covered: one small line with the change (same rupiah source as the Kembalian box), so it shows even with the keyboard up.
            val giveBack = if (qris || reason.isNotEmpty() || state.tenderedRp == null) "" else PosRules.changeFor(state.tenderedRp!!, due)?.let { "Kembalian ${ui.rupiah(it)}" }.orEmpty()
            footerTotal.text = reason.ifEmpty { giveBack.ifEmpty { summary.text.toString() } }
            // Shortfall = red (error 6.4:1); change = the big green line next to the button (change text 7.1:1, 18sp/900), the rest stays small muted.
            val shortfall = !qris && state.tenderedRp?.let { it > 0 && it < due } == true
            footerTotal.setTextColor(ui.color(if (shortfall) R.color.error else if (reason.isNotEmpty()) R.color.pos_attention_text else if (giveBack.isNotEmpty()) R.color.pos_change_text else R.color.muted))
            val big = shortfall || giveBack.isNotEmpty()
            footerTotal.textSize = if (big) 18f else 12f; footerTotal.typeface = ui.font(if (big) 900 else 800)
            ui.primaryState(confirm, confirm.isEnabled)
            val key = "$due"
            if (key != presetKey) { presetKey = key; buildPresets(due) }
        }

        private fun buildPresets(due: Long) {
            presets.removeAllViews()
            PosRules.quickAmounts(due).forEachIndexed { i, amount ->
                presets.addView(ui.button(if (i == 0) "Uang pas" else ui.rupiah(amount), 12, R.color.pos_pay_label, R.color.paper, R.color.pos_pay_line, radius = 9, padH = 10, padV = 8) {
                    money.setText(group("$amount"))
                }.apply { maxLines = 1; setAutoSizeTextTypeUniformWithConfiguration(8, 12, 1, android.util.TypedValue.COMPLEX_UNIT_SP) }, ui.lp(-2, ui.px(48), start = if (i == 0) 0 else 6))
            }
        }

        private fun group(digits: String) = if (digits.isEmpty()) "" else NumberFormat.getIntegerInstance(Locale.forLanguageTag("id-ID")).format(digits.toLong())
    }

    private companion object { const val pageSize = 6; const val ROW_GAP = 8; const val COL_GAP = 8; const val MIN_CARD_DP = 96; const val COMPACT_CARD_DP = 48; const val KEYBOARD_BODY_DP = 260 }
}

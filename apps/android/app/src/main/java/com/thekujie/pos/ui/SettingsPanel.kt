package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.widget.EditText
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.PopupWindow
import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import android.widget.ScrollView
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.domain.readCapped
import com.thekujie.pos.application.PrintStatus
import com.thekujie.pos.application.SettingsController
import com.thekujie.pos.application.SettingsSection
import com.thekujie.pos.application.SettingsState
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.PrinterStatus
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.TicketRules
import com.thekujie.pos.domain.SyncJobStatus

/** What Pengaturan > Printer needs from the shell: live printer status, a permission prompt, a test print, and the last job. */
class PrinterHooks(
    val snapshot: () -> com.thekujie.pos.domain.PrinterSnapshot,
    val requestPermission: () -> Unit,
    val testPrint: () -> Unit,
    val openBluetoothSettings: () -> Unit,
    val lastOutcome: () -> String,
    val busy: () -> Boolean,
    val printTableQr: (String, String) -> Unit = { _, _ -> },
)

/** Pengaturan screen, following mockup `.ks-*`: section rail plus one focused operational panel. */
class SettingsPanel(
    private val activity: Activity,
    private val controller: SettingsController,
    private val host: FrameLayout,
    private val printer: PrinterHooks,
    private val branding: com.thekujie.pos.application.BrandingController,
) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private var built = false
    private var lastMessage = ""
    private var dialog: Dialog? = null
    private var doneAtOpen = 0
    private var formError: TextView? = null
    private var primary: TextView? = null
    private var brandingForm = false
    private var brandingDoneAtOpen = 0
    private val qrCache = HashMap<String, com.thekujie.pos.domain.QrCode.Matrix?>()
    private var qrisPhoto: com.thekujie.pos.domain.PickedPhoto? = null
    private var qrisPhotoLabel: TextView? = null
    private var logoLabel: TextView? = null

    fun start() { controller.load(); branding.load() }
    fun dismiss() { dialog?.dismiss(); dialog = null }

    fun render(state: SettingsState) {
        if (!built) build()
        if (state.message.isNotEmpty() && state.message != lastMessage) {
            PosToast.show(activity, state.message)
            controller.clearMessage()
        }
        lastMessage = state.message
        if (!brandingForm) {
            if (dialog != null && state.done != doneAtOpen) dismiss()
            formError?.apply { text = state.formError; visibility = if (state.formError.isEmpty()) View.GONE else View.VISIBLE }
            primary?.apply { isEnabled = !state.saving; alpha = if (state.saving) .6f else 1f }
        }
        if (shownSection != state.section) { shownSection = state.section; contentScroll.scrollTo(0, 0) }
        (if (short) railH else railScroll).let { it.removeAllViews(); it.addView(sectionRail(state)) }
        contentScroll.removeAllViews(); contentScroll.addView(content(state), FrameLayout.LayoutParams(-1, -2))
    }

    private var shownSection: SettingsSection? = null
    private val short get() = activity.resources.displayMetrics.let { it.heightPixels / it.density < 480f }
    private val railScroll = ScrollView(activity).apply { isVerticalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER }
    private val railH = HorizontalScrollView(activity).apply { isHorizontalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER }
    private val contentScroll = ScrollView(activity).apply { isVerticalScrollBarEnabled = false; overScrollMode = View.OVER_SCROLL_NEVER }

    /** Mockup `.ks-page`: header fixed, rail and panel each scroll on their own, so every submenu is one tap away. */
    private fun build() {
        built = true; host.removeAllViews()
        val pad = if (short) 12 else 18
        dynamic.setPadding(ui.px(pad), ui.px(pad), ui.px(pad), ui.px(pad))
        if (short) {
            // Short landscape: submenu becomes one 48dp tab row beside the title, so the panel gets the full width and height.
            dynamic.addView(ui.row(header().also { it.layoutParams = ui.lp(-2, -2) }, railH.also { it.layoutParams = ui.lp(0, -2, start = 14, weight = 1f) }, gravity = Gravity.CENTER_VERTICAL), ui.lp(-1, -2))
            dynamic.addView(contentScroll.also { it.layoutParams = ui.lp(-1, 0, top = 10, weight = 1f) })
        } else {
            dynamic.addView(header(), ui.lp(-1, -2))
            dynamic.addView(ui.row(railScroll.also { it.layoutParams = ui.lp(ui.px(188), -1) }, contentScroll.also { it.layoutParams = ui.lp(0, -1, start = 14, weight = 1f) }, gravity = Gravity.TOP),
                ui.lp(-1, 0, top = 15, weight = 1f))
        }
        host.addView(dynamic, FrameLayout.LayoutParams(-1, -1))
    }

    private fun header() = if (short) ui.row(ui.text("Pengaturan", 22, R.color.ink, 900, lh = 1.2f)) else ui.row(
        ui.icon(R.drawable.ic_settings, R.color.leaf, 21).apply { background = ui.shape(R.color.ks_icon_bg, radius = 13); setPadding(ui.px(11), ui.px(11), ui.px(11), ui.px(11)); layoutParams = ui.lp(ui.px(43), ui.px(43)) },
        ui.column(ui.text("Pengaturan", 24, R.color.ink, 900), ui.text("Atur operasional kasir dari satu tempat", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) },
    )

    private data class Section(val value: SettingsSection, val label: String, val icon: Int)
    private val sections = listOf(
        Section(SettingsSection.USERS, "User", R.drawable.ic_user_round_cog),
        Section(SettingsSection.CATEGORIES, "Kategori", R.drawable.ic_menu),
        Section(SettingsSection.WORK_GROUPS, "Grup kerja", R.drawable.ic_cooking_pot),
        Section(SettingsSection.ROUNDING, "Pembulatan", R.drawable.ic_scale),
        Section(SettingsSection.TABLE_QR, "QR meja", R.drawable.ic_scan_line),
        Section(SettingsSection.QRIS, "QRIS", R.drawable.ic_wallet),
        Section(SettingsSection.RECEIPT, "Struk", R.drawable.ic_receipt_text),
        Section(SettingsSection.PRINTER, "Printer", R.drawable.ic_printer),
        Section(SettingsSection.SYNC, "Sinkronisasi", R.drawable.ic_refresh_cw),
    )

    private fun sectionRail(state: SettingsState): View {
        val column = if (short) ui.row() else ui.column()
        sections.filter { it.value in state.sections }.forEachIndexed { index, section ->
            val on = state.section == section.value
            val item = ui.row(
                *listOfNotNull(ui.icon(section.icon, if (on) R.color.leaf else R.color.ks_nav_text, 18).takeIf { !short || on }).toTypedArray(),
                ui.text(section.label, 12, if (on) R.color.ink else R.color.ks_nav_text, if (on) 800 else 600).also { it.layoutParams = if (short) ui.lp(-2, -2, start = if (on) 6 else 0) else ui.lp(0, -2, start = 10, weight = 1f) },
            ).apply {
                minimumHeight = ui.px(48); minimumWidth = ui.px(56); setPadding(ui.px(if (short) 10 else 13), 0, ui.px(if (short) 10 else 13), 0)
                background = ui.shape(if (on) R.color.ks_nav_on else R.color.ks_nav_bg, radius = 11)
                isClickable = true; isFocusable = true; contentDescription = "Buka ${section.label}"
                setOnClickListener { controller.section(section.value) }
            }
            if (short) column.addView(item, ui.lp(-2, ui.px(48), start = if (index == 0) 0 else 4))
            else column.addView(item, ui.lp(-1, ui.px(52), top = if (index == 0) 0 else 5))
        }
        return column.apply { background = ui.shape(R.color.ks_nav_bg, R.color.ks_panel_line, 15); setPadding(ui.px(if (short) 4 else 8), ui.px(if (short) 4 else 8), ui.px(if (short) 4 else 8), ui.px(if (short) 4 else 8)); layoutParams = FrameLayout.LayoutParams(if (short) -2 else -1, -2) }
    }

    private fun content(state: SettingsState): View {
        if (!state.loaded) return panel("Memuat setting…", ui.text("Mengambil data operasional dari server.", 12, R.color.muted))
        if (state.error.isNotEmpty()) return panel("Pengaturan tidak dapat dimuat", ui.column(
            ui.text(state.error, 12, R.color.error),
            ui.button("Coba lagi", 12, R.color.paper, R.color.leaf, radius = 11, padH = 17, padV = 10) { controller.load() }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 16) },
        ))
        return when (state.section) {
            SettingsSection.USERS -> users(state)
            SettingsSection.CATEGORIES -> masters(state, SettingsSection.CATEGORIES, "Kategori menu", "kategori", state.categories, "Kategori mengelompokkan menu di kasir.")
            SettingsSection.WORK_GROUPS -> masters(state, SettingsSection.WORK_GROUPS, "Grup kerja", "grup", state.workGroups, "Grup menentukan pembagian tiket produksi.")
            SettingsSection.ROUNDING -> rounding(state)
            SettingsSection.TABLE_QR -> tableQr()
            SettingsSection.QRIS -> qris()
            SettingsSection.RECEIPT -> receipt()
            SettingsSection.PRINTER -> printer()
            SettingsSection.SYNC -> sync(state)
        }
    }

    private fun panel(title: String, body: View, subtitle: String = ""): View = ui.column(
        ui.text(title, 20, R.color.ink, 900),
        *listOfNotNull(subtitle.takeIf(String::isNotEmpty)?.let { ui.text(it, 11, R.color.muted).also { view -> view.layoutParams = ui.lp(-2, -2, top = 4) } }, body.also { it.layoutParams = ui.lp(-1, -2, top = 17) }).toTypedArray(),
    ).apply { background = ui.shape(R.color.paper, R.color.ks_panel_line, 17); setPadding(ui.px(21), ui.px(20), ui.px(21), ui.px(21)); minimumHeight = ui.px(286) }

    /** [danger]: red text and border for actions that cut access (Nonaktifkan). Every button is at least 48dp tall and wide. */
    private fun outline(label: String, desc: String = label, danger: Boolean = false, onClick: () -> Unit) =
        ui.button(label, 12, if (danger) R.color.pos_red_text else R.color.pos_outline_text, if (danger) R.color.pos_red_bg else R.color.paper, if (danger) R.color.pos_red_text else R.color.ks_btn_line, radius = 11, padH = 14, padV = 10) { onClick() }
            .also { it.contentDescription = desc; it.minimumHeight = ui.px(48); it.minWidth = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }

    /** Gear button that opens a popover of secondary actions: (label, danger, run). Keeps the card to its primary buttons. */
    private fun moreMenu(desc: String, items: List<Triple<String, Boolean, () -> Unit>>): View {
        val btn = FrameLayout(activity).apply {
            contentDescription = desc; isClickable = true; isFocusable = true
            background = ui.shape(R.color.paper, R.color.ks_btn_line, 11)
            addView(ui.icon(R.drawable.ic_settings, R.color.pos_outline_text, 18), FrameLayout.LayoutParams(ui.px(18), ui.px(18), Gravity.CENTER))
        }
        btn.setOnClickListener { anchor ->
            val pop = PopupWindow(activity).apply { isOutsideTouchable = true; isFocusable = true; setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT)); elevation = ui.px(10).toFloat() }
            val box = ui.column().apply { background = ui.shape(R.color.paper, R.color.pos_pop_line, 14); setPadding(ui.px(10), ui.px(6), ui.px(10), ui.px(10)) }
            items.forEach { (label, danger, run) ->
                box.addView(outline(label, "$label, $desc", danger = danger) { pop.dismiss(); run() }.also { it.layoutParams = ui.lp(-1, ui.px(48), top = 4) })
            }
            pop.contentView = box; pop.width = ui.px(200); pop.height = -2
            pop.showAsDropDown(anchor, 0, ui.px(4), Gravity.END)
        }
        return btn
    }

    private fun solid(label: String, danger: Boolean = false, onClick: () -> Unit) =
        ui.button(label, 12, R.color.paper, if (danger) R.color.error else R.color.leaf, radius = 11, padH = 16, padV = 10) { onClick() }
            .also { it.minimumHeight = ui.px(48); it.minWidth = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }

    private fun pill(label: String, on: Boolean) = ui.text(label, 11, if (on) R.color.ks_badge_text else R.color.attention, 800).apply {
        background = ui.shape(if (on) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 8); setPadding(ui.px(8), ui.px(4), ui.px(8), ui.px(4))
    }

    /** [perRow] > 0 wraps the actions into rows of equal-width buttons (narrow grid cards). */
    private fun listRow(title: String, sub: String, badge: View, actions: List<View>, content: View? = null, perRow: Int = 0, more: View? = null, badgeUnder: Boolean = false): View = ui.column(
        ui.row(
            ui.column(ui.text(title, 13, R.color.ink, 800), if (badgeUnder) badge.also { it.layoutParams = ui.lp(-2, -2, top = 4) } else ui.text(sub, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            *(if (badgeUnder) emptyList() else listOf(badge.also { it.layoutParams = ui.lp(-2, -2, start = 8) })).toTypedArray(),
            *listOfNotNull(more?.also { it.layoutParams = ui.lp(ui.px(48), ui.px(48), start = 4) }).toTypedArray(),
        ),
        *listOfNotNull(content?.also { it.layoutParams = ui.lp(-1, -2, top = 8) }).toTypedArray(),
        *(if (perRow <= 0) listOf(ui.row(ui.spacer(), *actions.toTypedArray()).also { it.layoutParams = ui.lp(-1, -2, top = 8) })
        else actions.chunked(perRow).map { group ->
            ui.row().apply {
                weightSum = perRow.toFloat()
                for (i in 0 until perRow) addView(group.getOrNull(i)?.also { it.layoutParams = ui.lp(0, ui.px(48), weight = 1f, start = if (i == 0) 0 else 8) } ?: View(activity), ui.lp(0, ui.px(48), weight = 1f, start = if (i == 0) 0 else 8))
            }.also { it.layoutParams = ui.lp(-1, -2, top = 8) }
        }).toTypedArray(),
    ).apply { background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(13), ui.px(12), ui.px(13), ui.px(10)) }

    private fun list(rows: List<View>, empty: String): View {
        val body = ui.column()
        if (rows.isEmpty()) body.addView(ui.text(empty, 12, R.color.muted))
        rows.forEachIndexed { i, row -> body.addView(row, ui.lp(-1, -2, top = if (i == 0) 0 else 8)) }
        return body
    }

    /** Equal-width columns, rows top-aligned; same pattern as the Menu grid. */
    private fun cardGrid(cards: List<View>, empty: String, cols: Int): View {
        if (cards.isEmpty()) return list(cards, empty)
        val grid = ui.column()
        cards.chunked(cols).forEachIndexed { r, group ->
            val row = ui.row(gravity = Gravity.TOP).apply { weightSum = cols.toFloat(); isBaselineAligned = false }
            for (c in 0 until cols) row.addView(group.getOrNull(c) ?: View(activity), ui.lp(0, -2, weight = 1f).apply { if (c > 0) marginStart = ui.px(12) })
            grid.addView(row, ui.lp(-1, -2, top = if (r == 0) 0 else 12))
        }
        return grid
    }

    private fun withAdd(body: View, label: String, show: Boolean, extra: View? = null, onAdd: () -> Unit): View =
        if (!show) body else ui.column(ui.row(ui.spacer(), *listOfNotNull(extra).toTypedArray(), solid(label, onClick = onAdd)).also { it.layoutParams = ui.lp(-1, -2) }, body.also { it.layoutParams = ui.lp(-1, -2, top = 12) })

    private fun users(state: SettingsState): View {
        val rows = state.users.map { u ->
            val role = if (u.role == StaffRole.ADMIN) "Admin" else "Kasir"
            listRow(u.name, "@${u.username} · $role", pill(if (u.active) "Aktif" else "Nonaktif", u.active), listOf(
                outline("Ubah", "Ubah ${u.name}") { userForm(state, u) },
                outline("Kata sandi", "Atur ulang kata sandi ${u.name}") { passwordForm(u) },
                outline(if (u.active) "Nonaktifkan" else "Aktifkan", (if (u.active) "Nonaktifkan " else "Aktifkan ") + u.name, danger = u.active) {
                    if (u.active) confirm("Nonaktifkan ${u.name}?", "User tidak bisa masuk lagi dan sesi aktifnya dicabut.", "Nonaktifkan") { controller.setUserActive(u, false) } else controller.setUserActive(u, true)
                },
            ))
        }
        return panel("User", withAdd(list(rows, "Belum ada user."), "Tambah user", true) { userForm(state, null) }, "Akun petugas yang dapat masuk ke kasir")
    }

    private fun masters(state: SettingsState, section: SettingsSection, title: String, label: String, items: List<MasterRow>, subtitle: String): View {
        val rows = items.map { r ->
            listRow(r.name, if (r.active) "Dipakai di menu" else "Disembunyikan dari kasir dan pelanggan", pill(if (r.active) "Aktif" else "Nonaktif", r.active), listOf(
                outline("Ubah", "Ubah ${r.name}") { masterForm(section, label, r) },
            ) + (if (section == SettingsSection.WORK_GROUPS) listOf(outline("Tiket", "Template tiket ${r.name}") { ticketForm(state, r) }) else emptyList()) + listOf(
                outline(if (r.active) "Nonaktifkan" else "Aktifkan", (if (r.active) "Nonaktifkan " else "Aktifkan ") + r.name, danger = r.active) {
                    if (r.active) confirm("Nonaktifkan ${r.name}?", "Menu yang memakainya tetap tersimpan; ${label} ini tidak ditawarkan lagi.", "Nonaktifkan") { controller.setMasterActive(section, r, false) } else controller.setMasterActive(section, r, true)
                },
            ))
        }
        return panel(title, withAdd(list(rows, "Belum ada data."), "Tambah $label", true) { masterForm(section, label, null) }, subtitle)
    }

    private fun rounding(state: SettingsState): View {
        val value = state.settings!!
        val mode = when (value.roundingMode.lowercase()) { "none" -> "Tanpa pembulatan"; "up" -> "Ke atas"; "down" -> "Ke bawah"; "nearest" -> "Terdekat"; else -> value.roundingMode }
        val body = ui.column(
            rowValue("Cara pembulatan", mode),
            rowValue("Kelipatan", ui.rupiah(value.roundingMultipleRp)).also { it.layoutParams = ui.lp(-1, -2, top = 7) },
            rowValue("Biaya bungkus", ui.rupiah(value.takeawayFeeRp)).also { it.layoutParams = ui.lp(-1, -2, top = 7) },
            if (state.admin) ui.row(ui.spacer(), solid("Ubah aturan") { roundingForm(value.roundingMode, value.roundingMultipleRp, value.takeawayFeeRp) }).also { it.layoutParams = ui.lp(-1, -2, top = 14) }
            else ui.text("Diatur oleh admin. Berlaku pada transaksi berikutnya.", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
        )
        return panel("Pembulatan", body, "Berlaku pada transaksi berikutnya")
    }

    // ---------- popups

    private fun field(hint: String, desc: String, initial: String = "", password: Boolean = false, numeric: Boolean = false, enabled: Boolean = true) = EditText(activity).apply {
        this.hint = hint; contentDescription = desc; setText(initial); setSingleLine(); includeFontPadding = false; isEnabled = enabled
        textSize = ui.sp(16); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.muted))
        background = ui.shape(if (enabled) R.color.paper else R.color.ks_value_bg, R.color.ks_btn_line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        inputType = when { password -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD; numeric -> InputType.TYPE_CLASS_NUMBER; else -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS }
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        layoutParams = ui.lp(-1, ui.px(48), top = 6)
        addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) { if (controller.state.formError.isNotEmpty()) controller.clearFormError(); if (branding.state.formError.isNotEmpty()) branding.clearFormError() }
        })
    }

    private fun caption(text: String) = ui.text(text, 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) }

    /** Single-choice pills; [onPick] receives the id, styling updates in place. */
    private fun choices(options: List<Pair<String, String>>, initial: String, onPick: (String) -> Unit): View {
        val views = LinkedHashMap<String, TextView>()
        fun paint(selected: String) = views.forEach { (id, v) ->
            val on = id == selected
            v.setTextColor(ui.color(if (on) R.color.leaf else R.color.ink))
            v.background = ui.shape(if (on) R.color.cash_in_sel_bg else R.color.paper, if (on) R.color.leaf else R.color.ks_btn_line, 10)
        }
        val row = ui.row()
        options.forEachIndexed { i, (id, text) ->
            val v = ui.text(text, 12, R.color.ink, 800, Gravity.CENTER).apply { minimumHeight = ui.px(48); isClickable = true; setPadding(ui.px(6), 0, ui.px(6), 0); setOnClickListener { paint(id); onPick(id) } }
            views[id] = v; row.addView(v, ui.lp(0, ui.px(48), start = if (i == 0) 0 else 8, weight = 1f))
        }
        paint(initial)
        return row.also { it.layoutParams = ui.lp(-1, -2, top = 6) }
    }

    /** Popup with pinned footer: secondary left, main action right, error line above it. */
    private fun open(title: String, subtitle: String, body: List<View>, action: String, widthDp: Int = 520, brand: Boolean = false, onSave: () -> Unit) {
        dismiss()
        brandingForm = brand
        if (brand) { brandingDoneAtOpen = branding.state.done; branding.clearFormError() } else { doneAtOpen = controller.state.done; controller.clearFormError() }
        val error = ui.text("", 11, R.color.pos_red_text, 700).also { formError = it; it.visibility = View.GONE; it.layoutParams = ui.lp(-1, -2) }
        val save = solid(action) { onSave() }.also { primary = it }
        val footer = ui.column(
            error,
            ui.row(ui.spacer(), outline("Batal") { dismiss() }, save).also { it.layoutParams = ui.lp(-1, -2, top = 4) },
        ).apply { setPadding(ui.px(22), ui.px(8), ui.px(22), ui.px(10)) }
        val content = ui.column(
            ui.modalHeader(ui.text(title, 22, R.color.ink, 900, lh = 1.2f)) { dismiss() },
            *listOfNotNull(subtitle.takeIf(String::isNotEmpty)?.let { ui.text(it, 12, R.color.muted).also { v -> v.layoutParams = ui.lp(-2, -2, top = 2) } }).toTypedArray(),
            *body.toTypedArray(),
        ).apply { setPadding(ui.px(22), ui.px(18), ui.px(22), ui.px(8)) }
        dialog = ui.dialog(content, widthDp, pinned = footer).also {
            it.setOnDismissListener { d -> if (d === dialog) { dialog = null; formError = null; primary = null; brandingForm = false } }
            it.show()
        }
    }

    private fun userForm(state: SettingsState, user: ManagedUser?) {
        val name = field("Contoh: Dinda", "Nama lengkap", user?.name.orEmpty())
        val login = field("Contoh: dinda", "Username", user?.username.orEmpty(), enabled = user == null).also { it.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS }
        val password = field("Minimal 8 karakter", "Kata sandi awal", password = true)
        var role = user?.role ?: StaffRole.KASIR
        val body = mutableListOf<View>(caption("Nama lengkap"), name, caption("Username"), login)
        body += caption("Peran"); body += choices(listOf("KASIR" to "Kasir", "ADMIN" to "Admin"), role.name) { role = StaffRole.valueOf(it) }
        if (user == null) { body += caption("Kata sandi awal"); body += password }
        open(if (user == null) "Tambah user" else "Ubah user", "Admin dapat mengelola semua user", body, "Simpan") {
            controller.saveUser(user?.id, login.text.toString(), name.text.toString(), role, password.text.toString())
        }
    }

    private fun passwordForm(user: ManagedUser) {
        val a = field("Minimal 8 karakter", "Kata sandi baru", password = true)
        val b = field("Ulangi kata sandi", "Ulangi kata sandi", password = true)
        open("Atur ulang kata sandi", user.name, listOf(caption("Kata sandi baru"), a, caption("Ulangi kata sandi"), b), "Atur ulang") {
            controller.resetPassword(user, a.text.toString(), b.text.toString())
        }
    }

    private fun masterForm(section: SettingsSection, label: String, row: MasterRow?) {
        val name = field(if (label == "kategori") "Contoh: Dessert" else "Contoh: Bakery", "Nama $label", row?.name.orEmpty())
        open(if (row == null) "Tambah $label" else "Ubah $label", "", listOf(caption("Nama $label"), name), "Simpan") {
            controller.saveMaster(section, row, name.text.toString())
        }
    }

    private fun ticketForm(state: SettingsState, row: MasterRow) {
        val saved = state.ticketTemplates[row.id]
        val title = field("Judul di tiket", "Judul tiket", saved?.title ?: row.name)
        val footer = field("Contoh: Terima kasih", "Footer tiket", saved?.footer.orEmpty())
        val preview = ui.text("", 11, R.color.ink, 600).apply { typeface = android.graphics.Typeface.MONOSPACE; background = ui.shape(R.color.ks_value_bg, radius = 10); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); layoutParams = ui.lp(-1, -2, top = 6) }
        fun repaint() {
            val t = TicketRules.clean(title.text.toString()); val f = TicketRules.clean(footer.text.toString())
            preview.text = com.thekujie.pos.domain.TicketBuilder.previewKitchen(row.id, com.thekujie.pos.domain.TicketTemplate(row.id, t, f, saved?.revision ?: 0)).joinToString("\n")
        }
        val watcher = object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) { repaint() }
            override fun afterTextChanged(s: android.text.Editable?) {}
        }
        title.addTextChangedListener(watcher); footer.addTextChangedListener(watcher); repaint()
        open("Tiket ${row.name}", "Judul maks ${TicketRules.TITLE_MAX}, footer maks ${TicketRules.FOOTER_MAX} karakter", listOf(caption("Judul"), title, caption("Footer (opsional)"), footer, caption("Pratinjau"), preview), "Simpan") {
            controller.saveTicket(row.id, title.text.toString(), footer.text.toString())
        }
    }

    private fun roundingForm(mode: String, multiple: Long, fee: Long) {
        var picked = if (mode in setOf("none", "up", "down")) mode else "none"
        val step = field("Contoh: 500", "Kelipatan pembulatan", if (multiple > 0) multiple.toString() else "", numeric = true)
        val takeaway = field("Contoh: 2000", "Biaya bungkus", fee.toString(), numeric = true)
        val stepLabel = caption("Kelipatan (Rp)")
        fun sync() { val on = picked != "none"; step.isEnabled = on; step.alpha = if (on) 1f else .5f; stepLabel.alpha = step.alpha }
        sync()
        val modes = choices(listOf("none" to "Tanpa", "up" to "Ke atas", "down" to "Ke bawah"), picked) { picked = it; sync() }
        open("Ubah pembulatan", "Berlaku pada transaksi berikutnya", listOf(caption("Aturan"), modes, stepLabel, step, caption("Biaya bungkus (Rp)"), takeaway), "Simpan") {
            controller.saveRounding(picked, step.text.toString().toLongOrNull() ?: 0, takeaway.text.toString().toLongOrNull() ?: -1)
        }
    }

    private fun confirm(title: String, text: String, action: String, onYes: () -> Unit) {
        dismiss()
        val footer = ui.row(ui.spacer(), outline("Batal") { dismiss() }, solid(action, danger = true) { dismiss(); onYes() }, gravity = Gravity.END or Gravity.CENTER_VERTICAL)
            .apply { setPadding(ui.px(22), ui.px(12), ui.px(22), ui.px(14)) }
        val content = ui.column(ui.modalHeader(ui.text(title, 20, R.color.ink, 900, lh = 1.2f)) { dismiss() }, ui.text(text, 12, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 4) })
            .apply { setPadding(ui.px(22), ui.px(18), ui.px(22), ui.px(8)) }
        dialog = ui.dialog(content, 420, pinned = footer).also { it.setOnDismissListener { d -> if (d === dialog) dialog = null }; it.show() }
    }

    /** Redraw the Printer section when permission, Bluetooth, pairing or the last job changed. */
    fun refreshPrinter() { if (built && controller.state.section == SettingsSection.PRINTER) render(controller.state) }

    private fun printer(): View {
        val p = printer.snapshot()
        val ready = p.status == PrinterStatus.READY
        val busy = printer.busy()
        val col = ui.column(status(if (ready) p.name else when (p.status) {
            PrinterStatus.NO_PERMISSION -> "Izin Bluetooth diperlukan"
            PrinterStatus.BLUETOOTH_OFF -> "Bluetooth mati"
            PrinterStatus.NO_BLUETOOTH -> "Bluetooth tidak tersedia"
            else -> "Printer belum dipasangkan"
        }, p.message, ready))
        if (ready) col.addView(rowValue("Alamat", p.address), ui.lp(-1, -2, top = 12))
        val last = printer.lastOutcome()
        if (last.isNotBlank() && last != p.message && last != PrintStatus.blocked(p)?.text) col.addView(ui.text(last, 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        when (p.status) {
            PrinterStatus.READY -> col.addView(ui.button(if (busy) "Mencetak…" else "Cetak tes", 12, R.color.paper, R.color.leaf, radius = 11, padH = 18, padV = 10) { if (!printer.busy()) printer.testPrint() }
                .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 17); it.isEnabled = !busy; it.alpha = if (busy) .6f else 1f })
            PrinterStatus.NO_PERMISSION -> col.addView(ui.button("Izinkan Bluetooth", 12, R.color.paper, R.color.leaf, radius = 11, padH = 18, padV = 10) { printer.requestPermission() }
                .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 17) })
            PrinterStatus.NOT_PAIRED, PrinterStatus.BLUETOOTH_OFF -> col.addView(ui.button("Buka pengaturan Bluetooth", 12, R.color.paper, R.color.leaf, radius = 11, padH = 18, padV = 10) { printer.openBluetoothSettings() }
                .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 17) })
            PrinterStatus.NO_BLUETOOTH -> Unit
        }
        col.addView(ui.button("Periksa ulang", 12, R.color.pos_outline_text, R.color.paper, R.color.ks_btn_line, radius = 11, padH = 18, padV = 10) { refreshPrinter() }
            .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 10) })
        for (i in 0 until col.childCount) (col.getChildAt(i) as? TextView)?.takeIf { it.isClickable }?.apply { minimumHeight = ui.px(48); minimumWidth = ui.px(48) }
        return panel("Printer", col, "Status perangkat cetak")
    }

    /** Raw outbox type names ("work.record_delivery") are for developers; show a cashier word instead. */
    private fun friendlyRef(ref: String) = when (ref) {
        "work.record_delivery" -> "Pesanan diantar"; "work.make_item" -> "Item selesai dibuat"; "work.finish_group" -> "Group selesai dibuat"
        else -> if (ref.contains('.') && !ref.contains(' ')) "Perubahan data" else ref
    }

    private fun sync(state: SettingsState): View {
        val waiting = state.jobs.count { it.status == SyncJobStatus.WAITING }
        val done = state.jobs.count { it.status == SyncJobStatus.DONE }
        val conflict = state.jobs.count { it.status == SyncJobStatus.CONFLICT }
        val device = ui.row(
            ui.icon(if (state.online) R.drawable.ic_cloud_check else R.drawable.ic_cloud_off, R.color.leaf, 22).apply { background = ui.shape(R.color.ks_icon_bg, radius = 15); setPadding(ui.px(11), ui.px(11), ui.px(11), ui.px(11)); layoutParams = ui.lp(ui.px(47), ui.px(47)) },
            ui.column(
                ui.text(if (state.online) "Terhubung" else "Sedang offline", 13, R.color.ink, 800),
                ui.text(if (state.online) "Data siap dikirim" else "Transaksi tunai tetap dapat dicatat", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) },
            ).also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) },
        )
        fun stat(n: Int, label: String, start: Int) = ui.row(ui.text("$n", 22, R.color.ink, 900), ui.text(label, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, start = 8) }, gravity = Gravity.CENTER_VERTICAL)
            .apply { background = ui.shape(R.color.ks_value_bg, radius = 14); setPadding(ui.px(12), ui.px(6), ui.px(12), ui.px(6)); minimumHeight = ui.px(48); contentDescription = "$n $label"; layoutParams = ui.lp(0, -2, start = start, weight = 1f) }
        val stats = ui.row(stat(waiting, "Menunggu", 0), stat(done, "Berhasil", 8), stat(conflict, "Perlu admin", 8))
        val sendBtn = ui.button(if (state.syncing) "Menyinkronkan…" else "Sinkronkan", 12, R.color.paper, R.color.leaf, radius = 11, padH = 18, padV = 10) { if (!state.syncing) controller.syncNow() }
            .also { it.layoutParams = ui.lp(-2, ui.px(48), start = 8); it.isEnabled = !state.syncing; it.alpha = if (state.syncing) .6f else 1f }
        // Status and both actions share one row: the job list below gets the height.
        val head = ui.row(device.also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, outline("Catatan kertas") { paperForm() }, sendBtn, gravity = Gravity.CENTER_VERTICAL)
        val list = if (state.jobs.isEmpty()) ui.emptyState(R.drawable.ic_cloud_check, "Semua data tersinkron", "Tidak ada transaksi yang menunggu pengiriman.", ui.px(120))
        else ui.column(*state.jobs.map { j ->
            ui.row(
                ui.column(ui.text(friendlyRef(j.ref), 12, R.color.ink, 800), ui.text("${j.reason} · ${ui.rupiah(j.amountRp)}", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                pill(j.status.label, j.status == SyncJobStatus.DONE),
            ).apply { setPadding(0, ui.px(13), 0, ui.px(13)); minimumHeight = ui.px(48) }
        }.toTypedArray())
        return panel("Sinkronisasi", ui.column(
            head.also { it.layoutParams = ui.lp(-1, -2) },
            alertRow().also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            stats.also { it.layoutParams = ui.lp(-1, -2, top = 10) },
            list.also { it.layoutParams = ui.lp(-1, -2, top = 8) },
        ))
    }

    fun refreshAlerts() { if (built && controller.state.section == SettingsSection.SYNC) render(controller.state) }

    /** FR121: on/off for local order alerts plus the honest limit (no push while the app is closed). */
    private fun alertRow(): View {
        val prefs = com.thekujie.pos.alerts.AlertPrefs(activity)
        val denied = !com.thekujie.pos.alerts.OrderWatch.permissionGranted(activity)
        val note = when {
            !prefs.enabled -> "Notifikasi pesanan masuk mati."
            denied -> "Izin notifikasi ditolak. Aktifkan di pengaturan Android agar pesanan meja berbunyi."
            else -> "Pesanan meja dan klaim bayar baru berbunyi di perangkat ini."
        } + " Tidak ada push saat aplikasi mati: buka aplikasi agar pemantauan berjalan."
        val toggle = outline(if (prefs.enabled) "Matikan" else "Nyalakan", if (prefs.enabled) "Matikan notifikasi pesanan masuk" else "Nyalakan notifikasi pesanan masuk") {
            prefs.enabled = !prefs.enabled
            if (prefs.enabled) { prefs.asked = false; com.thekujie.pos.alerts.OrderWatch.start(activity) } else com.thekujie.pos.alerts.OrderWatch.stop(activity)
            render(controller.state)
        }
        return ui.row(
            ui.column(ui.text("Notifikasi pesanan masuk", 13, R.color.ink, 800), ui.text(note, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            toggle,
        ).apply { background = ui.shape(R.color.ks_value_bg, radius = 14); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)) }
    }

    /** Mockup `paper`: FR97 note with a unique paper number; kept for matching, never a valid sale by itself. */
    private fun paperForm() {
        val code = field("KERTAS-01", "Nomor unik kertas").also { it.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS }
        val time = field("JJ:MM", "Waktu kejadian", java.time.LocalTime.now().format(java.time.format.DateTimeFormatter.ofPattern("HH:mm"))).also { it.inputType = InputType.TYPE_CLASS_DATETIME or InputType.TYPE_DATETIME_VARIATION_TIME }
        val amount = field("0", "Nominal", numeric = true)
        val note = field("Cocokkan agar tidak mengulang pesanan online", "Rincian item dan nomor pesanan asli").also {
            it.setSingleLine(false); it.minLines = 1; it.minimumHeight = ui.px(48); it.gravity = Gravity.TOP; it.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            it.layoutParams = ui.lp(-1, -2, top = 6)
        }
        var method = "Tunai"
        fun cell(label: String, view: View, start: Int) = ui.column(caption(label).also { it.layoutParams = ui.lp(-1, -2, top = 8) }, view).also { it.layoutParams = ui.lp(0, -2, start = start, weight = 1f) }
        val methods = choices(listOf("Tunai" to "Tunai", "QRIS belum sah" to "QRIS belum sah"), method) { method = it }.also { it.layoutParams = ui.lp(-1, -2, top = 6) }
        // Two columns keep every field on screen at once; short phones use three plus a note beside the method, so nothing needs a scroll.
        val rows = if (short) {
            note.layoutParams = ui.lp(-1, ui.px(48), top = 6)
            listOf(
                ui.row(cell("Nomor unik kertas", code, 0), cell("Waktu kejadian", time, 8), cell("Nominal (Rp)", amount, 8), gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2) },
                ui.row(cell("Metode", methods, 0), cell("Rincian item & nomor pesanan asli", note, 8), gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2) },
            )
        } else listOf(
            ui.row(cell("Nomor unik kertas", code, 0), cell("Waktu kejadian", time, 12), gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2) },
            ui.row(cell("Nominal (Rp)", amount, 0), cell("Metode", methods, 12), gravity = Gravity.TOP).also { it.layoutParams = ui.lp(-1, -2) },
            caption("Rincian item & nomor pesanan asli").also { it.layoutParams = ui.lp(-1, -2, top = 8) }, note,
        )
        open("Catatan transaksi kertas", "", rows, "Simpan untuk pencocokan", 620) { controller.savePaper(code.text.toString(), amount.text.toString(), method, time.text.toString(), note.text.toString()) }
    }

    private fun rowValue(label: String, value: String): View = ui.row(
        ui.text(label, 11, R.color.muted, 600).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
        ui.text(value, 12, R.color.ink, 800, Gravity.END),
    ).apply { background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(13), ui.px(12), ui.px(13), ui.px(12)); minimumHeight = ui.px(48) }

    private fun status(title: String, description: String, good: Boolean) = ui.row(
        ui.icon(if (good) R.drawable.ic_check_circle else R.drawable.ic_alert, if (good) R.color.success else R.color.attention, 21),
        ui.column(ui.text(title, 13, R.color.ink, 800), ui.text(description, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) },
    ).apply { background = ui.shape(if (good) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 13); setPadding(ui.px(15), ui.px(14), ui.px(15), ui.px(14)) }

    // ---------- M8: QR meja, QRIS, template struk

    fun renderBranding(state: com.thekujie.pos.application.BrandingState) {
        if (!built) return
        if (state.message.isNotEmpty()) { PosToast.show(activity, state.message); branding.clearMessage() }
        if (brandingForm) {
            if (dialog != null && state.done != brandingDoneAtOpen) dismiss()
            formError?.apply { text = state.formError; visibility = if (state.formError.isEmpty()) View.GONE else View.VISIBLE }
            primary?.apply { val busy = state.saving || state.uploading; isEnabled = !busy; alpha = if (busy) .6f else 1f }
        }
        qrisPhotoLabel?.text = state.uploadingLabel()
        if (controller.state.section in setOf(SettingsSection.TABLE_QR, SettingsSection.QRIS, SettingsSection.RECEIPT)) render(controller.state)
    }

    private fun com.thekujie.pos.application.BrandingState.uploadingLabel() = if (uploading) "Mengunggah…" else qrisPhoto?.let { "Dipilih: ${it.bytes.size / 1024} KB" } ?: "Belum ada gambar dipilih"

    private fun brandingGate(title: String, subtitle: String, body: (com.thekujie.pos.application.BrandingState) -> View): View {
        val b = branding.state
        if (!b.loaded) return panel(title, ui.text("Memuat…", 12, R.color.muted), subtitle)
        if (b.error.isNotEmpty() && b.tables.isEmpty() && b.qris == null && b.template == null) return panel(title, ui.column(
            ui.text(b.error, 12, R.color.error),
            ui.button("Coba lagi", 12, R.color.paper, R.color.leaf, radius = 11, padH = 17, padV = 10) { branding.load() }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 16) },
        ), subtitle)
        return panel(title, body(b), subtitle)
    }

    private fun tableQr(): View = brandingGate("QR meja", "Pelanggan memindai QR di meja untuk memesan") { b ->
        val rows = b.tables.map { t ->
            val matrix = t.qrUrl?.let { url -> qrCache.getOrPut(url) { runCatching { com.thekujie.pos.domain.QrCode.encode(url) }.getOrNull() } }
            val badge = ui.row(ui.icon(if (t.active) R.drawable.ic_check_circle else R.drawable.ic_eye_off, if (t.active) R.color.ks_badge_text else R.color.attention, 12),
                ui.text(if (t.active) "Aktif" else "Nonaktif", 11, if (t.active) R.color.ks_badge_text else R.color.attention, 800).also { it.layoutParams = ui.lp(-2, -2, start = 4) }
            ).apply { background = ui.shape(if (t.active) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 8); setPadding(ui.px(8), ui.px(4), ui.px(8), ui.px(4)) }
            val qr: View = if (matrix != null) QrView(activity, matrix).apply {
                contentDescription = "QR meja ${t.name}"; layoutParams = ui.lp(ui.px(132), ui.px(132))
            } else ui.text("QR belum ada, admin harus Buat ulang", 11, R.color.attention, 700).also { it.layoutParams = ui.lp(-1, -2) }
            val actions = mutableListOf<View>()
            val secondary = mutableListOf<Triple<String, Boolean, () -> Unit>>()
            if (b.admin) {
                if (matrix != null) actions += outline("Simpan QR", "Simpan QR meja ${t.name}") { saveQr(t.name, matrix) }
                if (matrix != null && t.qrUrl != null) actions += outline("Cetak", "Cetak QR meja ${t.name}") { printer.printTableQr(t.name, t.qrUrl) }
                secondary += Triple("Ubah nama", false) { tableForm(t) }
                secondary += Triple("Buat ulang QR", false) {
                    confirm("Buat ulang QR meja ${t.name}?", "QR lama tidak berlaku lagi. Cetak dan pasang QR baru di meja.", "Buat ulang") { branding.regenerateQr(t) }
                }
                secondary += Triple(if (t.active) "Nonaktifkan" else "Aktifkan", t.active) {
                    if (t.active) confirm("Nonaktifkan meja ${t.name}?", "Pelanggan tidak bisa memesan dari meja ini sampai diaktifkan lagi.", "Nonaktifkan") { branding.setTableActive(t, false) } else branding.setTableActive(t, true)
                }
            }
            listRow("Meja ${t.name}", "", badge, actions, ui.row(qr).apply { gravity = Gravity.CENTER }, perRow = 2, badgeUnder = true,
                more = if (secondary.isEmpty()) null else moreMenu("Aksi lain meja ${t.name}", secondary))
        }
        val sheet = b.tables.filter { it.active && it.qrUrl != null }.mapNotNull { t -> qrCache[t.qrUrl!!]?.let { t.name to it } }
        val exportAll = outline("Ekspor semua (PDF)", "Ekspor QR semua meja aktif ke PDF") { if (sheet.isEmpty()) PosToast.show(activity, "Belum ada meja aktif dengan QR.") else saveAllQr(sheet) }
        withAdd(cardGrid(rows, "Belum ada meja.", TABLE_COLUMNS), "Tambah meja", b.admin, exportAll) { tableForm(null) }
    }

    /** Add ([table] null: server assigns id and QR) or rename a table. */
    private fun tableForm(table: com.thekujie.pos.domain.TableQr?) {
        val name = field("Contoh: A1", "Nama meja", table?.name.orEmpty())
        name.filters = arrayOf(android.text.InputFilter { src, st, en, dest, ds, de ->
            com.thekujie.pos.domain.TextRules.clip(src, st, en, com.thekujie.pos.domain.BrandingRules.TABLE_NAME_MAX - com.thekujie.pos.domain.TextRules.length(dest.subSequence(0, ds)) - com.thekujie.pos.domain.TextRules.length(dest.subSequence(de, dest.length))) })
        open(if (table == null) "Tambah meja" else "Ubah nama meja", if (table == null) "Meja baru langsung punya QR untuk dicetak" else table.name, listOf(caption("Nama meja (maks 40)"), name), "Simpan", brand = true) {
            if (table == null) branding.addTable(name.text.toString()) else branding.renameTable(table, name.text.toString())
        }
    }

    private fun qris(): View = brandingGate("QRIS", "Gambar QRIS aktif untuk pembayaran") { b ->
        val q = b.qris
        val col = ui.column()
        if (q == null || !q.configured) col.addView(status("QRIS belum diatur", if (b.admin) "Pilih gambar QRIS lalu isi nama merchant." else "Admin harus mengatur QRIS.", false))
        else {
            val image = android.widget.ImageView(activity).apply { scaleType = android.widget.ImageView.ScaleType.FIT_CENTER; contentDescription = "Gambar QRIS ${q.merchantName}"; layoutParams = ui.lp(ui.px(220), ui.px(220)) }
            q.imagePath?.let { ui.loadImage(it, image) }
            col.addView(ui.row(image).apply { gravity = Gravity.CENTER; background = ui.shape(R.color.paper, R.color.line, 12); setPadding(ui.px(10), ui.px(10), ui.px(10), ui.px(10)) }, ui.lp(-1, -2))
            col.addView(rowValue("Merchant", q.merchantName), ui.lp(-1, -2, top = 10))
            col.addView(rowValue("Revisi", q.revision.toString()), ui.lp(-1, -2, top = 8))
        }
        if (b.admin) col.addView(ui.row(ui.spacer(), solid(if (q?.configured == true) "Ganti QRIS" else "Atur QRIS") { qrisForm(q) }).also { it.layoutParams = ui.lp(-1, -2, top = 14) })
        col
    }

    private fun qrisForm(q: com.thekujie.pos.domain.QrisSetting?) {
        qrisPhoto = null
        val merchant = field("Nama merchant", "Nama merchant QRIS", q?.merchantName.orEmpty())
        val label = ui.text("Belum ada gambar dipilih", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 6) }
        qrisPhotoLabel = label
        val pick = outline("Pilih gambar", "Pilih gambar QRIS") { pickImage(PICK_QRIS) }
        open("Atur QRIS", "JPG, PNG, WebP · maksimal 2 MB", listOf(caption("Gambar QRIS"), ui.row(pick.also { it.layoutParams = ui.lp(-2, ui.px(48)) }, label.also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }), caption("Nama merchant"), merchant), "Unggah", brand = true) {
            branding.uploadQris(qrisPhoto, merchant.text.toString())
        }
    }

    private fun receipt(): View = brandingGate("Struk", "Isi struk yang dicetak ke pelanggan") { b ->
        val t = b.template ?: return@brandingGate ui.text("Template belum termuat.", 12, R.color.muted)
        val col = ui.column(previewBox(t))
        col.addView(rowValue("Lebar kertas", "${t.paperMm} mm · ${t.width} karakter"), ui.lp(-1, -2, top = 10))
        col.addView(rowValue("Revisi", t.revision.toString()), ui.lp(-1, -2, top = 8))
        if (b.admin) col.addView(ui.row(ui.spacer(), solid("Ubah template") { receiptForm(t) }).also { it.layoutParams = ui.lp(-1, -2, top = 14) })
        col
    }

    /** Same renderer as the printer: [TicketBuilder.previewReceipt]. */
    private fun previewBox(t: com.thekujie.pos.domain.ReceiptTemplate): TextView =
        ui.text(com.thekujie.pos.domain.TicketBuilder.previewReceipt(t).joinToString("\n"), 11, R.color.ink, 400, lh = 1.2f).apply {
            typeface = android.graphics.Typeface.MONOSPACE; contentDescription = "Pratinjau struk"
            background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(12), ui.px(12), ui.px(12), ui.px(12))
        }

    private fun receiptForm(t: com.thekujie.pos.domain.ReceiptTemplate) {
        val cafe = field("Contoh: The Kujie", "Nama kafe", t.cafeName)
        fun multi(hint: String, desc: String, initial: String, rows: Int) = field(hint, desc, initial).apply {
            setSingleLine(false); minLines = rows; maxLines = rows + 2; gravity = Gravity.TOP
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            layoutParams = ui.lp(-1, -2, top = 6)
        }
        val address = multi("Satu baris per alamat, maksimal 4", "Alamat", t.address, 3)
        val footer = multi("Contoh: Terima kasih", "Footer", t.footer, 2)
        var showTable = t.showTableOrName; var showQueue = t.showQueue; var showCashier = t.showCashier; var showLogo = t.showLogo; var paper = t.paperMm
        val preview = previewBox(t)
        fun draft() = t.copy(cafeName = com.thekujie.pos.domain.TextRules.trim(cafe.text.toString()), address = com.thekujie.pos.domain.BrandingRules.cleanAddress(address.text.toString()),
            footer = com.thekujie.pos.domain.TextRules.trim(footer.text.toString()), showTableOrName = showTable, showQueue = showQueue, showCashier = showCashier, showLogo = showLogo, paperMm = paper)
        fun refresh() { preview.text = com.thekujie.pos.domain.TicketBuilder.previewReceipt(draft()).joinToString("\n") }
        val watcher = object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) = refresh()
        }
        listOf(cafe, address, footer).forEach { it.addTextChangedListener(watcher) }
        fun toggle(label: String, on: Boolean, set: (Boolean) -> Unit): List<View> = listOf(caption(label), choices(listOf("1" to "Tampil", "0" to "Sembunyi"), if (on) "1" else "0") { set(it == "1"); refresh() })
        val logo = ui.text(if (t.logoMediaId.isNotEmpty()) "Logo tersimpan" else "Belum ada logo", 11, R.color.muted).also { logoLabel = it; it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) }
        val body = mutableListOf<View>(caption("Nama kafe (maks 40)"), cafe, caption("Alamat (maks 4 baris × 40)"), address, caption("Footer (maks 200)"), footer)
        body += toggle("Meja / nama pelanggan", showTable) { showTable = it }
        body += toggle("Nomor antrean", showQueue) { showQueue = it }
        body += toggle("Nama kasir", showCashier) { showCashier = it }
        body += toggle("Logo", showLogo) { showLogo = it }
        body += ui.row(outline("Pilih logo", "Pilih logo struk") { pickImage(PICK_LOGO) }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 6) },
            outline("Hapus logo", "Hapus logo struk") { showLogo = false; branding.removeLogo(); logoLabel?.text = "Logo dihapus, simpan untuk menerapkan"; refresh() }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 6, start = 8) }, logo)
        body += caption("Lebar kertas"); body += choices(listOf("58" to "58 mm (32)", "80" to "80 mm (48)"), paper.toString()) { paper = it.toInt(); refresh() }
        body += caption("Pratinjau"); body += preview.also { it.layoutParams = ui.lp(-1, -2, top = 6) }
        open("Ubah template struk", "Pratinjau memakai mesin cetak yang sama", body, "Simpan", 560, brand = true) { branding.saveTemplate(draft()) }
    }

    private fun pickImage(code: Int) = activity.startActivityForResult(
        android.content.Intent(android.content.Intent.ACTION_OPEN_DOCUMENT).setType("image/*").addCategory(android.content.Intent.CATEGORY_OPENABLE)
            .putExtra(android.content.Intent.EXTRA_MIME_TYPES, com.thekujie.pos.domain.MenuAdminRules.PHOTO_TYPES.toTypedArray()), code)

    /** Picker result: bytes are read on the network executor, capped so a huge file never fills memory. */
    fun onPicked(code: Int, uri: android.net.Uri?) {
        uri ?: return
        val max = if (code == PICK_LOGO) com.thekujie.pos.domain.BrandingRules.LOGO_MAX_BYTES else com.thekujie.pos.domain.BrandingRules.QRIS_MAX_BYTES
        com.thekujie.pos.data.PosServices.network.execute {
            val mime = activity.contentResolver.getType(uri).orEmpty()
            val bytes = runCatching { activity.contentResolver.openInputStream(uri)?.use { it.readCapped(max) } }.getOrNull() ?: ByteArray(0)
            val photo = com.thekujie.pos.domain.PickedPhoto(bytes, mime)
            activity.runOnUiThread {
                if (code == PICK_LOGO) { branding.pickLogo(photo); logoLabel?.text = "Mengunggah logo…" }
                else { qrisPhoto = photo; qrisPhotoLabel?.text = com.thekujie.pos.domain.BrandingRules.imageError(photo, max) ?: "Dipilih: ${bytes.size / 1024} KB" }
            }
        }
    }

    private var pendingQr: Pair<String, com.thekujie.pos.domain.QrCode.Matrix>? = null

    /** Storage Access Framework: no storage permission on any API level; the admin picks where the PNG goes. */
    private fun saveQr(name: String, matrix: com.thekujie.pos.domain.QrCode.Matrix) {
        pendingQr = name to matrix
        activity.startActivityForResult(android.content.Intent(android.content.Intent.ACTION_CREATE_DOCUMENT).setType("image/png").addCategory(android.content.Intent.CATEGORY_OPENABLE)
            .putExtra(android.content.Intent.EXTRA_TITLE, "qr-meja-" + name.replace(Regex("[^A-Za-z0-9_-]"), "_") + ".png"), SAVE_QR)
    }

    private var pendingSheet: List<Pair<String, com.thekujie.pos.domain.QrCode.Matrix>>? = null

    /** One A4 PDF with the QR of every active table, ready to print and cut. */
    private fun saveAllQr(tables: List<Pair<String, com.thekujie.pos.domain.QrCode.Matrix>>) {
        pendingSheet = tables
        activity.startActivityForResult(android.content.Intent(android.content.Intent.ACTION_CREATE_DOCUMENT).setType("application/pdf").addCategory(android.content.Intent.CATEGORY_OPENABLE)
            .putExtra(android.content.Intent.EXTRA_TITLE, "qr-semua-meja.pdf"), SAVE_QR_ALL)
    }

    fun onSaveSheetTarget(uri: android.net.Uri?) {
        val tables = pendingSheet ?: return
        pendingSheet = null
        uri ?: return
        com.thekujie.pos.data.PosServices.network.execute {
            val ok = runCatching { activity.contentResolver.openOutputStream(uri)!!.use { TableQrPdf.write(tables, it) } }.isSuccess
            activity.runOnUiThread { PosToast.show(activity, if (ok) "QR ${tables.size} meja disimpan sebagai PDF." else "Gagal menyimpan PDF.") }
        }
    }

    fun onSaveTarget(uri: android.net.Uri?) {
        val matrix = pendingQr?.second ?: return
        pendingQr = null
        uri ?: return
        com.thekujie.pos.data.PosServices.network.execute {
            val ok = runCatching {
                val scale = 12
                val side = matrix.side(scale)
                val bmp = android.graphics.Bitmap.createBitmap(matrix.pixels(scale), side, side, android.graphics.Bitmap.Config.ARGB_8888)
                activity.contentResolver.openOutputStream(uri)!!.use { bmp.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) }
            }.getOrDefault(false)
            activity.runOnUiThread { PosToast.show(activity, if (ok) "QR disimpan sebagai PNG." else "Gagal menyimpan QR.") }
        }
    }

    companion object { const val TABLE_COLUMNS = 3; const val PICK_QRIS = 4721; const val PICK_LOGO = 4722; const val SAVE_QR = 4723; const val SAVE_QR_ALL = 4724 }
}

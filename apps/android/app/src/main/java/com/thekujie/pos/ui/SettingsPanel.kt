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
import android.widget.ScrollView
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.PrintStatus
import com.thekujie.pos.application.SettingsController
import com.thekujie.pos.application.SettingsSection
import com.thekujie.pos.application.SettingsState
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.PrinterStatus
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.SyncJobStatus

/** What Setting > Printer needs from the shell: live printer status, a permission prompt, a test print, and the last job. */
class PrinterHooks(
    val snapshot: () -> com.thekujie.pos.domain.PrinterSnapshot,
    val requestPermission: () -> Unit,
    val testPrint: () -> Unit,
    val openBluetoothSettings: () -> Unit,
    val lastOutcome: () -> String,
    val busy: () -> Boolean,
)

/** Setting screen, following mockup `.ks-*`: section rail plus one focused operational panel. */
class SettingsPanel(
    private val activity: Activity,
    private val controller: SettingsController,
    private val host: FrameLayout,
    private val printer: PrinterHooks,
) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private var built = false
    private var lastMessage = ""
    private var dialog: Dialog? = null
    private var doneAtOpen = 0
    private var formError: TextView? = null
    private var primary: TextView? = null

    fun start() = controller.load()
    fun dismiss() { dialog?.dismiss(); dialog = null }

    fun render(state: SettingsState) {
        if (!built) build()
        if (state.message.isNotEmpty() && state.message != lastMessage) {
            PosToast.show(activity, state.message)
            controller.clearMessage()
        }
        lastMessage = state.message
        if (dialog != null && state.done != doneAtOpen) dismiss()
        formError?.apply { text = state.formError; visibility = if (state.formError.isEmpty()) View.GONE else View.VISIBLE }
        primary?.apply { isEnabled = !state.saving; alpha = if (state.saving) .6f else 1f }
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

    private fun header() = if (short) ui.row(ui.text("Setting", 22, R.color.ink, 900, lh = 1.2f)) else ui.row(
        ui.icon(R.drawable.ic_settings, R.color.leaf, 21).apply { background = ui.shape(R.color.ks_icon_bg, radius = 13); setPadding(ui.px(11), ui.px(11), ui.px(11), ui.px(11)); layoutParams = ui.lp(ui.px(43), ui.px(43)) },
        ui.column(ui.text("Setting", 24, R.color.ink, 900), ui.text("Atur operasional kasir dari satu tempat", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) },
    )

    private data class Section(val value: SettingsSection, val label: String, val icon: Int)
    private val sections = listOf(
        Section(SettingsSection.USERS, "User", R.drawable.ic_user_round_cog),
        Section(SettingsSection.CATEGORIES, "Kategori", R.drawable.ic_menu),
        Section(SettingsSection.WORK_GROUPS, "Group kerja", R.drawable.ic_cooking_pot),
        Section(SettingsSection.ROUNDING, "Pembulatan", R.drawable.ic_scale),
        Section(SettingsSection.PRINTER, "Printer", R.drawable.ic_printer),
        Section(SettingsSection.SYNC, "Sinkronisasi", R.drawable.ic_refresh_cw),
    )

    private fun sectionRail(state: SettingsState): View {
        val column = if (short) ui.row() else ui.column()
        sections.filter { it.value in state.sections }.forEachIndexed { index, section ->
            val on = state.section == section.value
            val item = ui.row(
                ui.icon(section.icon, if (on) R.color.leaf else R.color.ks_nav_text, 18),
                ui.text(section.label, 12, if (on) R.color.ink else R.color.ks_nav_text, if (on) 800 else 600).also { it.layoutParams = if (short) ui.lp(-2, -2, start = 8) else ui.lp(0, -2, start = 10, weight = 1f) },
            ).apply {
                minimumHeight = ui.px(48); setPadding(ui.px(if (short) 12 else 13), 0, ui.px(if (short) 14 else 13), 0)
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
        if (state.error.isNotEmpty()) return panel("Setting tidak dapat dimuat", ui.column(
            ui.text(state.error, 12, R.color.error),
            ui.button("Coba lagi", 12, R.color.paper, R.color.leaf, radius = 11, padH = 17, padV = 10) { controller.load() }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 16) },
        ))
        return when (state.section) {
            SettingsSection.USERS -> users(state)
            SettingsSection.CATEGORIES -> masters(state, SettingsSection.CATEGORIES, "Kategori menu", "kategori", state.categories, "Kategori mengelompokkan menu di kasir.")
            SettingsSection.WORK_GROUPS -> masters(state, SettingsSection.WORK_GROUPS, "Group kerja", "group", state.workGroups, "Group menentukan pembagian tiket produksi.")
            SettingsSection.ROUNDING -> rounding(state)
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
        ui.button(label, 12, if (danger) R.color.pos_red_text else R.color.pos_outline_text, if (danger) R.color.pos_red_bg else R.color.paper, if (danger) R.color.pos_red_text else R.color.pos_outline_line, radius = 11, padH = 14, padV = 10) { onClick() }
            .also { it.contentDescription = desc; it.minimumHeight = ui.px(48); it.minWidth = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }

    private fun solid(label: String, danger: Boolean = false, onClick: () -> Unit) =
        ui.button(label, 12, R.color.paper, if (danger) R.color.error else R.color.leaf, radius = 11, padH = 16, padV = 10) { onClick() }
            .also { it.minimumHeight = ui.px(48); it.minWidth = ui.px(48); it.layoutParams = ui.lp(-2, ui.px(48), start = 8) }

    private fun pill(label: String, on: Boolean) = ui.text(label, 10, if (on) R.color.leaf else R.color.attention, 800).apply {
        background = ui.shape(if (on) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 8); setPadding(ui.px(8), ui.px(4), ui.px(8), ui.px(4))
    }

    private fun listRow(title: String, sub: String, badge: View, actions: List<View>): View = ui.column(
        ui.row(
            ui.column(ui.text(title, 13, R.color.ink, 800), ui.text(sub, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 2) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            badge.also { it.layoutParams = ui.lp(-2, -2, start = 8) },
        ),
        ui.row(ui.spacer(), *actions.toTypedArray()).also { it.layoutParams = ui.lp(-1, -2, top = 8) },
    ).apply { background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(13), ui.px(12), ui.px(13), ui.px(10)) }

    private fun list(rows: List<View>, empty: String): View {
        val body = ui.column()
        if (rows.isEmpty()) body.addView(ui.text(empty, 12, R.color.muted))
        rows.forEachIndexed { i, row -> body.addView(row, ui.lp(-1, -2, top = if (i == 0) 0 else 8)) }
        return body
    }

    private fun withAdd(body: View, label: String, show: Boolean, onAdd: () -> Unit): View =
        if (!show) body else ui.column(ui.row(ui.spacer(), solid(label, onClick = onAdd)).also { it.layoutParams = ui.lp(-1, -2) }, body.also { it.layoutParams = ui.lp(-1, -2, top = 12) })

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
        textSize = ui.sp(16); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); setHintTextColor(ui.color(R.color.pos_hint))
        background = ui.shape(if (enabled) R.color.paper else R.color.ks_value_bg, R.color.line, 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10))
        inputType = when { password -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD; numeric -> InputType.TYPE_CLASS_NUMBER; else -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS }
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
        layoutParams = ui.lp(-1, ui.px(48), top = 6)
        addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) { if (controller.state.formError.isNotEmpty()) controller.clearFormError() }
        })
    }

    private fun caption(text: String) = ui.text(text, 11, R.color.ink, 800).also { it.layoutParams = ui.lp(-1, -2, top = 14) }

    /** Single-choice pills; [onPick] receives the id, styling updates in place. */
    private fun choices(options: List<Pair<String, String>>, initial: String, onPick: (String) -> Unit): View {
        val views = LinkedHashMap<String, TextView>()
        fun paint(selected: String) = views.forEach { (id, v) ->
            val on = id == selected
            v.setTextColor(ui.color(if (on) R.color.leaf else R.color.ink))
            v.background = ui.shape(if (on) R.color.cash_in_sel_bg else R.color.paper, if (on) R.color.cash_place_sel_line else R.color.cash_type_line, 10)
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
    private fun open(title: String, subtitle: String, body: List<View>, action: String, widthDp: Int = 520, onSave: () -> Unit) {
        dismiss()
        val state = controller.state
        doneAtOpen = state.done; controller.clearFormError()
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
            it.setOnDismissListener { d -> if (d === dialog) { dialog = null; formError = null; primary = null } }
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
        col.addView(ui.button("Periksa ulang", 12, R.color.pos_outline_text, R.color.paper, R.color.pos_outline_line, radius = 11, padH = 18, padV = 10) { refreshPrinter() }
            .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 10) })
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
                ui.column(ui.text(friendlyRef(j.ref), 12, R.color.ink, 800), ui.text("${j.reason} · ${ui.rupiah(j.amountRp)}", 10, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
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
        ui.text(label, 11, R.color.ks_label, 600).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
        ui.text(value, 12, R.color.ink, 800, Gravity.END),
    ).apply { background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(13), ui.px(12), ui.px(13), ui.px(12)); minimumHeight = ui.px(48) }

    private fun status(title: String, description: String, good: Boolean) = ui.row(
        ui.icon(if (good) R.drawable.ic_check_circle else R.drawable.ic_alert, if (good) R.color.success else R.color.attention, 21),
        ui.column(ui.text(title, 13, R.color.ink, 800), ui.text(description, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) },
    ).apply { background = ui.shape(if (good) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 13); setPadding(ui.px(15), ui.px(14), ui.px(15), ui.px(14)) }
}

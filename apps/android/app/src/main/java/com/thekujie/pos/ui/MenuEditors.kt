package com.thekujie.pos.ui

import android.app.Activity
import android.app.Dialog
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.CheckBox
import android.widget.EditText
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
    private var errorView: TextView? = null
    private var capture: () -> Unit = {}
    private var saveButton: View? = null

    fun dismiss() { dialog?.setOnCancelListener(null); dialog?.dismiss(); dialog = null; shown = "" }

    fun render(state: MenuState) {
        if (state.screen == MenuScreen.NONE) return dismiss()
        val key = "${state.screen}:${state.rev}"
        if (key == shown) { errorView?.text = state.formError; saveButton?.alpha = if (state.busy) 0.5f else 1f; return }
        shown = key; saveButton = null; errorView = null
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
        background = ui.shape(R.color.paper, R.color.line, 13, 1.5f); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)); minHeight = ui.px(48)
        inputType = if (number) InputType.TYPE_CLASS_NUMBER else InputType.TYPE_CLASS_TEXT
        filters = arrayOf(android.text.InputFilter.LengthFilter(max))
        imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI
    }

    private fun label(text: String, required: String? = null): View = ui.row(ui.text(text, 11, R.color.muted, 800),
        *(required?.let { arrayOf<View>(ui.text(it, 10, R.color.pos_amber_text, 800).apply { background = ui.shape(R.color.pos_amber_badge, radius = 6); setPadding(ui.px(6), ui.px(2), ui.px(6), ui.px(2)); layoutParams = ui.lp(-2, -2, start = 6) }) } ?: emptyArray()))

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

    private fun errorLine(text: String) = ui.text(text, 11, R.color.pos_red_text, 700).also { errorView = it; it.layoutParams = ui.lp(-1, -2) }

    private fun btn(label: String, primary: Boolean, icon: Int? = null, danger: Boolean = false, onClick: () -> Unit): View {
        val fg = if (primary || danger) R.color.paper else R.color.pos_outline_text
        val row = ui.row(gravity = Gravity.CENTER).apply {
            background = if (danger) ui.shape(R.color.pos_red_text, radius = 13) else if (primary) ui.shape(R.color.leaf, radius = 13) else ui.shape(R.color.paper, R.color.pos_outline_line, 13)
            setPadding(ui.px(14), ui.px(10), ui.px(14), ui.px(10)); minimumHeight = ui.px(48); isClickable = true; contentDescription = label; setOnClickListener { onClick() }
        }
        if (icon != null) row.addView(ui.icon(icon, fg, 17), ui.lp(ui.px(17), ui.px(17)))
        row.addView(ui.text(label, 12, fg, 800), ui.lp(-2, -2, start = if (icon != null) 6 else 0))
        if (primary) saveButton = row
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

    private fun menuEditor(state: MenuState): Dialog {
        var d = controller.menuDraft ?: MenuAdminRules.blankMenu("", 0)
        val tab = state.tab
        val name = field("Contoh: Nasi ayam sambal matah", d.name, "Nama menu")
        val (priceBox, price) = ui.moneyInput("Harga dasar")
        if (d.priceRp > 0) price.setText(d.priceRp.toString())
        price.textSize = ui.sp(20)
        val desc = field("Deskripsi singkat (opsional)", d.description, "Deskripsi menu", 500)
        val order = field("0", d.displayOrder.toString(), "Urutan tampil", 4, number = true)
        capture = {
            if (tab == "info") d = d.copy(name = name.text.toString(), priceRp = price.text.toString().filter(Char::isDigit).toLongOrNull() ?: 0, description = desc.text.toString(), displayOrder = order.text.toString().toIntOrNull() ?: 0)
            controller.menuDraft = d
        }
        val segment = ui.row(segmentButton("Informasi menu", tab == "info") { capture(); controller.tab("info") },
            segmentButton("Pilihan ${d.optionGroupIds.size}", tab == "choices") { capture(); controller.tab("choices") }).apply { background = ui.shape(R.color.menu_filter_bg, radius = 12) }
        val content = ui.column()
        if (tab == "info") {
            val photoRow = ui.row(ui.column(ui.text("Foto menu", 13, R.color.ink, 900), ui.text(if (d.mediaId.isEmpty()) "Gambar utama pada daftar menu" else "Foto terpilih · tersimpan saat Simpan menu", 11, R.color.muted)).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
                btn(if (d.mediaId.isEmpty() && d.imageUrl.isEmpty()) "Pilih foto" else "Ganti foto", false) { capture(); controller.gallery() }.also { it.layoutParams = ui.lp(-2, ui.px(48)) })
            val cats = state.catalog.categories.map { it.id to it.name }
            val works = state.workChoices.map { it.id to it.name }
            fun stack(vararg v: View) = ui.column(*v.onEachIndexed { i, view -> (view.layoutParams as? LinearLayout.LayoutParams ?: ui.lp(-1, -2)).also { lp -> lp.topMargin = ui.px(if (i % 2 == 0 && i > 0) 10 else if (i > 0) 6 else 0); view.layoutParams = lp } })
            // One row of four columns when wide: with the keyboard up the dialog body is ~84dp tall, so one row is the only way to show 3+ fields.
            val columns = listOf(stack(label("Nama menu", "Wajib"), name) to 1.5f, stack(label("Harga dasar"), priceBox) to 1.2f, stack(label("Urutan tampil"), order) to 0.8f, stack(label("Deskripsi"), desc) to 1.5f)
            price.minHeight = ui.px(44)
            val fields = if (wide()) ui.row(*columns.mapIndexed { i, (v, w) -> v.also { it.layoutParams = ui.lp(0, -2, start = if (i == 0) 0 else 8, weight = w) } }.toTypedArray(), gravity = Gravity.TOP)
                else ui.column(*columns.mapIndexed { i, (v, _) -> v.also { it.layoutParams = ui.lp(-1, -2, top = if (i == 0) 0 else 10) } }.toTypedArray())
            content.addView(plain(fields))
            content.addView(section("Pengelompokan", label("Kategori", "Pilih 1"), chipRow(cats, { setOf(d.categoryId) }, true) { d = d.copy(categoryId = it.first()) },
                label("Dikerjakan oleh", "Pilih 1"), chipRow(works, { setOf(d.workGroupId) }, true) { d = d.copy(workGroupId = it.first()) }), ui.lp(-1, -2, top = 10))
            content.addView(section("Foto", photoRow), ui.lp(-1, -2, top = 10))
        } else {
            content.addView(ui.row(ui.text("Pilih grup untuk menu ini", 12, R.color.ink, 800).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, btn("Kelola grup", false) { capture(); controller.library(true) }))
            if (state.catalog.groups.isEmpty()) content.addView(ui.text("Belum ada grup pilihan.", 11, R.color.muted), ui.lp(-1, -2, top = 10))
            state.catalog.groups.forEach { g ->
                val box = CheckBox(activity).apply { isChecked = g.id in d.optionGroupIds; text = g.name + " · " + (if (g.required) "Wajib" else "Opsional") + " · " + MenuAdminRules.ruleHint(g.min, g.max); textSize = ui.sp(12); typeface = ui.font(800); setTextColor(ui.color(R.color.ink)); minHeight = ui.px(48)
                    setOnCheckedChangeListener { _, on -> d = d.copy(optionGroupIds = if (on) d.optionGroupIds + g.id else d.optionGroupIds - g.id) } }
                content.addView(ui.column(box, chips(g)).apply { background = ui.shape(R.color.soft, radius = 14); setPadding(ui.px(12), ui.px(6), ui.px(12), ui.px(10)) }, ui.lp(-1, -2, top = 8))
            }
        }
        val status = if (!d.active) "Nonaktif" else "Tersedia"
        val preview = ui.row(ui.column(ui.text(d.categoryId.let { id -> state.catalog.categories.find { it.id == id }?.name } ?: "Pratinjau pelanggan", 10, R.color.menu_eyebrow, 800), ui.text(d.name.ifBlank { "Nama menu" }, 14, R.color.ink, 900),
            ui.text(ui.rupiah(d.priceRp), 14, R.color.menu_price, 700)).also { it.layoutParams = ui.lp(0, -2, weight = 1f) }, ui.text(status, 10, R.color.menu_pill_text, 800).apply { background = ui.shape(R.color.menu_pill_bg, radius = 8); setPadding(ui.px(8), ui.px(5), ui.px(8), ui.px(5)) })
            .apply { background = ui.shape(R.color.paper, R.color.line, 14); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)) }
        val col = body(title(if (d.isNew) "Buat menu baru" else d.name.ifBlank { "Ubah menu" }) { controller.closeEditor() }, segment.also { it.layoutParams = ui.lp(-1, -2, top = 2) }, content.also { it.layoutParams = ui.lp(-1, -2, top = 10) }, preview.also { it.layoutParams = ui.lp(-1, -2, top = 12) })
        val toggle = if (d.isNew) null else btn(if (d.active) "Nonaktifkan menu" else "Aktifkan menu", false, danger = d.active) { capture(); state.catalog.items.find { it.id == d.id }?.let(controller::askActive) }
        val save = btn("Simpan menu", true, R.drawable.ic_check) { capture(); controller.saveMenu(controller.menuDraft ?: d) }
        return ui.dialog(col, 700, pinned = footer(toggle, save, state.formError, state))
    }

    private fun segmentButton(text: String, on: Boolean, click: () -> Unit) = ui.tall(ui.text(text, 12, if (on) R.color.leaf else R.color.ink, 800, Gravity.CENTER).apply {
        if (on) background = ui.shape(R.color.paper, radius = 10); setPadding(ui.px(12), ui.px(8), ui.px(12), ui.px(8)); contentDescription = text; setOnClickListener { click() }
    }, 48, fillWidth = true).apply { layoutParams = ui.lp(0, -2, weight = 1f) }

    private fun chips(g: OptionGroup): View {
        val flow = FlowLayout(activity, ui.px(6))
        g.choices.forEach { o -> flow.addView(ui.row(ui.text(o.name, 10, R.color.menu_chip_text, 600), ui.text(if (o.priceRp > 0) "+" + ui.rupiah(o.priceRp) else "Gratis", 10, R.color.leaf, 800).also { it.layoutParams = ui.lp(-2, -2, start = 6) })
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
        val minMax = ui.row(
            ui.column(label("Minimal"), min).apply { layoutParams = ui.lp(0, -2, weight = 1f) },
            ui.column(label("Maksimal"), max).apply { layoutParams = ui.lp(0, -2, start = 10, weight = 1f) })
        val hint = ui.text("Opsional: minimal 0. Wajib: minimal 1. Maksimal ${MenuAdminRules.MAX_OPTIONS} pilihan.", 10, R.color.muted)
        val heads = ui.row(
            ui.text("Nama pilihan", 10, R.color.muted, 800).apply { layoutParams = ui.lp(0, -2, start = 26, weight = 1f) },
            ui.text("Tambahan harga", 10, R.color.muted, 800).apply { layoutParams = ui.lp(ui.px(120), -2, start = 8) })
        val add = btn("Tambah pilihan", false, R.drawable.ic_plus) { capture(); controller.addOption() }.apply { layoutParams = ui.lp(-2, ui.px(48), top = 8) }
        val identity = section("Identitas grup", label("Nama grup"), name)
        val rules = section("Aturan pilihan", required, minMax, hint)
        val choices = section("Pilihan & tambahan harga", heads, rows, add)
        if (wide()) col.addView(ui.row(ui.column(identity, rules.also { it.layoutParams = ui.lp(-1, -2, top = 10) }).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
            choices.also { it.layoutParams = ui.lp(0, -2, start = 12, weight = 1f) }, gravity = Gravity.TOP), ui.lp(-1, -2, top = 2))
        else { col.addView(identity, ui.lp(-1, -2, top = 2)); col.addView(rules, ui.lp(-1, -2, top = 10)); col.addView(choices, ui.lp(-1, -2, top = 10)) }
        if (uses > 1) col.addView(ui.text("Dipakai $uses menu. Salin untuk aturan berbeda.", 11, R.color.menu_amber_text, 700).apply { background = ui.shape(R.color.kq_amber_icon_bg, radius = 12); setPadding(ui.px(12), ui.px(10), ui.px(12), ui.px(10)) }, ui.lp(-1, -2, top = 10))
        val save = btn(if (uses > 1) "Simpan untuk $uses menu" else "Simpan grup", true) { capture(); controller.saveGroup(controller.groupDraft ?: g) }
        return ui.dialog(col, 700, pinned = footer(btn("Kembali", false) { controller.backToLibrary() }, save, state.formError, state))
    }

    // ---------- photo + confirm

    private fun gallery(state: MenuState): Dialog {
        capture = {}
        val upload = ui.column(ui.text("Unggah foto sendiri", 14, R.color.ink, 900), ui.text("JPG, PNG, WebP · maksimal 500 KB", 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).apply {
            background = ui.shape(R.color.soft, R.color.line, 14); setPadding(ui.px(16), ui.px(16), ui.px(16), ui.px(16)); minimumHeight = ui.px(48); isClickable = true; contentDescription = "Unggah foto sendiri"
            setOnClickListener { activity.startActivityForResult(android.content.Intent(android.content.Intent.ACTION_GET_CONTENT).setType("image/*").addCategory(android.content.Intent.CATEGORY_OPENABLE).putExtra(android.content.Intent.EXTRA_MIME_TYPES, MenuAdminRules.PHOTO_TYPES.toTypedArray()), PICK_PHOTO) }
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

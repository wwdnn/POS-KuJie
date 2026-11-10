package com.thekujie.pos.ui

import android.app.Activity
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.thekujie.pos.R
import com.thekujie.pos.application.SettingsController
import com.thekujie.pos.application.SettingsSection
import com.thekujie.pos.application.SettingsState
import com.thekujie.pos.domain.Staff
import com.thekujie.pos.domain.StaffRole

/** Setting screen, following mockup `.ks-*`: section rail plus one focused operational panel. */
class SettingsPanel(
    private val activity: Activity,
    private val controller: SettingsController,
    private val host: FrameLayout,
    private val staff: () -> Staff?,
) {
    private val ui = PosUi(activity)
    private val dynamic = LinearLayout(activity).apply { orientation = LinearLayout.VERTICAL }
    private var built = false
    private var lastMessage = ""

    fun start() = controller.load()
    fun dismiss() = Unit

    fun render(state: SettingsState) {
        if (!built) build()
        if (state.message.isNotEmpty() && state.message != lastMessage) {
            Toast.makeText(activity, state.message, Toast.LENGTH_SHORT).show()
            controller.clearMessage()
        }
        lastMessage = state.message
        dynamic.removeAllViews()
        dynamic.addView(header(), ui.lp(-1, -2))
        dynamic.addView(ui.row(sectionRail(state), content(state).also { it.layoutParams = ui.lp(0, -2, start = 14, weight = 1f) }, gravity = Gravity.TOP), ui.lp(-1, -2, top = 15))
    }

    private fun build() {
        built = true; host.removeAllViews()
        host.addView(ScrollView(activity).apply {
            isFillViewport = true; isVerticalScrollBarEnabled = false
            addView(dynamic.apply { setPadding(ui.px(18), ui.px(18), ui.px(18), ui.px(18)) })
        }, FrameLayout.LayoutParams(-1, -1))
    }

    private fun header() = ui.row(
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
        val column = ui.column()
        sections.forEachIndexed { index, section ->
            val on = state.section == section.value
            val item = ui.row(
                ui.icon(section.icon, if (on) R.color.leaf else R.color.ks_nav_text, 18),
                ui.text(section.label, 12, if (on) R.color.ink else R.color.ks_nav_text, if (on) 800 else 600).also { it.layoutParams = ui.lp(0, -2, start = 10, weight = 1f) },
            ).apply {
                minimumHeight = ui.px(52); setPadding(ui.px(13), 0, ui.px(13), 0)
                background = ui.shape(if (on) R.color.ks_nav_on else R.color.ks_nav_bg, radius = 11)
                isClickable = true; isFocusable = true; contentDescription = "Buka ${section.label}"
                setOnClickListener { controller.section(section.value) }
            }
            column.addView(item, ui.lp(-1, ui.px(52), top = if (index == 0) 0 else 5))
        }
        return column.apply { background = ui.shape(R.color.ks_nav_bg, R.color.ks_panel_line, 15); setPadding(ui.px(8), ui.px(8), ui.px(8), ui.px(8)); layoutParams = ui.lp(ui.px(188), -2) }
    }

    private fun content(state: SettingsState): View {
        if (!state.loaded) return panel("Memuat setting…", ui.text("Mengambil data operasional dari server.", 12, R.color.muted))
        if (state.error.isNotEmpty()) return panel("Setting tidak dapat dimuat", ui.column(
            ui.text(state.error, 12, R.color.error),
            ui.button("Coba lagi", 12, R.color.paper, R.color.leaf, radius = 11, padH = 17, padV = 10) { controller.load() }.also { it.layoutParams = ui.lp(-2, ui.px(48), top = 16) },
        ))
        return when (state.section) {
            SettingsSection.USERS -> users()
            SettingsSection.CATEGORIES -> namedList("Kategori menu", state.categories.map { it.name }, "Kategori berasal dari katalog aktif.")
            SettingsSection.WORK_GROUPS -> namedList("Group kerja", state.workGroups.map(::workGroupLabel), "Group menentukan pembagian tiket produksi.")
            SettingsSection.ROUNDING -> rounding(state)
            SettingsSection.PRINTER -> printer()
            SettingsSection.SYNC -> sync(state)
        }
    }

    private fun panel(title: String, body: View, subtitle: String = ""): View = ui.column(
        ui.text(title, 20, R.color.ink, 900),
        *listOfNotNull(subtitle.takeIf(String::isNotEmpty)?.let { ui.text(it, 11, R.color.muted).also { view -> view.layoutParams = ui.lp(-2, -2, top = 4) } }, body.also { it.layoutParams = ui.lp(-1, -2, top = 17) }).toTypedArray(),
    ).apply { background = ui.shape(R.color.paper, R.color.ks_panel_line, 17); setPadding(ui.px(21), ui.px(20), ui.px(21), ui.px(21)); minimumHeight = ui.px(286) }

    private fun users(): View {
        val current = staff()
        val role = when (current?.role) { StaffRole.ADMIN -> "Admin"; StaffRole.KASIR -> "Kasir"; else -> "Lainnya" }
        return panel("User", ui.column(
            rowValue("Nama", current?.name ?: "Tidak tersedia"),
            rowValue("Username", current?.username ?: "Tidak tersedia"),
            rowValue("Peran", role),
        ), "Akun yang sedang memakai perangkat ini")
    }

    private fun namedList(title: String, names: List<String>, subtitle: String): View {
        val body = ui.column()
        if (names.isEmpty()) body.addView(ui.text("Belum ada data. Tambahkan dari pengelolaan pusat.", 12, R.color.muted))
        names.forEachIndexed { index, name -> body.addView(rowValue("${index + 1}", name), ui.lp(-1, -2, top = if (index == 0) 0 else 7)) }
        return panel(title, body, subtitle)
    }

    private fun rounding(state: SettingsState): View {
        val value = state.settings!!
        val mode = when (value.roundingMode.lowercase()) { "up" -> "Ke atas"; "down" -> "Ke bawah"; "nearest" -> "Terdekat"; else -> value.roundingMode }
        return panel("Pembulatan", ui.column(
            rowValue("Cara pembulatan", mode), rowValue("Kelipatan", ui.rupiah(value.roundingMultipleRp)), rowValue("Biaya bungkus", ui.rupiah(value.takeawayFeeRp)),
        ), "Nilai aktif dari pengaturan transaksi server")
    }

    private fun printer() = panel("Printer", ui.column(
        status("Belum terhubung", "Printer Bluetooth belum dipilih pada perangkat ini.", false),
        ui.text("Pilih dan uji printer tersedia saat integrasi perangkat T059.", 11, R.color.muted).also { it.layoutParams = ui.lp(-1, -2, top = 14) },
    ), "Status perangkat cetak")

    private fun sync(state: SettingsState) = panel("Sinkronisasi", ui.column(
        status(if (state.pendingSync == 0) "Data tersinkron" else "${state.pendingSync} perubahan menunggu", if (state.pendingSync == 0) "Tidak ada perubahan lokal yang perlu dikirim." else "Perubahan disimpan aman di perangkat.", state.pendingSync == 0),
        ui.button(if (state.syncing) "Menyinkronkan…" else "Sinkronkan sekarang", 12, R.color.paper, R.color.leaf, radius = 11, padH = 18, padV = 10) { if (!state.syncing) controller.syncNow() }
            .also { it.layoutParams = ui.lp(-2, ui.px(48), top = 17); it.isEnabled = !state.syncing; it.alpha = if (state.syncing) .6f else 1f },
    ), "Kirim perubahan lokal ke server")

    private fun rowValue(label: String, value: String): View = ui.row(
        ui.text(label, 11, R.color.ks_label, 600).also { it.layoutParams = ui.lp(0, -2, weight = 1f) },
        ui.text(value, 12, R.color.ink, 800, Gravity.END),
    ).apply { background = ui.shape(R.color.ks_value_bg, R.color.line, 10); setPadding(ui.px(13), ui.px(12), ui.px(13), ui.px(12)); minimumHeight = ui.px(48) }

    private fun status(title: String, description: String, good: Boolean) = ui.row(
        ui.icon(if (good) R.drawable.ic_check_circle else R.drawable.ic_alert, if (good) R.color.success else R.color.attention, 21),
        ui.column(ui.text(title, 13, R.color.ink, 800), ui.text(description, 11, R.color.muted).also { it.layoutParams = ui.lp(-2, -2, top = 3) }).also { it.layoutParams = ui.lp(0, -2, start = 11, weight = 1f) },
    ).apply { background = ui.shape(if (good) R.color.ks_online_bg else R.color.ks_warn_bg, radius = 13); setPadding(ui.px(15), ui.px(14), ui.px(15), ui.px(14)) }

    private fun workGroupLabel(value: String) = value.replace('_', ' ').replaceFirstChar(Char::uppercase)
}

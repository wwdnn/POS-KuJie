package com.thekujie.pos.application

import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.PosSettings

enum class SettingsSection { USERS, CATEGORIES, WORK_GROUPS, ROUNDING, PRINTER, SYNC }

data class SettingsState(
    val section: SettingsSection = SettingsSection.USERS,
    val categories: List<MenuCategory> = emptyList(),
    val workGroups: List<String> = emptyList(),
    val settings: PosSettings? = null,
    val pendingSync: Int = 0,
    val loaded: Boolean = false,
    val syncing: Boolean = false,
    val error: String = "",
    val message: String = "",
)

/** Setting overview. Existing server data stays authoritative; unavailable management actions are not exposed. */
class SettingsController(
    private val catalog: CatalogRepository,
    private val sync: SyncRepository,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<SettingsState>(SettingsState(), runner) {
    fun load() = background {
        runCatching {
            val data = catalog.catalog()
            Triple(data, catalog.settings(), sync.pendingCount())
        }.fold(
            { (data, settings, pending) -> update { it.copy(categories = data.categories, workGroups = data.items.mapNotNull { item -> item.workGroupId.takeIf(String::isNotBlank) }.distinct().sorted(), settings = settings, pendingSync = pending, loaded = true, error = "") } },
            { error -> update { it.copy(loaded = true, error = message(error, "Gagal memuat setting.")) } },
        )
    }

    fun section(value: SettingsSection) = update { it.copy(section = value) }

    fun syncNow() {
        if (!claim({ it.syncing }, { it.copy(syncing = true, message = "") })) return
        background {
            runCatching { sync.push(); sync.pendingCount() }.fold(
                { pending -> update { it.copy(syncing = false, pendingSync = pending, message = "Sinkronisasi selesai.") } },
                { error -> update { it.copy(syncing = false, message = message(error, "Sinkronisasi gagal.")) } },
            )
        }
    }

    fun clearMessage() = update { it.copy(message = "") }
}

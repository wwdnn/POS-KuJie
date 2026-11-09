package com.thekujie.pos.application

import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.MenuFilter
import com.thekujie.pos.domain.MenuRules

data class MenuState(
    val catalog: Catalog = Catalog(emptyList(), emptyList(), emptyList()),
    val loaded: Boolean = false,
    val admin: Boolean = false,
    val filter: MenuFilter = MenuFilter.ACTIVE,
    val categoryId: String = "",
    val query: String = "",
    val page: Int = 0,
    val detail: String? = null,
    val pending: Map<String, Boolean> = emptyMap(),
    val message: String = "",
) {
    val visible get() = MenuRules.visible(catalog.items, pending, filter, categoryId, query)
    val counts get() = MenuRules.counts(catalog.items, pending)
    val pages get() = maxOf(1, (visible.size + MenuRules.PAGE_SIZE - 1) / MenuRules.PAGE_SIZE)
    val shown get() = visible.drop(page.coerceAtMost(pages - 1) * MenuRules.PAGE_SIZE).take(MenuRules.PAGE_SIZE)
}

/** Menu page: cashiers flip Tersedia/Habis through the outbox, the card changes at once and says it is waiting. */
class MenuController(
    private val catalog: CatalogRepository,
    private val sync: SyncRepository,
    admin: Boolean,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<MenuState>(MenuState(admin = admin), runner) {

    fun load() = background {
        runCatching { sync.push() }
        runCatching { catalog.catalog() }.onSuccess { loaded ->
            val waiting = runCatching { sync.pendingCount() }.getOrDefault(0) > 0
            update { s -> s.copy(catalog = loaded, loaded = true, pending = if (waiting) s.pending.filter { (id, v) -> loaded.items.find { it.id == id }?.available != v } else emptyMap()) }
        }.onFailure { e -> update { it.copy(loaded = true, message = message(e, "Gagal memuat menu.")) } }
    }

    fun filter(value: MenuFilter) = update { it.copy(filter = value, page = 0) }
    fun category(id: String) = update { it.copy(categoryId = id, page = 0) }
    fun search(text: String) = update { it.copy(query = text, page = 0) }
    fun page(value: Int) = update { it.copy(page = value.coerceIn(0, it.pages - 1)) }
    fun detail(id: String?) = update { it.copy(detail = id) }
    fun clearMessage() = update { it.copy(message = "") }

    fun toggle(entry: MenuEntry) {
        val next = !MenuRules.available(entry, state.pending)
        update { it.copy(pending = it.pending + (entry.id to next)) }
        background {
            if (!catalog.setAvailable(entry, next)) update { it.copy(message = "Tersimpan di perangkat, dikirim saat tersambung.") }
            load()
        }
    }
}

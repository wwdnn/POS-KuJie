package com.thekujie.pos.domain

enum class MenuFilter { ACTIVE, SOLD, INACTIVE }

data class MenuCounts(val active: Int, val sold: Int, val inactive: Int)

/** Menu page rules. [pending] holds availability the cashier changed that the server has not confirmed yet. */
object MenuRules {
    const val PAGE_SIZE = 4

    fun available(entry: MenuEntry, pending: Map<String, Boolean>) = pending[entry.id] ?: entry.available

    // The catalog API lists active menus only, so inactive is always 0 until a staff catalog endpoint exists.
    fun counts(items: List<MenuEntry>, pending: Map<String, Boolean>) =
        MenuCounts(items.size, items.count { !available(it, pending) }, 0)

    fun visible(items: List<MenuEntry>, pending: Map<String, Boolean>, filter: MenuFilter, categoryId: String, query: String): List<MenuEntry> {
        val base = when (filter) {
            MenuFilter.ACTIVE -> items
            MenuFilter.SOLD -> items.filter { !available(it, pending) }
            MenuFilter.INACTIVE -> emptyList()
        }
        return base.filter { (categoryId.isEmpty() || it.categoryId == categoryId) && it.name.contains(query.trim(), ignoreCase = true) }
    }

    fun groupLabel(workGroupId: String) = workGroupId.replaceFirstChar { it.uppercase() }
}

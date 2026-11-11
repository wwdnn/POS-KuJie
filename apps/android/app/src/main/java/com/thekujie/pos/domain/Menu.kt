package com.thekujie.pos.domain

enum class MenuFilter { ACTIVE, SOLD, INACTIVE }

data class MenuCounts(val active: Int, val sold: Int, val inactive: Int)

/** Menu page rules. [pending] holds availability the cashier changed that the server has not confirmed yet. */
object MenuRules {
    const val PAGE_SIZE = 4

    fun available(entry: MenuEntry, pending: Map<String, Boolean>) = pending[entry.id] ?: entry.available

    // Cashiers get active menus only, so their inactive count is 0; admins get the full list.
    fun counts(items: List<MenuEntry>, pending: Map<String, Boolean>) =
        MenuCounts(items.count { it.active }, items.count { it.active && !available(it, pending) }, items.count { !it.active })

    fun visible(items: List<MenuEntry>, pending: Map<String, Boolean>, filter: MenuFilter, categoryId: String, query: String): List<MenuEntry> {
        val base = when (filter) {
            MenuFilter.ACTIVE -> items.filter { it.active }
            MenuFilter.SOLD -> items.filter { it.active && !available(it, pending) }
            MenuFilter.INACTIVE -> items.filter { !it.active }
        }
        return base.filter { (categoryId.isEmpty() || it.categoryId == categoryId) && it.name.contains(query.trim(), ignoreCase = true) }
    }

    fun groupLabel(workGroupId: String) = workGroupId.replaceFirstChar { it.uppercase() }
}

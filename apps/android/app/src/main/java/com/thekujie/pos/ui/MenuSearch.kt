package com.thekujie.pos.ui

import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuEntry

/** POS menu filter: category chip plus a query matched case-insensitively against menu and category name. */
fun filterMenu(items: List<MenuEntry>, categories: List<MenuCategory>, categoryId: String, query: String): List<MenuEntry> {
    val q = query.trim()
    val names = categories.associate { it.id to it.name }
    return items.filter { (categoryId.isEmpty() || it.categoryId == categoryId) && (q.isEmpty() || it.name.contains(q, true) || names[it.categoryId].orEmpty().contains(q, true)) }
}

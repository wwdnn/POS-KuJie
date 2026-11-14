package com.thekujie.pos.domain

/** Admin view of the menu: inactive menus included, plus the pick lists the editor needs. */
data class AdminCatalog(val catalog: Catalog, val workGroups: List<MasterRow>)

data class UploadedPhoto(val mediaId: String, val imageUrl: String)
class PickedPhoto(val bytes: ByteArray, val mime: String)

/** Network was down before the request left: nothing was applied, the admin can retry. */
class AdminOffline : Exception()

data class MenuDraft(
    val id: String, val version: Long, val name: String, val priceRp: Long, val categoryId: String, val workGroupId: String,
    val optionGroupIds: List<String>, val mediaId: String, val imageUrl: String, val displayOrder: Int, val description: String,
    val active: Boolean, val isNew: Boolean,
)

data class OptionDraft(val id: String, val name: String, val priceRp: Long)

data class GroupDraft(val id: String, val version: Long, val name: String, val required: Boolean, val min: Int, val max: Int, val options: List<OptionDraft>, val isNew: Boolean)

/** Same limits the server enforces (catalogadmin.go), so mistakes show before the round trip. */
object MenuAdminRules {
    const val MAX_OPTIONS = 20
    const val MAX_GROUPS = 20
    const val NAME_MAX = 80
    const val MAX_PHOTO_BYTES = 500 * 1024
    val PHOTO_TYPES = listOf("image/jpeg", "image/png", "image/webp")

    fun blankMenu(id: String, order: Int) = MenuDraft(id, 0, "", 0, "", "", emptyList(), "", "", order, "", active = true, isNew = true)
    fun menuOf(e: MenuEntry) = MenuDraft(e.id, e.version, e.name, e.priceRp, e.categoryId, e.workGroupId, e.optionGroupIds, e.mediaId, e.imageUrl, e.displayOrder, e.description, e.active, false)
    fun blankGroup(id: String, optionId: String) = GroupDraft(id, 0, "", false, 0, 1, listOf(OptionDraft(optionId, "", 0)), true)
    fun groupOf(g: OptionGroup) = GroupDraft(g.id, g.version, g.name, g.required, g.min, g.max, g.choices.map { OptionDraft(it.id, it.name, it.priceRp) }, false)
    /** Display order is never typed: a new menu goes last in its category; an existing one keeps its place. */
    fun withAutoOrder(d: MenuDraft, items: List<MenuEntry>) =
        if (d.isNew) d.copy(displayOrder = (items.filter { it.categoryId == d.categoryId }.maxOfOrNull { it.displayOrder } ?: 0) + 1) else d

    /** [others] are the menus except the one being edited. */
    fun menuError(d: MenuDraft, others: List<MenuEntry>): String? = when {
        d.name.isBlank() || d.categoryId.isEmpty() || d.workGroupId.isEmpty() || d.priceRp <= 0 -> "Lengkapi nama, harga, kategori, dan pengerjaan."
        others.any { it.name.trim().equals(d.name.trim(), ignoreCase = true) } -> "Nama menu sudah digunakan."
        d.optionGroupIds.size > MAX_GROUPS -> "Satu menu maksimal $MAX_GROUPS grup pilihan."
        else -> null
    }

    fun groupError(d: GroupDraft): String? {
        val names = d.options.map { it.name.trim().lowercase() }
        return when {
            d.name.isBlank() || names.any { it.isEmpty() } || names.toSet().size != names.size -> "Isi nama grup dan pilihan yang berbeda."
            d.options.size > MAX_OPTIONS -> "Satu grup maksimal $MAX_OPTIONS pilihan."
            d.max < 1 || d.max > d.options.size || d.min < 0 || d.min > d.max || (if (d.required) d.min < 1 else d.min != 0) ->
                "Periksa minimal/maksimal. Opsional: minimal 0. Wajib: minimal 1."
            else -> null
        }
    }

    fun photoError(mime: String, size: Int): String? =
        if (mime !in PHOTO_TYPES || size > MAX_PHOTO_BYTES) "Gunakan JPG, PNG, atau WebP maksimal 500 KB." else null

    /** Mockup `Pilih 1–3` / `Boleh dilewati · maks 2`. */
    fun ruleHint(min: Int, max: Int) = if (min > 0) "Pilih $min" + (if (max > min) "–$max" else "") else "Boleh dilewati · maks $max"
    fun previewRule(required: Boolean, min: Int, max: Int) = if (required) "Wajib · pilih $min" + (if (max > min) "–$max" else "") else "Opsional · maks $max"
}

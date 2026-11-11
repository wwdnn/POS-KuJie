package com.thekujie.pos.application

import com.thekujie.pos.domain.AdminCatalog
import com.thekujie.pos.domain.GroupDraft
import com.thekujie.pos.domain.MenuDraft
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.UploadedPhoto

/** Admin-only menu writes. Same [actionId] and payload replays the first answer on the server. Stale version throws VersionConflict, no network throws AdminOffline. */
interface MenuAdminRepository {
    fun load(): AdminCatalog
    fun saveMenu(actionId: String, draft: MenuDraft)
    fun setActive(actionId: String, entry: MenuEntry, active: Boolean)
    fun saveGroup(actionId: String, draft: GroupDraft)
    fun copyGroup(actionId: String, sourceId: String, newId: String, name: String)
    fun upload(photo: PickedPhoto): UploadedPhoto
    /** Active work groups alone, so the editor still has its pick list when the full [load] fails. */
    fun workGroups(): List<com.thekujie.pos.domain.MasterRow> = emptyList()
}

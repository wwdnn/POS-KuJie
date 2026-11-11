package com.thekujie.pos.data.repository

import com.thekujie.pos.application.MenuAdminRepository
import com.thekujie.pos.data.ApiFailure
import com.thekujie.pos.data.ApiResult
import com.thekujie.pos.data.MenuAdminJson
import com.thekujie.pos.data.MenuAdminRemote
import com.thekujie.pos.data.StaffRemoteDataSource
import com.thekujie.pos.domain.AdminOffline
import com.thekujie.pos.domain.GroupDraft
import com.thekujie.pos.domain.MenuDraft
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.VersionConflict
import org.json.JSONObject

class MenuAdminRepositoryImpl(remote: StaffRemoteDataSource) : MenuAdminRepository {
    private val api = MenuAdminRemote(remote)

    private fun <T> guard(block: () -> T): T = try { block() } catch (e: ApiFailure) {
        val r = e.result
        when {
            r is ApiResult.Conflict && r.code == "VERSION_CONFLICT" -> throw VersionConflict(e.message ?: "Data berubah.")
            r is ApiResult.NetworkError -> throw AdminOffline()
            else -> throw e
        }
    }

    override fun load() = guard { api.load() }
    override fun saveMenu(actionId: String, draft: MenuDraft) = guard { api.action(actionId, "catalog.upsert_menu", MenuAdminJson.menuPayload(draft)) }
    override fun saveGroup(actionId: String, draft: GroupDraft) = guard { api.action(actionId, "catalog.upsert_option_group", MenuAdminJson.groupPayload(draft)) }
    override fun setActive(actionId: String, entry: MenuEntry, active: Boolean) = guard {
        api.action(actionId, "catalog.set_menu_active", JSONObject().put("menu_id", entry.id).put("active", active).put("expected_version", entry.version))
    }
    override fun copyGroup(actionId: String, sourceId: String, newId: String, name: String) = guard {
        api.action(actionId, "catalog.copy_option_group", JSONObject().put("source_group_id", sourceId).put("group_id", newId).put("name", name))
    }
    override fun upload(photo: PickedPhoto) = guard { api.upload(photo) }
    override fun workGroups() = guard { api.workGroups() }
}

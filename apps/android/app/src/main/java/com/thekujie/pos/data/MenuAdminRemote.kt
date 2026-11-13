package com.thekujie.pos.data

import com.thekujie.pos.domain.AdminCatalog
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.GroupDraft
import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuDraft
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OptionChoice
import com.thekujie.pos.domain.OptionGroup
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.UploadedPhoto
import org.json.JSONArray
import org.json.JSONObject

/** Wire shapes of the admin catalog contract; pure so the JVM tests can pin them. */
object MenuAdminJson {
    private fun rows(a: JSONArray?) = (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) }

    fun menu(it: JSONObject) = MenuEntry(
        it.getString("menu_id"), it.getString("name"), it.getLong("price_rp"), it.optString("category_id"), it.optString("image_url").ifEmpty { it.optString("thumb_url") },
        it.optJSONArray("option_group_ids")?.let { a -> (0 until a.length()).map(a::getString) }.orEmpty(),
        it.optBoolean("available", true), it.optString("work_group_id"), it.optLong("version"),
        active = it.optBoolean("active", true), displayOrder = it.optInt("display_order"), description = it.optString("description"), mediaId = it.optString("media_id"),
    )

    fun menus(root: JSONObject) = rows(root.getJSONObject("data").optJSONArray("menu_items")).map(::menu)

    fun groups(root: JSONObject) = rows(root.getJSONObject("data").optJSONArray("option_groups")).map { g ->
        OptionGroup(g.getString("group_id"), g.getString("name"), g.optInt("min"), g.optInt("max"),
            rows(g.optJSONArray("options")).filter { it.optBoolean("active", true) }.map { OptionChoice(it.getString("option_id"), it.getString("name"), it.optLong("price_rp")) },
            g.optBoolean("active", true), g.optLong("version"))
    }

    /** Availability is not sent: the server keeps it, a price edit must not put a sold-out menu back on sale. */
    fun menuPayload(d: MenuDraft): JSONObject = JSONObject().put("menu_id", d.id).put("name", d.name.trim()).put("price_rp", d.priceRp)
        .put("category_id", d.categoryId).put("work_group_id", d.workGroupId).put("display_order", d.displayOrder).put("description", d.description)
        .put("active", d.active).put("option_group_ids", JSONArray().also { a -> d.optionGroupIds.forEach(a::put) }).put("media_id", d.mediaId).put("version", d.version)

    fun groupPayload(d: GroupDraft): JSONObject = JSONObject().put("group_id", d.id).put("name", d.name.trim()).put("min", d.min).put("max", d.max)
        .put("required", d.required).put("active", true).put("version", d.version)
        .put("options", JSONArray().also { a -> d.options.forEach { a.put(JSONObject().put("option_id", it.id).put("name", it.name.trim()).put("price_rp", it.priceRp).put("active", true)) } })

    fun upload(root: JSONObject): UploadedPhoto = root.getJSONObject("data").let {
        UploadedPhoto(it.getJSONObject("media").getString("media_id"), it.optString("image_url").ifEmpty { it.optString("thumb_url") })
    }

    /** One `file` part, the only one the server reads. */
    fun multipart(boundary: String, photo: PickedPhoto): ByteArray {
        val ext = when (photo.mime) { "image/png" -> "png"; "image/webp" -> "webp"; else -> "jpg" }
        val head = "--$boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"photo.$ext\"\r\nContent-Type: ${photo.mime}\r\n\r\n"
        return head.toByteArray() + photo.bytes + "\r\n--$boundary--\r\n".toByteArray()
    }
}

class MenuAdminRemote(private val remote: StaffRemoteDataSource) {
    private val client get() = remote.client

    fun load(): AdminCatalog {
        val menus = client.call("GET", "/api/v1/admin/catalog/menu-items", parse = MenuAdminJson::menus).orThrow()
        val groups = client.call("GET", "/api/v1/admin/catalog/option-groups", parse = MenuAdminJson::groups).orThrow()
        val categories = remote.adminCategories().filter { it.active }.map { MenuCategory(it.id, it.name) }
        return AdminCatalog(Catalog(categories, menus, groups.filter { it.active }), remote.adminWorkGroups().filter { it.active })
    }

    fun workGroups() = remote.adminWorkGroups().filter { it.active }

    fun upload(photo: PickedPhoto): UploadedPhoto {
        val boundary = "kujie" + java.util.UUID.randomUUID().toString().replace("-", "")
        return client.call("POST", "/api/v1/admin/media", raw = MenuAdminJson.multipart(boundary, photo), contentType = "multipart/form-data; boundary=$boundary", parse = MenuAdminJson::upload).orThrow()
    }

    fun action(actionId: String, type: String, payload: JSONObject) = remote.staffAction(actionId, type, payload)
}

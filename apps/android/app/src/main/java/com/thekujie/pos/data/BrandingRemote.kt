package com.thekujie.pos.data

import com.thekujie.pos.application.BrandingRepository
import com.thekujie.pos.domain.BrandingRules
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.QrisSetting
import com.thekujie.pos.domain.ReceiptTemplate
import com.thekujie.pos.domain.RevisionConflict
import com.thekujie.pos.domain.TableQr
import com.thekujie.pos.domain.VersionConflict
import org.json.JSONArray
import org.json.JSONObject

/** Wire shapes of the M8 server contract (tables, QRIS, receipt template); pure so JVM tests pin them with the contract payloads. */
object BrandingJson {
    /** Envelope `{data:...}` or the bare body: both parse. */
    private fun body(root: JSONObject): JSONObject = root.optJSONObject("data") ?: root
    private fun text(o: JSONObject, key: String): String? = if (o.isNull(key)) null else o.getString(key)

    fun table(o: JSONObject) = TableQr(o.getString("id"), o.getString("name"), o.optBoolean("active", false), text(o, "qr_url")?.takeIf { it.isNotBlank() }, o.optLong("version"))

    fun tables(root: JSONObject): List<TableQr> {
        val rows: JSONArray = body(root).optJSONArray("tables") ?: return emptyList()
        return (0 until rows.length()).map { table(rows.getJSONObject(it)) }
    }

    fun qris(root: JSONObject): QrisSetting = body(root).let {
        QrisSetting(it.optBoolean("configured", false), it.optString("source"), it.optString("merchant_name"), text(it, "image_url")?.takeIf(String::isNotBlank),
            text(it, "media_id")?.takeIf(String::isNotBlank), it.optLong("revision"), text(it, "updated_by"), text(it, "updated_at"))
    }

    fun receipt(root: JSONObject): ReceiptTemplate = body(root).let {
        ReceiptTemplate(it.optBoolean("show_logo", false), text(it, "logo_media_id").orEmpty(), text(it, "logo_url").orEmpty(), it.optString("cafe_name"), text(it, "address").orEmpty(),
            text(it, "footer").orEmpty(), it.optBoolean("show_table_or_name", true), it.optBoolean("show_queue", true), it.optBoolean("show_cashier", true),
            if (it.optInt("paper_mm") == 58) 58 else 80, it.optLong("revision"), text(it, "updated_by"), text(it, "updated_at"))
    }

    fun receiptPayload(t: ReceiptTemplate, expectedRevision: Long): JSONObject = JSONObject().put("show_logo", t.showLogo).put("logo_media_id", t.logoMediaId)
        .put("cafe_name", t.cafeName).put("address", t.address).put("footer", t.footer).put("show_table_or_name", t.showTableOrName)
        .put("show_queue", t.showQueue).put("show_cashier", t.showCashier).put("paper_mm", t.paperMm).put("expected_revision", expectedRevision)

    fun setActivePayload(t: TableQr, active: Boolean) = JSONObject().put("table_id", t.id).put("active", active).put("expected_version", t.version)
    fun regeneratePayload(t: TableQr) = JSONObject().put("table_id", t.id).put("expected_version", t.version)

    /** Create sends an empty id (server assigns it and generates the QR token) and code is always empty from the client:
     *  on rename the server keeps the stored token, on create it generates one; the token never reaches this device. */
    fun upsertPayload(id: String, name: String, expectedVersion: Long) =
        JSONObject().put("table_id", id).put("name", name).put("code", "").put("active", true).put("version", expectedVersion)

    /** `file` part plus the optional `merchant_name` field. */
    fun qrisMultipart(boundary: String, photo: PickedPhoto, merchant: String): ByteArray {
        val ext = when (photo.mime) { "image/png" -> "png"; "image/webp" -> "webp"; else -> "jpg" }
        val name = if (merchant.isEmpty()) "" else "--$boundary\r\nContent-Disposition: form-data; name=\"merchant_name\"\r\n\r\n$merchant\r\n"
        val head = "--$boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"qris.$ext\"\r\nContent-Type: ${photo.mime}\r\n\r\n"
        return name.toByteArray(Charsets.UTF_8) + head.toByteArray() + photo.bytes + "\r\n--$boundary--\r\n".toByteArray()
    }
}

/** Tiny persistence for the active receipt template so printing never waits on the network. */
interface TemplateCache {
    fun get(): String?
    fun put(json: String)
    fun clear()
}

class PrefsTemplateCache(context: android.content.Context) : TemplateCache {
    private val prefs = context.applicationContext.getSharedPreferences("receipt_template", android.content.Context.MODE_PRIVATE)
    override fun get() = prefs.getString("json", null)
    override fun put(json: String) { prefs.edit().putString("json", json).apply() }
    override fun clear() { prefs.edit().clear().apply() }
}

class BrandingRepositoryImpl(private val remote: StaffRemoteDataSource, private val menu: MenuAdminRemote, private val cache: TemplateCache) : BrandingRepository {
    private val client get() = remote.client

    /** Stale expected_version or revision becomes a typed conflict the controller can answer with a reload. */
    private fun <T> guarded(block: () -> T): T = try { block() } catch (e: ApiFailure) {
        val r = e.result
        if (r is ApiResult.Conflict && r.code == "REVISION_CONFLICT") throw RevisionConflict(e.message ?: "Template berubah.")
        if (r is ApiResult.Conflict && r.code == "VERSION_CONFLICT") throw VersionConflict(e.message ?: "Data berubah.")
        if (r is ApiResult.HttpError) BrandingRules.uploadFailure(r.status)?.let { throw IllegalStateException(it) }
        throw e
    }

    override fun tables(): List<TableQr> = client.call("GET", "/api/v1/staff/tables", parse = BrandingJson::tables).orThrow()
    override fun setTableActive(actionId: String, table: TableQr, active: Boolean) = guarded { remote.staffAction(actionId, "table.set_active", BrandingJson.setActivePayload(table, active)) }
    override fun regenerateQr(actionId: String, table: TableQr) = guarded { remote.staffAction(actionId, "table.regenerate_qr", BrandingJson.regeneratePayload(table)) }
    override fun upsertTable(actionId: String, id: String, name: String, expectedVersion: Long) = guarded { remote.staffAction(actionId, "table.upsert", BrandingJson.upsertPayload(id, name, expectedVersion)) }

    override fun qris(): QrisSetting = client.call("GET", "/api/v1/staff/settings/qris", parse = BrandingJson::qris).orThrow()
    override fun uploadQris(photo: PickedPhoto, merchant: String): QrisSetting = guarded {
        val boundary = "kujie" + java.util.UUID.randomUUID().toString().replace("-", "")
        client.call("POST", "/api/v1/staff/settings/qris", raw = BrandingJson.qrisMultipart(boundary, photo, merchant),
            contentType = "multipart/form-data; boundary=$boundary", parse = BrandingJson::qris).orThrow()
    }

    override fun uploadLogo(photo: PickedPhoto): String = guarded { menu.upload(photo).mediaId }

    override fun receiptTemplate(): ReceiptTemplate = guarded {
        client.call("GET", "/api/v1/staff/settings/receipt-template", parse = BrandingJson::receipt).orThrow()
    }.also(::remember)

    override fun saveReceiptTemplate(template: ReceiptTemplate, expectedRevision: Long): ReceiptTemplate = guarded {
        client.call("PUT", "/api/v1/staff/settings/receipt-template", BrandingJson.receiptPayload(template, expectedRevision), parse = BrandingJson::receipt).orThrow()
    }.also(::remember)

    /** The template last seen from the server; [ReceiptTemplate.LEGACY] when never fetched (offline first run). */
    override fun cachedTemplate(): ReceiptTemplate = runCatching { cache.get()?.let { BrandingJson.receipt(JSONObject(it)) } }.getOrNull() ?: ReceiptTemplate.LEGACY

    private fun remember(t: ReceiptTemplate) {
        runCatching { cache.put(BrandingJson.receiptPayload(t, t.revision).put("revision", t.revision).toString()) }
    }
}

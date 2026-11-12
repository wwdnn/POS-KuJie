package com.thekujie.pos.application

import com.thekujie.pos.domain.BrandingRules
import com.thekujie.pos.domain.PickedPhoto
import com.thekujie.pos.domain.QrisSetting
import com.thekujie.pos.domain.ReceiptTemplate
import com.thekujie.pos.domain.RevisionConflict
import com.thekujie.pos.domain.TableQr
import com.thekujie.pos.domain.TextRules
import com.thekujie.pos.domain.VersionConflict

/** Table QR, QRIS image and receipt template. Writes are admin only; the server stays authoritative. */
interface BrandingRepository {
    fun tables(): List<TableQr>
    /** [actionId] is the idempotency key; a stale [TableQr.version] throws VersionConflict. */
    fun setTableActive(actionId: String, table: TableQr, active: Boolean)
    fun regenerateQr(actionId: String, table: TableQr)
    /** Create: id empty, server generates the QR token. Rename: [table]'s id + version. */
    fun upsertTable(actionId: String, id: String, name: String, expectedVersion: Long)
    fun qris(): QrisSetting
    fun uploadQris(photo: PickedPhoto, merchant: String): QrisSetting
    /** Uploads a logo and returns its media id. */
    fun uploadLogo(photo: PickedPhoto): String
    fun receiptTemplate(): ReceiptTemplate
    /** A stale [expectedRevision] throws RevisionConflict. */
    fun saveReceiptTemplate(template: ReceiptTemplate, expectedRevision: Long): ReceiptTemplate
    /** What printing uses: last template seen from the server, [ReceiptTemplate.LEGACY] when none yet. Never touches the network. */
    fun cachedTemplate(): ReceiptTemplate
}

data class BrandingState(
    val admin: Boolean = false,
    val tables: List<TableQr> = emptyList(),
    val qris: QrisSetting? = null,
    val template: ReceiptTemplate? = null,
    /** Logo uploaded in this form but not saved with the template yet. */
    val pendingLogoId: String = "",
    /** Admin asked to drop the saved logo; applied with the next save. */
    val logoRemoved: Boolean = false,
    val loaded: Boolean = false,
    val saving: Boolean = false,
    val uploading: Boolean = false,
    val formError: String = "",
    /** Bumps when a write finished (saved, or stale and reloaded): the popup closes. */
    val done: Int = 0,
    val error: String = "",
    val message: String = "",
)

class BrandingController(
    private val repo: BrandingRepository,
    private val isAdmin: Boolean,
    runner: (() -> Unit) -> Unit = { it() },
    private val ids: IdGenerator = IdGenerator { java.util.UUID.randomUUID().toString() },
) : Controller<BrandingState>(BrandingState(admin = isAdmin), runner) {
    @Volatile private var loadSeq = 0L
    private val actionIds = HashMap<String, String>()

    private class Snapshot(val tables: List<TableQr>, val qris: QrisSetting, val template: ReceiptTemplate)

    fun load() {
        val seq = synchronized(this) { ++loadSeq }
        background {
            runCatching { Snapshot(repo.tables(), repo.qris(), repo.receiptTemplate()) }.fold(
                { s -> if (seq == loadSeq) update { it.copy(tables = s.tables, qris = s.qris, template = s.template, loaded = true, error = "") } },
                { e -> if (seq == loadSeq) update { it.copy(loaded = true, error = message(e, "Gagal memuat QR meja, QRIS, dan template struk.")) } },
            )
        }
    }

    fun clearMessage() = update { it.copy(message = "") }
    fun clearFormError() = update { it.copy(formError = "") }
    private fun reject(text: String) = update { it.copy(formError = text) }

    fun setTableActive(table: TableQr, active: Boolean) =
        write("tbl:${table.id}:$active:${table.version}", "Tidak dapat mengubah status meja.", if (active) "Meja diaktifkan." else "Meja dinonaktifkan. QR meja tidak berlaku.") { id -> repo.setTableActive(id, table, active) }

    fun regenerateQr(table: TableQr) =
        write("qr:${table.id}:${table.version}", "Tidak dapat membuat ulang QR.", "QR baru dibuat. QR lama tidak berlaku lagi.") { id -> repo.regenerateQr(id, table) }

    /** Add a table: server assigns id and QR token; empty name is refused before the network. */
    fun addTable(nameRaw: String) {
        val name = TextRules.trim(nameRaw)
        BrandingRules.tableNameError(name)?.let { return reject(it) }
        write("tblnew:$name", "Tidak dapat menambah meja.", "Meja ditambahkan.") { id -> repo.upsertTable(id, "", name, 0L) }
    }

    /** Rename a table: keeps its id and QR; version conflicts reload like setTableActive. */
    fun renameTable(table: TableQr, nameRaw: String) {
        val name = TextRules.trim(nameRaw)
        BrandingRules.tableNameError(name)?.let { return reject(it) }
        write("tblren:${table.id}:${table.version}:$name", "Tidak dapat mengubah nama meja.", "Nama meja diubah.") { id -> repo.upsertTable(id, table.id, name, table.version) }
    }

    fun uploadQris(photo: PickedPhoto?, merchantRaw: String) {
        val merchant = TextRules.trim(merchantRaw)
        if (!isAdmin) return reject("Hanya admin dapat mengubah bagian ini.")
        BrandingRules.imageError(photo, BrandingRules.QRIS_MAX_BYTES)?.let { return reject(it) }
        BrandingRules.merchantError(merchant, state.qris?.merchantName.orEmpty())?.let { return reject(it) }
        if (!claim({ it.uploading }, { it.copy(uploading = true, formError = "", message = "") })) return
        background {
            runCatching { repo.uploadQris(photo!!, merchant) }.fold(
                { q -> update { it.copy(uploading = false, qris = q, done = it.done + 1, message = "QRIS disimpan (revisi ${q.revision}).") } },
                { e -> update { it.copy(uploading = false, formError = message(e, "Gagal mengunggah QRIS.")) } },
            )
        }
    }

    fun pickLogo(photo: PickedPhoto?) {
        if (!isAdmin) return reject("Hanya admin dapat mengubah bagian ini.")
        BrandingRules.imageError(photo, BrandingRules.LOGO_MAX_BYTES)?.let { return reject(it) }
        if (!claim({ it.uploading }, { it.copy(uploading = true, formError = "") })) return
        background {
            runCatching { repo.uploadLogo(photo!!) }.fold(
                { id -> update { it.copy(uploading = false, pendingLogoId = id, logoRemoved = false, message = "Logo diunggah. Simpan template untuk memakainya.") } },
                { e -> update { it.copy(uploading = false, formError = message(e, "Gagal mengunggah logo.")) } },
            )
        }
    }

    fun removeLogo() {
        if (!isAdmin) return reject("Hanya admin dapat mengubah bagian ini.")
        update { it.copy(pendingLogoId = "", logoRemoved = true, message = "Logo dihapus. Simpan template untuk menerapkan.") }
    }

    /** Unsaved form fields in, validated, PUT with the revision the form was read at. */
    fun saveTemplate(draft: ReceiptTemplate) {
        if (!isAdmin) return reject("Hanya admin dapat mengubah bagian ini.")
        val base = state.template ?: return reject("Template belum termuat.")
        // A logo uploaded in this form wins over the one the draft carries; a removal clears both.
        val logo = if (state.logoRemoved) "" else state.pendingLogoId.ifEmpty { draft.logoMediaId.ifEmpty { base.logoMediaId } }
        val clean = draft.copy(
            cafeName = TextRules.trim(draft.cafeName), address = BrandingRules.cleanAddress(draft.address),
            footer = TextRules.trim(draft.footer), logoMediaId = logo,
        )
        BrandingRules.receiptError(clean.cafeName, clean.address, clean.footer, clean.paperMm, clean.showLogo, clean.logoMediaId)?.let { return reject(it) }
        if (!claim({ it.saving }, { it.copy(saving = true, formError = "", message = "") })) return
        background {
            runCatching { repo.saveReceiptTemplate(clean, base.revision) }.fold(
                { t -> update { it.copy(saving = false, template = t, pendingLogoId = "", logoRemoved = false, done = it.done + 1, message = "Template struk disimpan.") } },
                { e ->
                    if (e is RevisionConflict) {
                        update { it.copy(saving = false, done = it.done + 1, message = "Template sudah diubah di perangkat lain. Data dimuat ulang, ulangi perubahan.") }
                        load()
                    } else update { it.copy(saving = false, formError = message(e, "Gagal menyimpan template struk.")) }
                },
            )
        }
    }

    private fun write(key: String, fallback: String, ok: String, call: (String) -> Unit) {
        if (!isAdmin) return update { it.copy(message = "Hanya admin dapat mengubah bagian ini.") }
        if (!claim({ it.saving }, { it.copy(saving = true, formError = "", message = "") })) return
        val actionId = synchronized(actionIds) { actionIds.getOrPut(key) { ids.next() } }
        background {
            runCatching { call(actionId) }.fold(
                {
                    synchronized(actionIds) { actionIds.remove(key) }
                    update { it.copy(saving = false, done = it.done + 1, message = ok) }
                    load()
                },
                { e ->
                    if (e is VersionConflict) {
                        synchronized(actionIds) { actionIds.remove(key) }
                        update { it.copy(saving = false, done = it.done + 1, message = "Data meja sudah berubah di perangkat lain. Data dimuat ulang, ulangi perubahan.") }
                        load()
                    } else update { it.copy(saving = false, message = message(e, fallback)) }
                },
            )
        }
    }
}

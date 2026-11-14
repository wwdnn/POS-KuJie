package com.thekujie.pos.application

import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.PosSettings
import com.thekujie.pos.domain.SettingsRules
import com.thekujie.pos.domain.PaperRules
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.SyncJob
import com.thekujie.pos.domain.TicketRules
import com.thekujie.pos.domain.TicketTemplate
import com.thekujie.pos.domain.VersionConflict

enum class SettingsSection(val adminOnly: Boolean) {
    USERS(true), CATEGORIES(true), WORK_GROUPS(true), ROUNDING(false), TABLE_QR(false), QRIS(false), RECEIPT(false), PRINTER(false), SYNC(false)
}

data class SettingsState(
    val admin: Boolean = false,
    val section: SettingsSection = if (admin) SettingsSection.USERS else SettingsSection.ROUNDING,
    val users: List<ManagedUser> = emptyList(),
    val categories: List<MasterRow> = emptyList(),
    val workGroups: List<MasterRow> = emptyList(),
    val ticketTemplates: Map<String, TicketTemplate> = emptyMap(),
    val settings: PosSettings? = null,
    val pendingSync: Int = 0,
    val online: Boolean = true,
    val jobs: List<SyncJob> = emptyList(),
    val conflicts: Int = 0,
    val loaded: Boolean = false,
    val syncing: Boolean = false,
    val saving: Boolean = false,
    /** Failure of the write the open popup submitted; the popup shows it and stays open. */
    val formError: String = "",
    /** Bumps when a write finished (saved, or stale and reloaded): the popup closes. */
    val done: Int = 0,
    val error: String = "",
    val message: String = "",
) {
    /** Sections this role may open; cashiers only get the read/operational ones. */
    val sections get() = SettingsSection.entries.filter { admin || !it.adminOnly }
}

/** Pengaturan: admin manages users/categories/work groups/rounding, cashier only sees what is permitted. Server stays authoritative. */
class SettingsController(
    private val catalog: CatalogRepository,
    private val sync: SyncRepository,
    private val admin: SettingsAdminRepository,
    isAdmin: Boolean,
    runner: (() -> Unit) -> Unit = { it() },
    private val ids: IdGenerator = IdGenerator { java.util.UUID.randomUUID().toString() },
) : Controller<SettingsState>(SettingsState(admin = isAdmin), runner) {
    private val canWrite = isAdmin
    @Volatile private var loadSeq = 0L
    /** Same write retried after a failure keeps its action id so a lost reply cannot apply twice. */
    private val actionIds = HashMap<String, String>()

    private class Snapshot(val users: List<ManagedUser>, val categories: List<MasterRow>, val groups: List<MasterRow>, val settings: PosSettings, val pending: Int, val jobs: List<SyncJob>, val conflicts: Int, val tickets: List<TicketTemplate>)

    fun load() {
        val seq = synchronized(this) { ++loadSeq }
        background {
            runCatching {
                Snapshot(
                    if (canWrite) admin.users() else emptyList(),
                    if (canWrite) admin.categories() else emptyList(),
                    if (canWrite) admin.workGroups() else emptyList(),
                    catalog.settings(), sync.pendingCount(), sync.jobs(), sync.conflictCount(),
                    if (canWrite) admin.ticketTemplates() else emptyList(),
                )
            }.fold(
                { data -> if (!stale(seq)) update { it.copy(users = data.users, categories = data.categories, workGroups = data.groups, ticketTemplates = data.tickets.associateBy { t -> t.groupId }, settings = data.settings, pendingSync = data.pending, jobs = data.jobs, conflicts = data.conflicts, loaded = true, error = "") } },
                { error -> if (!stale(seq)) update { it.copy(loaded = true, error = message(error, "Gagal memuat setting.")) } },
            )
        }
    }

    /** An older response must not overwrite a newer one. */
    private fun stale(seq: Long) = seq != loadSeq

    fun section(value: SettingsSection) { if (value in state.sections) update { it.copy(section = value, formError = "") } }

    /** Shell connection chip drives the offline card and blocks a pointless push. */
    fun online(value: Boolean) { if (state.online != value) update { it.copy(online = value) } }

    fun syncNow() {
        if (!state.online) return update { it.copy(message = "Masih offline. Data dipertahankan.") }
        if (!claim({ it.syncing }, { it.copy(syncing = true, message = "") })) return
        background {
            runCatching { sync.push(); Triple(sync.pendingCount(), sync.jobs(), sync.conflictCount()) }.fold(
                { (pending, jobs, conflicts) -> update { it.copy(syncing = false, pendingSync = pending, jobs = jobs, conflicts = conflicts, message = if (conflicts > 0) "Sinkronisasi selesai; konflik tetap ditangani admin." else "Sinkronisasi selesai.") } },
                { error -> update { it.copy(syncing = false, message = message(error, "Sinkronisasi gagal.")) } },
            )
        }
    }

    /** FR97: paper note with a unique number, kept for matching; never becomes a valid sale by itself. */
    fun savePaper(code: String, amountText: String, method: String, time: String, note: String) {
        PaperRules.error(code, amountText, note, time)?.let { return reject(it) }
        if (!claim({ it.saving }, { it.copy(saving = true, formError = "", message = "") })) return
        val amount = com.thekujie.pos.domain.ClosingRules.parse(amountText) ?: 0L
        val key = "paper:${code.trim().lowercase()}:$amount:$method:$time:${note.trim()}"
        val noteId = synchronized(actionIds) { actionIds.getOrPut(key) { ids.next() } }
        background {
            runCatching { sync.recordPaper(noteId, code, amount, method, time.trim(), note.trim()) }.fold(
                {
                    synchronized(actionIds) { actionIds.remove(key) }
                    update { it.copy(saving = false, done = it.done + 1, message = "Catatan disimpan untuk pencocokan; belum menjadi transaksi sah.") }
                    load()
                },
                { e -> update { it.copy(saving = false, formError = message(e, "Gagal menyimpan catatan.")) } },
            )
        }
    }

    fun clearMessage() = update { it.copy(message = "") }
    fun clearFormError() = update { it.copy(formError = "") }

    // ---------- admin writes

    /** [id] null creates. The username and password are only used on create. */
    fun saveUser(id: String?, username: String, name: String, role: StaffRole, password: String) {
        val user = username.trim(); val clean = name.trim()
        SettingsRules.userError(id == null, clean, user, password)?.let { return reject(it) }
        write("user:${id ?: user}:$clean:$role", "Tidak dapat menyimpan user.", if (id == null) "User ditambahkan." else "User disimpan.") { actionId ->
            // The action id doubles as user_id: a retried create is then the server's idempotent duplicate, not a second user.
            if (id == null) admin.createUser(actionId, user, clean, role, password) else admin.updateUser(id, clean, role, null)
        }
    }

    fun setUserActive(user: ManagedUser, active: Boolean) =
        write("active:${user.id}:$active", "Tidak dapat mengubah status user.", if (active) "User diaktifkan." else "User dinonaktifkan.", dialog = false) { _ ->
            admin.updateUser(user.id, null, null, active)
        }

    fun resetPassword(user: ManagedUser, password: String, repeat: String) {
        SettingsRules.passwordError(password)?.let { return reject(it) }
        if (password != repeat) return reject("Kata sandi pada kedua kolom harus sama.")
        write("reset:${user.id}", "Tidak dapat mengatur ulang kata sandi.", "Kata sandi diatur ulang.") { _ -> admin.resetPassword(user.id, password) }
    }

    /** [row] null creates. Only [SettingsSection.CATEGORIES] and [SettingsSection.WORK_GROUPS] apply. */
    fun saveMaster(section: SettingsSection, row: MasterRow?, name: String) {
        val clean = name.trim()
        val label = if (section == SettingsSection.CATEGORIES) "kategori" else "group"
        SettingsRules.nameError(clean, label)?.let { return reject(it) }
        val rows = rowsOf(section)
        if (rows.any { it.id != row?.id && it.name.equals(clean, ignoreCase = true) }) return reject("Nama $label sudah ada.")
        val next = row?.copy(name = clean) ?: MasterRow(
            SettingsRules.slug(clean, rows.map { it.id }.toSet(), label), clean, true, 0,
            (rows.maxOfOrNull { it.displayOrder } ?: 0) + 1,
        )
        writeMaster(section, next, "master:${next.id}:$clean:${next.version}", if (row == null) "${label.replaceFirstChar(Char::uppercase)} ditambahkan." else "Perubahan disimpan.", dialog = true)
    }

    fun setMasterActive(section: SettingsSection, row: MasterRow, active: Boolean) =
        writeMaster(section, row.copy(active = active), "active:${row.id}:$active:${row.version}", if (active) "Diaktifkan." else "Dinonaktifkan.", dialog = false)

    /** Group ticket header/footer. Sent with the revision the form was read at (0 when never synced); stale -> reload like any master write. */
    fun saveTicket(groupId: String, titleRaw: String, footerRaw: String) {
        val title = TicketRules.clean(titleRaw); val footer = TicketRules.clean(footerRaw)
        TicketRules.error(title, footer)?.let { return reject(it) }
        val base = state.ticketTemplates[groupId]
        write("ticket:$groupId:$title:$footer:${base?.revision ?: 0}", "Tidak dapat menyimpan tiket.", "Template tiket disimpan.") { actionId ->
            admin.saveTicketTemplate(actionId, TicketTemplate(groupId, title, footer, base?.revision ?: 0), base?.revision ?: 0)
        }
    }

    fun saveRounding(mode: String, multipleRp: Long, takeawayFeeRp: Long) {
        if (mode !in setOf("none", "up", "down")) return reject("Pilih aturan pembulatan.")
        if (mode != "none" && multipleRp <= 0) return reject("Isi kelipatan lebih dari 0.")
        if (takeawayFeeRp < 0) return reject("Biaya bungkus tidak boleh negatif.")
        val multiple = if (mode == "none") 0 else multipleRp
        write("rounding:$mode:$multiple:$takeawayFeeRp", "Tidak dapat menyimpan pembulatan.", "Pembulatan disimpan.") { actionId ->
            admin.updateRounding(actionId, mode, multiple, takeawayFeeRp)
        }
    }

    private fun rowsOf(section: SettingsSection) = if (section == SettingsSection.CATEGORIES) state.categories else state.workGroups

    private fun writeMaster(section: SettingsSection, row: MasterRow, key: String, ok: String, dialog: Boolean) =
        write("$section:$key", "Tidak dapat menyimpan perubahan.", ok, dialog) { actionId ->
            if (section == SettingsSection.CATEGORIES) admin.saveCategory(actionId, row) else admin.saveWorkGroup(actionId, row)
        }

    private fun reject(text: String) = update { it.copy(formError = text) }

    private fun write(key: String, fallback: String, ok: String, dialog: Boolean = true, call: (String) -> Unit) {
        if (!canWrite) return reject("Hanya admin dapat mengubah bagian ini.")
        if (!claim({ it.saving }, { it.copy(saving = true, formError = "", message = "") })) return
        val actionId = synchronized(actionIds) { actionIds.getOrPut(key) { ids.next() } }
        background {
            runCatching { call(actionId) }.fold(
                {
                    synchronized(actionIds) { actionIds.remove(key) }
                    update { it.copy(saving = false, done = it.done + 1, message = ok) }
                    load()
                },
                { error ->
                    val text = message(error, fallback)
                    if (error is VersionConflict) {
                        synchronized(actionIds) { actionIds.remove(key) }
                        update { it.copy(saving = false, done = it.done + 1, message = "Data sudah berubah di perangkat lain. Data dimuat ulang, ulangi perubahan.") }
                        load()
                    } else if (dialog) update { it.copy(saving = false, formError = text) }
                    else update { it.copy(saving = false, message = text) }
                },
            )
        }
    }
}

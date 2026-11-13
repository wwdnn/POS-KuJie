package com.thekujie.pos.application

import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.ManagedUser
import com.thekujie.pos.domain.MasterRow
import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.PosSettings
import com.thekujie.pos.domain.StaffRole
import com.thekujie.pos.domain.VersionConflict
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

private class SettingsCatalog : CatalogRepository {
    override fun catalog() = Catalog(listOf(MenuCategory("drink", "Minuman")), emptyList(), emptyList())
    override fun settings() = PosSettings("up", 500, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean) = true
}

private class SettingsSync(var pending: Int = 2, var fail: Boolean = false) : SyncRepository {
    var pushes = 0
    override fun pull() = 0
    override fun push() { pushes++; if (fail) error("offline") else pending = 0 }
    override fun pendingCount() = pending
}

private class FakeAdmin : SettingsAdminRepository {
    var users = mutableListOf(ManagedUser("u1", "admin", "Admin", StaffRole.ADMIN, true), ManagedUser("u2", "dinda", "Dinda", StaffRole.KASIR, true))
    var categories = listOf(MasterRow("drink", "Minuman", true, 3, 1), MasterRow("food", "Makanan", false, 1, 2))
    var groups = listOf(MasterRow("bar", "Bar", true, 2))
    var failure: Throwable? = null
    val calls = mutableListOf<String>()
    val actionIds = mutableListOf<String>()
    private fun run(call: String) { calls += call; failure?.let { throw it } }
    override fun users() = users.toList()
    override fun createUser(id: String, username: String, name: String, role: StaffRole, password: String) = run("create:$id:$username:$name:$role")
    override fun updateUser(id: String, name: String?, role: StaffRole?, active: Boolean?) = run("update:$id:$name:$role:$active")
    override fun resetPassword(id: String, password: String) = run("reset:$id")
    override fun categories() = categories
    override fun workGroups() = groups
    override fun saveCategory(actionId: String, row: MasterRow) { actionIds += actionId; run("cat:${row.id}:${row.name}:${row.active}:v${row.version}:o${row.displayOrder}") }
    override fun saveWorkGroup(actionId: String, row: MasterRow) { actionIds += actionId; run("grp:${row.id}:${row.name}:${row.active}:v${row.version}") }
    var templates = listOf(com.thekujie.pos.domain.TicketTemplate("bar", "Bar", "", 2))
    override fun ticketTemplates() = templates
    override fun saveTicketTemplate(actionId: String, template: com.thekujie.pos.domain.TicketTemplate, expectedRevision: Long) { actionIds += actionId; run("tpl:${template.groupId}:${template.title}:${template.footer}:r$expectedRevision") }
    override fun updateRounding(actionId: String, mode: String, multipleRp: Long, takeawayFeeRp: Long) { actionIds += actionId; run("round:$mode:$multipleRp:$takeawayFeeRp") }
}

class SettingsControllerTest {
    private var seq = 0
    private fun controller(admin: Boolean, repo: FakeAdmin = FakeAdmin(), sync: SettingsSync = SettingsSync(), catalog: CatalogRepository = SettingsCatalog()) =
        SettingsController(catalog, sync, repo, admin, ids = IdGenerator { "id-${++seq}" }).also { it.load() }

    @Test fun adminLoadsEverythingInactiveIncluded() {
        val c = controller(true)
        assertTrue(c.state.loaded)
        assertEquals(2, c.state.users.size)
        assertEquals(listOf("drink", "food"), c.state.categories.map { it.id })
        assertFalse(c.state.categories[1].active)
        assertEquals(listOf("bar"), c.state.workGroups.map { it.id })
        assertEquals(500, c.state.settings?.roundingMultipleRp)
        assertEquals(2, c.state.pendingSync)
        assertEquals(SettingsSection.entries, c.state.sections)
        assertEquals(SettingsSection.USERS, c.state.section)
    }

    @Test fun cashierSeesOnlyPermittedSectionsAndNeverCallsAdminEndpoints() {
        val repo = FakeAdmin().also { it.failure = IllegalStateException("403") }
        val c = controller(false, repo)
        assertEquals(listOf(SettingsSection.ROUNDING, SettingsSection.TABLE_QR, SettingsSection.QRIS, SettingsSection.RECEIPT, SettingsSection.PRINTER, SettingsSection.SYNC), c.state.sections)
        assertEquals(SettingsSection.ROUNDING, c.state.section)
        assertTrue(c.state.loaded); assertEquals("", c.state.error)
        assertTrue(c.state.users.isEmpty() && c.state.categories.isEmpty())
        c.section(SettingsSection.USERS)
        assertEquals(SettingsSection.ROUNDING, c.state.section)
        c.saveRounding("up", 500, 2000); c.saveUser(null, "dinda2", "Dinda", StaffRole.KASIR, "rahasia123")
        c.setUserActive(ManagedUser("u2", "dinda", "Dinda", StaffRole.KASIR, true), false)
        assertTrue(repo.calls.isEmpty())
        assertEquals("Hanya admin dapat mengubah bagian ini.", c.state.formError)
    }

    @Test fun failedLoadShowsErrorState() {
        val catalog = object : CatalogRepository {
            override fun catalog(): Catalog = error("server mati")
            override fun settings(): PosSettings = error("server mati")
            override fun setAvailable(entry: MenuEntry, available: Boolean) = false
        }
        assertEquals("server mati", controller(false, catalog = catalog).state.error)
    }

    @Test fun syncNowPushesAndUpdatesPending() {
        val sync = SettingsSync()
        val c = controller(false, sync = sync)
        c.section(SettingsSection.SYNC); c.syncNow()
        assertEquals(1, sync.pushes); assertEquals(0, c.state.pendingSync); assertFalse(c.state.syncing)
    }

    @Test fun userValidationBlocksBeforeNetwork() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveUser(null, "dinda2", " ", StaffRole.KASIR, "rahasia123"); assertEquals("Isi nama lengkap.", c.state.formError)
        c.saveUser(null, "Din da", "Dinda", StaffRole.KASIR, "rahasia123"); assertTrue(c.state.formError.startsWith("Username"))
        c.saveUser(null, "dinda2", "Dinda", StaffRole.KASIR, "pendek"); assertEquals("Kata sandi 8 sampai 72 karakter.", c.state.formError)
        c.resetPassword(repo.users[1], "rahasia123", "beda1234"); assertEquals("Kata sandi pada kedua kolom harus sama.", c.state.formError)
        assertTrue(repo.calls.isEmpty())
    }

    @Test fun createAndEditUserCloseFormAndReload() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveUser(null, "dinda2", "Dinda Dua", StaffRole.ADMIN, "rahasia123")
        assertEquals("create:id-1:dinda2:Dinda Dua:ADMIN", repo.calls.last()); assertEquals(1, c.state.done); assertEquals("User ditambahkan.", c.state.message)
        c.saveUser("u2", "dinda", "Dinda B", StaffRole.KASIR, "")
        assertEquals("update:u2:Dinda B:KASIR:null", repo.calls.last()); assertEquals(2, c.state.done)
    }

    @Test fun selfDeactivationRefusedByServerShowsMessage() {
        val repo = FakeAdmin().also { it.failure = IllegalStateException("Admin tidak dapat menonaktifkan atau menurunkan dirinya sendiri.") }
        val c = controller(true, repo)
        c.setUserActive(repo.users[0], false)
        assertEquals("Admin tidak dapat menonaktifkan atau menurunkan dirinya sendiri.", c.state.message)
        assertFalse(c.state.saving); assertEquals(0, c.state.done)
        c.saveUser("u1", "admin", "Admin", StaffRole.KASIR, "")
        assertEquals("Admin tidak dapat menonaktifkan atau menurunkan dirinya sendiri.", c.state.formError)
    }

    @Test fun categoryCreateUsesSlugVersionZeroAndNextOrder() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveMaster(SettingsSection.CATEGORIES, null, " Dessert Manis ")
        assertEquals("cat:dessert-manis:Dessert Manis:true:v0:o3", repo.calls.last())
        c.saveMaster(SettingsSection.CATEGORIES, null, "minuman"); assertEquals("Nama kategori sudah ada.", c.state.formError)
        c.saveMaster(SettingsSection.WORK_GROUPS, null, ""); assertEquals("Isi nama group.", c.state.formError)
    }

    @Test fun editAndDeactivateQuoteTheVersionTheEditorRead() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveMaster(SettingsSection.CATEGORIES, c.state.categories[0], "Minuman Dingin")
        assertEquals("cat:drink:Minuman Dingin:true:v3:o1", repo.calls.last())
        c.setMasterActive(SettingsSection.WORK_GROUPS, c.state.workGroups[0], false)
        assertEquals("grp:bar:Bar:false:v2", repo.calls.last())
        c.setMasterActive(SettingsSection.CATEGORIES, c.state.categories[1], true)
        assertEquals("cat:food:Makanan:true:v1:o2", repo.calls.last())
    }

    @Test fun versionConflictReloadsAndAsksToRepeat() {
        val repo = FakeAdmin().also { it.failure = VersionConflict("Data berubah") }
        val c = controller(true, repo)
        c.saveMaster(SettingsSection.CATEGORIES, c.state.categories[0], "Baru")
        assertEquals(1, c.state.done); assertFalse(c.state.saving)
        assertTrue(c.state.message.contains("dimuat ulang"))
    }

    @Test fun retryAfterFailureReusesActionIdThenFreshOneAfterSuccess() {
        val repo = FakeAdmin().also { it.failure = IllegalStateException("Jaringan bermasalah.") }
        val c = controller(true, repo)
        c.saveRounding("up", 500, 2000); c.saveRounding("up", 500, 2000)
        assertEquals(repo.actionIds[0], repo.actionIds[1])
        assertEquals("Jaringan bermasalah.", c.state.formError)
        repo.failure = null; c.saveRounding("up", 500, 2000); c.saveRounding("up", 500, 2000)
        assertEquals(repo.actionIds[1], repo.actionIds[2]); assertTrue(repo.actionIds[3] != repo.actionIds[2])
    }

    @Test fun roundingValidationAndNoneClearsMultiple() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveRounding("up", 0, 2000); assertEquals("Isi kelipatan lebih dari 0.", c.state.formError)
        c.saveRounding("sideways", 500, 2000); assertEquals("Pilih aturan pembulatan.", c.state.formError)
        c.saveRounding("up", 500, -1); assertEquals("Biaya bungkus tidak boleh negatif.", c.state.formError)
        assertTrue(repo.calls.isEmpty())
        c.saveRounding("none", 500, 1000); assertEquals("round:none:0:1000", repo.calls.last())
    }

    @Test fun resetPasswordCallsServerWhenValid() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.resetPassword(repo.users[1], "rahasia123", "rahasia123")
        assertEquals("reset:u2", repo.calls.last()); assertEquals("Kata sandi diatur ulang.", c.state.message)
    }

    @Test fun ticketSaveSendsRevisionAndTrimmedText() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveTicket("bar", "  BAR  ", " hai ")
        assertEquals(listOf("tpl:bar:BAR:hai:r2"), repo.calls)
    }

    @Test fun ticketInvalidNeverHitsNetworkAndStaleReloads() {
        val repo = FakeAdmin(); val c = controller(true, repo)
        c.saveTicket("bar", "", ""); assertTrue(repo.calls.isEmpty()); assertTrue(c.state.formError.isNotEmpty())
        repo.failure = VersionConflict("x"); c.saveTicket("bar", "Baru", "")
        assertTrue(c.state.message.contains("dimuat ulang"))
    }

    @Test fun cashierCannotSaveTicket() {
        val repo = FakeAdmin(); val c = controller(false, repo)
        c.saveTicket("bar", "X", ""); assertTrue(repo.calls.isEmpty())
    }
}

package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private fun entry(id: String, name: String, cat: String, ok: Boolean = true) = MenuEntry(id, name, 10000, cat, "", emptyList(), ok, "bar", 1)

private class MenuCatalogs(var sent: Boolean = true) : CatalogRepository {
    val items = listOf("a" to "Kopi A", "b" to "Kopi B", "c" to "Nasi", "d" to "Teh", "e" to "Roti").mapIndexed { i, (id, n) -> entry(id, n, if (i < 2) "k" else "m", id != "b") }
    val calls = mutableListOf<String>()
    override fun catalog() = Catalog(listOf(MenuCategory("k", "Kopi"), MenuCategory("m", "Makanan")), items, emptyList())
    override fun settings() = PosSettings("up", 1000, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean): Boolean { calls += "${entry.id}:$available:${entry.version}"; return sent }
}

private class FakeMenuAdmin(val fail: Exception? = null) : MenuAdminRepository {
    val calls = mutableListOf<String>()
    override fun load() = AdminCatalog(Catalog(listOf(MenuCategory("k", "Kopi")), listOf(entry("a", "Kopi A", "k"), entry("x", "Lama", "k").copy(active = false)), emptyList()), listOf(MasterRow("bar", "Bar", true, 1)))
    override fun saveMenu(actionId: String, draft: MenuDraft) { calls += "menu:${draft.name}:${draft.version}"; fail?.let { throw it } }
    override fun setActive(actionId: String, entry: MenuEntry, active: Boolean) { calls += "active:${entry.id}:$active:${entry.version}"; fail?.let { throw it } }
    override fun saveGroup(actionId: String, draft: GroupDraft) { calls += "group:${draft.name}"; fail?.let { throw it } }
    override fun copyGroup(actionId: String, sourceId: String, newId: String, name: String) { calls += "copy:$sourceId:$name" }
    override fun upload(photo: PickedPhoto) = UploadedPhoto("m1", "/t.jpg")
}

private class MenuSync(val waiting: Int = 0) : SyncRepository { override fun pull() = 0; override fun push() {}; override fun pendingCount() = waiting }

class MenuControllerTest {
    private fun controller(c: MenuCatalogs) = MenuController(c, MenuSync(if (c.sent) 0 else 1), true).also { it.load() }

    @Test fun filtersCategoriesSearchAndPages() {
        val m = controller(MenuCatalogs())
        assertEquals(MenuCounts(5, 1, 0), m.state.counts)
        assertEquals(4, m.state.shown.size); assertEquals(2, m.state.pages)
        m.page(1); assertEquals(1, m.state.shown.size)
        m.filter(MenuFilter.SOLD); assertEquals(listOf("Kopi B"), m.state.shown.map { it.name }); assertEquals(0, m.state.page)
        m.filter(MenuFilter.ACTIVE); m.category("k"); assertEquals(2, m.state.visible.size)
        m.search("a"); assertEquals(listOf("Kopi A"), m.state.visible.map { it.name })
        m.filter(MenuFilter.INACTIVE); assertTrue(m.state.visible.isEmpty())
    }

    @Test fun toggleShowsAtOnceAndSendsExpectedVersion() {
        val c = MenuCatalogs(); val m = controller(c)
        m.toggle(c.items[0])
        assertEquals(listOf("a:false:1"), c.calls)
    }

    @Test fun toggleKeepsPendingLabelWhenNotSent() {
        val c = MenuCatalogs(sent = false); val m = controller(c)
        m.toggle(c.items[0])
        assertEquals(false, MenuRules.available(c.items[0], m.state.pending))
        assertEquals(2, m.state.counts.sold)
        assertTrue(m.state.message.isNotEmpty())
    }

    private fun admin(a: FakeMenuAdmin) = MenuController(MenuCatalogs(), MenuSync(), true, menuAdmin = a).also { it.load() }

    @Test fun adminSeesInactiveMenus() {
        val m = admin(FakeMenuAdmin())
        assertEquals(MenuCounts(1, 0, 1), m.state.counts)
        m.filter(MenuFilter.INACTIVE); assertEquals(listOf("Lama"), m.state.visible.map { it.name })
    }

    @Test fun deactivateNeedsConfirmAndSendsVersion() {
        val a = FakeMenuAdmin(); val m = admin(a)
        m.askActive(m.state.catalog.items[0]); assertEquals(MenuScreen.CONFIRM, m.state.screen); assertTrue(a.calls.isEmpty())
        m.confirmActive(); assertEquals(listOf("active:a:false:1"), a.calls); assertEquals(MenuScreen.NONE, m.state.screen)
    }

    @Test fun staleVersionReloadsWithMessage() {
        val m = admin(FakeMenuAdmin(VersionConflict("x")))
        m.askActive(m.state.catalog.items[0]); m.confirmActive()
        assertEquals("Data sudah berubah di perangkat lain. Data dimuat ulang, ulangi perubahan.", m.state.message)
    }

    @Test fun invalidDraftsNeverLeave() {
        val a = FakeMenuAdmin(); val m = admin(a)
        m.newMenu(); m.saveMenu(m.menuDraft!!); assertEquals("Lengkapi nama, harga, kategori, dan pengerjaan.", m.state.formError)
        m.saveMenu(m.menuDraft!!.copy(name = "kopi a", priceRp = 5000, categoryId = "k", workGroupId = "bar")); assertEquals("Nama menu sudah digunakan.", m.state.formError)
        m.newGroup(); m.saveGroup(m.groupDraft!!.copy(name = "G", options = listOf(OptionDraft("1", "A", 0)), min = 1, max = 1, required = false))
        assertEquals("Periksa minimal/maksimal. Opsional: minimal 0. Wajib: minimal 1.", m.state.formError)
        assertTrue(a.calls.isEmpty())
        m.saveMenu(m.menuDraft!!.copy(name = "Baru", priceRp = 5000, categoryId = "k", workGroupId = "bar")); assertEquals(listOf("menu:Baru:0"), a.calls)
    }

    @Test fun limitsAndPhotoRules() {
        assertEquals(null, MenuAdminRules.photoError("image/png", 500 * 1024))
        assertEquals("Gunakan JPG, PNG, atau WebP maksimal 500 KB.", MenuAdminRules.photoError("image/gif", 10))
        assertEquals("Gunakan JPG, PNG, atau WebP maksimal 500 KB.", MenuAdminRules.photoError("image/png", 500 * 1024 + 1))
        val many = MenuAdminRules.blankGroup("g", "o").copy(name = "G", options = (1..21).map { OptionDraft("$it", "n$it", 0) }, max = 1)
        assertEquals("Satu grup maksimal 20 pilihan.", MenuAdminRules.groupError(many))
        assertEquals("Pilih 1–3", MenuAdminRules.ruleHint(1, 3)); assertEquals("Boleh dilewati · maks 2", MenuAdminRules.ruleHint(0, 2))
    }
}

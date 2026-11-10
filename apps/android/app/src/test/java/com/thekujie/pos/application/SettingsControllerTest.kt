package com.thekujie.pos.application

import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.PosSettings
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

private class SettingsCatalog : CatalogRepository {
    override fun catalog() = Catalog(
        listOf(MenuCategory("drink", "Minuman"), MenuCategory("food", "Makanan")),
        listOf(MenuEntry("coffee", "Kopi", 18000, "drink", workGroupId = "bar")),
        emptyList(),
    )
    override fun settings() = PosSettings("nearest", 500, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean) = true
}

private class SettingsSync(var pending: Int = 2, var fail: Boolean = false) : SyncRepository {
    var pushes = 0
    override fun pull() = 0
    override fun push() { pushes++; if (fail) error("offline") else pending = 0 }
    override fun pendingCount() = pending
}

class SettingsControllerTest {
    @Test fun loadUsesCatalogSettingsAndPendingData() {
        val controller = SettingsController(SettingsCatalog(), SettingsSync())
        controller.load()
        assertTrue(controller.state.loaded)
        assertEquals(listOf("Minuman", "Makanan"), controller.state.categories.map { it.name })
        assertEquals(listOf("bar"), controller.state.workGroups)
        assertEquals(500, controller.state.settings?.roundingMultipleRp)
        assertEquals(2, controller.state.pendingSync)
    }

    @Test fun sectionAndSyncNowUpdateState() {
        val sync = SettingsSync()
        val controller = SettingsController(SettingsCatalog(), sync)
        controller.load(); controller.section(SettingsSection.SYNC); controller.syncNow()
        assertEquals(SettingsSection.SYNC, controller.state.section)
        assertEquals(1, sync.pushes)
        assertEquals(0, controller.state.pendingSync)
        assertFalse(controller.state.syncing)
    }

    @Test fun failedLoadShowsErrorState() {
        val catalog = object : CatalogRepository {
            override fun catalog(): Catalog = error("server mati")
            override fun settings(): PosSettings = error("server mati")
            override fun setAvailable(entry: MenuEntry, available: Boolean) = false
        }
        val controller = SettingsController(catalog, SettingsSync())
        controller.load()
        assertEquals("server mati", controller.state.error)
    }
}

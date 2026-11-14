package com.thekujie.pos.application

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

/** Offline: work queues locally, no push. Back online: one push drains the queue. Same state is never re-emitted (view skips the render). */
class OfflineQueueTest {
    private class Outbox : SyncRepository {
        val queue = mutableListOf<String>(); var pushes = 0; var sent = 0
        override fun pull() = 0
        override fun push() { pushes++; sent += queue.size; queue.clear() }
        override fun pendingCount() = queue.size
        override fun recordPaper(noteId: String, code: String, amountRp: Long, method: String, time: String, note: String) { queue += code }
    }

    private fun controller(repo: SyncRepository) = SettingsController(
        object : CatalogRepository { override fun catalog() = error("x"); override fun settings() = error("x"); override fun setAvailable(entry: com.thekujie.pos.domain.MenuEntry, available: Boolean) = false },
        repo, java.lang.reflect.Proxy.newProxyInstance(SettingsAdminRepository::class.java.classLoader, arrayOf(SettingsAdminRepository::class.java)) { _, _, _ -> error("unused") } as SettingsAdminRepository, false)

    @Test fun queuesOfflineThenPushesOnce() {
        val repo = Outbox(); val c = controller(repo)
        c.online(false)
        c.savePaper("K1", "1000", "Tunai", "10:00", "kopi"); c.savePaper("K2", "2000", "Tunai", "10:05", "teh")
        c.syncNow()
        assertEquals(0, repo.pushes); assertEquals(2, repo.pendingCount())
        c.online(true); c.syncNow()
        assertEquals(1, repo.pushes); assertEquals(2, repo.sent); assertEquals(0, repo.pendingCount())
        assertFalse(c.state.syncing)
    }

    @Test fun unchangedOnlineValueEmitsNothing() {
        val c = controller(Outbox()); var emits = 0
        c.onState = { emits++ }
        c.online(true); c.online(true)
        assertEquals(0, emits)
        c.online(false); c.online(false)
        assertEquals(1, emits)
    }
}

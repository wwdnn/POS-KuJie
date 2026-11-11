package com.thekujie.pos.application

import com.thekujie.pos.data.syncJobOf
import com.thekujie.pos.domain.PaperRules
import com.thekujie.pos.domain.SyncJobStatus
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class SyncParityTest {
    @Test fun paperRules() {
        assertEquals("Lengkapi nomor, nominal, dan rincian.", PaperRules.error("", "1000", "x", "10:00"))
        assertEquals("Lengkapi nomor, nominal, dan rincian.", PaperRules.error("K1", "0", "x", "10:00"))
        assertEquals("Isi waktu kejadian dengan format JJ:MM.", PaperRules.error("K1", "1000", "x", "25:00"))
        assertNull(PaperRules.error("K1", "1.000", "x", "09:30"))
    }

    @Test fun paperNoteStaysConflictAfterArchive() {
        val j = syncJobOf("emergency.match_note", """{"paper_code":"KERTAS-01","amount_rp":55000}""", "archived")
        assertEquals(SyncJobStatus.CONFLICT, j.status); assertEquals("KERTAS-01", j.ref); assertEquals(55000L, j.amountRp)
        assertEquals(SyncJobStatus.WAITING, syncJobOf("cash.record_movement", """{"purpose":"es batu","amount_rp":1}""", "pending").status)
        assertEquals(SyncJobStatus.DONE, syncJobOf("order.record_cash_sale", """{"order_id":"o1"}""", "archived").status)
        assertEquals(SyncJobStatus.CONFLICT, syncJobOf("menu.set_availability", "{}", "conflict").status)
    }

    @Test fun offlineSyncKeepsDataAndPaperSaves() {
        val repo = object : SyncRepository {
            var pushes = 0; val papers = mutableListOf<String>()
            override fun pull() = 0
            override fun push() { pushes++ }
            override fun pendingCount() = 0
            override fun recordPaper(noteId: String, code: String, amountRp: Long, method: String, time: String, note: String) { papers += code }
        }
        val c = SettingsController(object : CatalogRepository { override fun catalog() = error("x"); override fun settings() = error("x"); override fun setAvailable(entry: com.thekujie.pos.domain.MenuEntry, available: Boolean) = false },
            repo, object : SettingsAdminRepository by throwing() {}, false)
        c.online(false); c.syncNow()
        assertEquals(0, repo.pushes); assertEquals("Masih offline. Data dipertahankan.", c.state.message)
        c.savePaper("", "1000", "Tunai", "10:00", "x"); assertEquals("Lengkapi nomor, nominal, dan rincian.", c.state.formError)
        c.savePaper("K1", "1000", "Tunai", "10:00", "x"); assertEquals(listOf("K1"), repo.papers)
    }
}

@Suppress("UNCHECKED_CAST")
private fun throwing(): SettingsAdminRepository = java.lang.reflect.Proxy.newProxyInstance(
    SettingsAdminRepository::class.java.classLoader, arrayOf(SettingsAdminRepository::class.java),
) { _, _, _ -> error("unused") } as SettingsAdminRepository

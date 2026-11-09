package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import java.time.OffsetDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private fun move(id: String, acc: String, dir: String, kind: String, session: String, at: String) =
    CashMove(id, acc, session, dir, 10000, kind, "r-$id", "ani", "cashier", OffsetDateTime.parse(at))

private class Book : CashBookRepository {
    val calls = mutableListOf<String>()
    var sent = true
    var fail = false
    override fun places() = listOf(CashPlace("cafe", "Kas Kafe", 0), CashPlace("drawer", "Laci Kasir", 100000))
    override fun moves() = listOf(
        move("1", "drawer", "in", "payment_cash", "s1", "2026-11-09T08:00:00+07:00"),
        move("2", "drawer", "out", "manual", "s1", "2026-11-09T09:00:00+07:00"),
        move("3", "cafe", "in", "transfer", "s0", "2026-11-08T09:00:00+07:00"),
    )
    override fun record(accountId: String, direction: String, amountRp: Long, reason: String): Boolean { calls += "rec:$accountId:$direction:$amountRp"; return sent }
    override fun transfer(sourceId: String, destId: String, amountRp: Long, reason: String) { if (fail) error("offline"); calls += "tr:$sourceId:$destId:$amountRp" }
    override fun count(accountId: String, physicalRp: Long, note: String) { calls += "count:$accountId:$physicalRp" }
}

private class NoSync : SyncRepository { override fun pull() = 0; override fun push() {}; override fun pendingCount() = 0 }
private class Sess : SessionRepository {
    override fun current() = SessionInfo("s1", SessionStatus.AKTIF, 0, null)
    override fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome = error("unused")
    override fun stopOrders(actionId: String): String? = null
}

class CashControllerTest {
    private fun controller(b: Book = Book()) = CashController(b, Sess(), NoSync()).also { it.load() }

    @Test fun ledgerFiltersBySessionKindPlaceAndSearch() {
        val c = controller()
        assertEquals(listOf("2", "1"), c.state.visible.map { it.id })
        c.scope(false); assertEquals(3, c.state.visible.size)
        c.kind(CashKind.TRANSFER); assertEquals(listOf("3"), c.state.visible.map { it.id })
        c.kind(CashKind.ALL); c.account("cafe"); assertEquals(listOf("3"), c.state.visible.map { it.id })
        c.account("cafe"); c.search("R-2"); assertEquals(listOf("2"), c.state.visible.map { it.id })
    }

    @Test fun recordNeedsAmountPurposeAndBalance() {
        val b = Book(); val c = controller(b)
        c.submit("out", "drawer", "", null, "x"); assertTrue(c.state.error.isNotEmpty())
        c.submit("out", "drawer", "", 200000, "x"); assertTrue(c.state.error.isNotEmpty())
        assertTrue(b.calls.isEmpty())
        c.submit("out", "drawer", "", 5000, "x"); assertEquals(listOf("rec:drawer:out:5000"), b.calls); assertEquals(1, c.state.done)
    }

    @Test fun offlineRecordKeepsNoticeAndTransferNeedsOtherPlace() {
        val b = Book(); b.sent = false; val c = controller(b)
        c.submit("in", "cafe", "", 1000, "x"); assertTrue(c.state.message.startsWith("Tersimpan"))
        c.submit("transfer", "cafe", "cafe", 1000, "x"); assertTrue(c.state.error.isNotEmpty())
        b.fail = true; c.submit("transfer", "drawer", "cafe", 1000, "x"); assertEquals("offline", c.state.error)
    }

    @Test fun amountParsesGroupedDigits() { assertEquals(25000L, CashRules.amount("25.000")); assertEquals(null, CashRules.amount("0")) }
}

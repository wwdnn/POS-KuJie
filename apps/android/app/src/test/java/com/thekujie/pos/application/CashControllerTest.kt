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
    override fun recap(from: String?, to: String?): CashRecap { calls += "recap:$from:$to"; return CashRecap("2026-11-09", "2026-11-09", 0, 10000, 10000, 0, 0, listOf(CashRecapAccount("drawer", "Laci", "drawer", 0, 10000, 10000, 0, null, 0))) }
    override fun createPlace(id: String, name: String, kind: String, openingRp: Long) { if (fail) error("offline"); calls += "place:$name:$kind:$openingRp" }
}

private class NoSync : SyncRepository { override fun pull() = 0; override fun push() {}; override fun pendingCount() = 0 }
private class Sess : SessionRepository {
    override fun current() = SessionInfo("s1", SessionStatus.AKTIF, 0, null)
    override fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome = error("unused")
    override fun setOrdersAccepting(actionId: String, accepting: Boolean): String? = null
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

    @Test fun recapCashierSendsNoDatesAdminValidatesRange() {
        val b = Book(); val c = controller(b)
        c.loadRecap(false, "", ""); assertEquals("recap:null:null", b.calls.last()); assertEquals(10000, c.state.recap?.inRp)
        c.loadRecap(true, "2026-11-10", "2026-11-09"); assertEquals("Tanggal akhir harus sama atau setelah tanggal mulai.", c.state.recapError)
        c.loadRecap(true, "2026-11-01", "2026-11-09"); assertEquals("recap:2026-11-01:2026-11-09", b.calls.last())
    }

    @Test fun createPlaceAllowsZeroOpeningRejectsBlankAndDuplicate() {
        val b = Book(); val c = controller(b)
        c.createPlace("", "bank", "0"); assertEquals("Isi nama dan saldo awal (boleh 0).", c.state.error)
        c.createPlace("kas kafe", "bank", "0"); assertEquals("Tempat uang sudah ada.", c.state.error)
        c.createPlace("BCA", "bank", "0"); assertTrue("place:BCA:bank:0" in b.calls)
    }

    @Test fun summarySplitsFlowFromTransfersAndOpening() {
        val s = CashRules.summary(controller().state.moves)
        assertEquals(10000, s.incomingRp); assertEquals(10000, s.outgoingRp); assertEquals(10000, s.transferRp); assertEquals(listOf(8, 9), s.hours.map { it.hour })
    }

    @Test fun ledgerPagesInChunks() {
        val c = controller(); assertEquals(CashController.PAGE, c.state.shown); c.more(); assertEquals(CashController.PAGE * 2, c.state.shown)
    }

    @Test fun transferTargetDefaultsToCounterpartAndFormRejectsBadTarget() {
        val places = listOf(CashPlace("cafe", "Kas Kafe", 0), CashPlace("drawer", "Laci Kasir", 100000), CashPlace("bank1", "BCA", 0))
        assertEquals("cafe", CashRules.transferTarget(places, "drawer", ""))
        assertEquals("drawer", CashRules.transferTarget(places, "cafe", "cafe"))
        assertEquals("bank1", CashRules.transferTarget(places, "drawer", "bank1"))
        assertEquals("", CashRules.transferTarget(places.take(1), "cafe", ""))
        val c = controller(Book())
        assertEquals("Pilih tempat tujuan.", c.check("transfer", "drawer", "", 1000, "x"))
        assertEquals("Pilih tempat tujuan yang berbeda.", c.check("transfer", "drawer", "drawer", 1000, "x"))
        assertEquals("", c.check("transfer", "drawer", "cafe", 1000, "x"))
    }
}

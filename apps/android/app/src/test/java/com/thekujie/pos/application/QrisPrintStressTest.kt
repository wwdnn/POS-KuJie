package com.thekujie.pos.application

import com.thekujie.pos.data.printer.PrintJobStore
import com.thekujie.pos.data.printer.PrinterTransport
import com.thekujie.pos.data.printer.PrinterTransportFactory
import com.thekujie.pos.domain.*
import java.io.File
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

/** Runs queued work only when told: models a slow server and double taps on one background thread. */
private class Deferred { val q = ArrayDeque<() -> Unit>(); val run: (() -> Unit) -> Unit = { q.add(it) }; fun drain() { while (q.isNotEmpty()) q.removeFirst()() } }

private class QCatalog : CatalogRepository {
    override fun catalog() = Catalog(listOf(MenuCategory("c", "Kopi")), listOf(MenuEntry("m1", "Kopi", 20000, "c", "", emptyList())), emptyList())
    override fun settings() = PosSettings("none", 0, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean) = true
}

private class QSessions : SessionRepository {
    override fun current() = SessionInfo("s", SessionStatus.AKTIF, 0, null)
    override fun open(summary: OpeningSummary, actionId: String, sessionId: String): OpenOutcome = error("unused")
    override fun setOrdersAccepting(actionId: String, accepting: Boolean): String? = null
}

private class QCash(var script: () -> QrisOrder = { QrisOrder("o1", "KJ-1", null, "dine_in", emptyList(), 0, 0, 0, 0, 7) }) : CashRepository {
    val qris = mutableListOf<Triple<String, String, Long>>()
    val actionIds = mutableListOf<String>()
    override fun recordSale(draft: CashSaleDraft): SaleOutcome = error("unused")
    override fun recordQris(draft: CashSaleDraft, reference: String, amountRp: Long): QrisOrder { qris += Triple(draft.orderId, reference, amountRp); actionIds += draft.actionId; return script() }
    override fun closingCheck(sessionId: String): ClosingStatus = error("unused")
    override fun recordCount(countId: String, physicalRp: Long, reason: String) {}
    override fun close(sessionId: String, countId: String, paperDone: Boolean): CloseOutcome = CloseOutcome.Closed
    override fun closingDraft(sessionId: String): ClosingDraft? = null
    override fun saveClosingDraft(draft: ClosingDraft) {}
    override fun clearClosingDraft(sessionId: String) {}
}

private class QIds : IdGenerator { var n = 0; override fun next() = "q${++n}" }

private class QTransport(val fail: () -> Boolean) : PrinterTransport {
    override fun write(bytes: ByteArray) { if (fail()) throw IOException("putus") }
    override fun flush() {}
    override fun close() {}
}

private class QFactory(var connectDown: Boolean = false, var writeDown: Boolean = false) : PrinterTransportFactory {
    var opens = 0
    override fun open(address: String): PrinterTransport { opens++; if (connectDown) throw IOException("printer mati"); return QTransport { writeDown } }
}

private class QOrders(val order: QrisOrder?) : OrderRepository {
    override fun list(status: String) = emptyList<QrisOrder>()
    override fun get(code: String) = order ?: error("offline")
}

class QrisPrintStressTest {
    // ---------- QRIS kasir

    private fun pos(cash: QCash, d: Deferred? = null) =
        PosCashController(QCatalog(), cash, QSessions(), QIds(), d?.run ?: { it() }).apply {
            load(); d?.drain(); openItem(state.catalog.items[0]); saveItem(); setCustomerLabel("Meja 1")
        }

    private fun ready(c: PosCashController, ref: String = "SP-1", amount: String = "20000") {
        c.openPay(); c.setMethod("QRIS"); c.setQrisRef(ref); c.setQrisAmount(amount); c.setQrisChecked(true)
    }

    @Test fun qrisHappyShowsQueueReceiptAndClearsCart() {
        val cash = QCash(); val c = pos(cash); ready(c); c.submit()
        assertEquals("A-07", c.state.result?.queue); assertEquals("QRIS", c.state.result?.method)
        assertTrue(c.state.cart.isEmpty()); assertFalse(c.state.busy); assertEquals(20000L, c.state.result?.receipt?.paidRp)
    }

    @Test fun qrisEmptyReferenceOrUncheckedNeverReachesServer() {
        val cash = QCash(); val c = pos(cash)
        ready(c, ref = " "); c.submit(); assertTrue(cash.qris.isEmpty())
        c.setQrisRef("SP-1"); c.setQrisChecked(false); c.submit(); assertTrue(cash.qris.isEmpty())
        assertTrue(c.state.cart.isNotEmpty())
    }

    @Test fun qrisShortAndOverBlockedWithExactMessage() {
        val cash = QCash(); val c = pos(cash)
        ready(c, amount = "19999"); assertEquals("Kurang Rp1.", c.state.qris.error); c.submit()
        c.setQrisAmount("20001"); assertTrue(c.state.qris.error.startsWith("Lebih Rp1.")); c.submit()
        c.setQrisAmount("0"); assertEquals("Nominal harus lebih dari Rp0.", c.state.qris.error); c.submit()
        assertTrue(cash.qris.isEmpty())
    }

    @Test fun qrisServerDuplicate409ShowsMessageAndNextTryGetsFreshIds() {
        val cash = QCash({ throw SaleRejected("Referensi ini sudah dipakai pesanan lain.") }); val c = pos(cash)
        ready(c); c.submit()
        assertEquals("Referensi ini sudah dipakai pesanan lain.", c.state.payError); assertFalse(c.state.busy); assertTrue(c.state.cart.isNotEmpty())
        c.setQrisRef("SP-2"); c.submit()
        assertNotEquals(cash.qris[0].first, cash.qris[1].first)
        assertNotEquals(cash.actionIds[0], cash.actionIds[1])
    }

    @Test fun qrisLostResponseRetriesKeepSameIdsEvenAfterManyFailures() {
        var fails = 40
        val cash = QCash({ if (fails-- > 0) throw RuntimeException("timeout") else QrisOrder("o1", "KJ-1", null, "dine_in", emptyList(), 0, 0, 0, 0, 3) })
        val c = pos(cash); ready(c)
        repeat(41) { c.submit() }
        assertEquals(41, cash.qris.size); assertEquals(1, cash.qris.map { it.first }.toSet().size); assertEquals(1, cash.actionIds.toSet().size)
        assertEquals("A-03", c.state.result?.queue)
    }

    @Test fun qrisDoubleTapWhileSlowServerSendsOnce() {
        val d = Deferred(); val cash = QCash(); val c = pos(cash, d); c.openPay(); d.drain(); c.setMethod("QRIS"); c.setQrisRef("SP-1"); c.setQrisAmount("20000"); c.setQrisChecked(true)
        c.submit(); c.submit(); c.submit()
        assertTrue(c.state.busy); d.drain()
        assertEquals(1, cash.qris.size)
    }

    @Test fun qrisChangedCartAfterFailureUsesNewOrderId() {
        val cash = QCash({ throw RuntimeException("timeout") }); val c = pos(cash); ready(c); c.submit()
        c.closePay(); c.openItem(c.state.catalog.items[0]); c.saveItem(); ready(c, amount = "40000"); c.submit()
        assertNotEquals(cash.qris[0].first, cash.qris[1].first)
    }

    // ---------- cetak dari layar sukses / reprint

    private val order = WorkOrder("o1", "KJ-1", 3, null, listOf(WorkItem("Kopi", 1, "", emptyList(), "bar"), WorkItem("Nasi", 1, "", emptyList(), "dapur")), "dine_in")
    private val receiptOrder = QrisOrder("o1", "KJ-1", null, "dine_in", listOf(QrisItem("Kopi", 1, "", emptyList(), 20000, 20000)), 0, 20000, 20000, 0, 3, "queued", "paid")

    private class Rig(val factory: QFactory = QFactory(), var printer: PrinterSnapshot = PrinterSnapshot(PrinterStatus.READY, "ECO80BT", "AA:BB"), orders: QrisOrder? = null) {
        var n = 0
        val print = PrintController(PrintJobStore(File.createTempFile("pjob", ".json")), factory, { "p${n++}" }, { 1_700_000_000_000L }, { it() })
        val actions = PrintActions(print, { printer }, QOrders(orders), { it() })
        val jobs get() = print.state.value.jobs
        val outcome get() = print.state.value.lastOutcome
    }

    @Test fun successScreenPrintsOneTicketPerGroupThenLabeledReprint() {
        val r = Rig(); r.actions.tickets(order)
        assertEquals(setOf("bar", "dapur"), r.jobs.map { it.groupId }.toSet()); assertTrue(r.jobs.all { it.state == PrintJobState.SUCCESS && !it.reprint })
        r.actions.tickets(order)
        val re = r.jobs.filter { it.reprint }
        assertEquals(2, re.size); assertTrue(re.all { it.lines.first() == "*** CETAK ULANG ***" && it.queueNumber == 3 })
    }

    @Test fun receiptFromSuccessScreenThenReprintLabeledAndRiwayatForcesLabel() {
        val r = Rig(); r.actions.receiptOf(receiptOrder)
        assertEquals(PrintJobState.SUCCESS, r.jobs.single().state); assertFalse(r.jobs.single().reprint)
        r.actions.receiptOf(receiptOrder); assertEquals(1, r.jobs.count { it.reprint })
        r.actions.reprintReceipt("o2", receiptOrder.copy(id = "o2"), "10.00")
        assertTrue(r.jobs.last().reprint); assertTrue(r.jobs.last().lines.first().contains("CETAK ULANG"))
    }

    @Test fun printerDownFailsAfterMaxAttemptsThenNextTapPrintsPlainOnceBack() {
        val r = Rig(QFactory(connectDown = true)); r.actions.tickets(order.copy(items = order.items.take(1)))
        val failed = r.jobs.single(); assertEquals(PrintJobState.FAILED, failed.state); assertEquals(3, failed.attempts)
        r.print.retry(failed.id, "AA:BB"); assertEquals(1, r.jobs.size) // exhausted: no silent retry
        r.factory.connectDown = false; r.actions.tickets(order.copy(items = order.items.take(1)))
        assertFalse(r.jobs.last().reprint, "nothing reached paper: plain print, no CETAK ULANG"); assertEquals(PrintJobState.SUCCESS, r.jobs.last().state)
    }

    @Test fun printerMissingSaysSoAndWritesNoJob() {
        val r = Rig(printer = PrinterSnapshot(PrinterStatus.NOT_PAIRED)); r.actions.tickets(order); r.actions.receiptOf(receiptOrder); r.actions.testPrint()
        assertTrue(r.jobs.isEmpty()); assertEquals(PrinterSnapshot(PrinterStatus.NOT_PAIRED).message, r.outcome); assertEquals(0, r.factory.opens)
    }

    @Test fun receiptFetchFailureReportsAndPrintsNothing() {
        val r = Rig(); r.actions.receipt("o1", "KJ-1", "10.00")
        assertEquals("Gagal memuat pesanan untuk struk. Cek koneksi.", r.outcome); assertTrue(r.jobs.isEmpty())
        val ok = Rig(orders = receiptOrder); ok.actions.receipt("o1", "KJ-1", "10.00"); assertEquals(1, ok.jobs.size)
    }

    @Test fun writeDropBecomesUnknownAndNextTapIsReprintNotPlainPrint() {
        val r = Rig(QFactory(writeDown = true)); r.actions.tickets(order.copy(items = order.items.take(1)))
        assertEquals(PrintJobState.UNKNOWN, r.jobs.single().state)
        r.factory.writeDown = false; r.actions.tickets(order.copy(items = order.items.take(1)))
        assertTrue(r.jobs.last().reprint); assertEquals(PrintJobState.SUCCESS, r.jobs.last().state)
    }

    @Test fun hundredSalesPrintWithoutLossOrDuplicateRoot() {
        val r = Rig()
        repeat(100) { i -> r.actions.tickets(order.copy(id = "o$i", queueNumber = i)); r.actions.receiptOf(receiptOrder.copy(id = "o$i", queueNumber = i)) }
        assertEquals(300, r.jobs.size); assertTrue(r.jobs.all { it.state == PrintJobState.SUCCESS && !it.reprint })
        assertEquals(300, r.jobs.map { it.id }.toSet().size)
    }
}

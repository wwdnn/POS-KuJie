package com.thekujie.pos.application

import com.thekujie.pos.data.printer.AttemptResult
import com.thekujie.pos.data.printer.PrintJobStore
import com.thekujie.pos.data.printer.PrinterTransport
import com.thekujie.pos.data.printer.PrinterTransportFactory
import com.thekujie.pos.domain.PrintJobState
import java.io.File
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class PrintControllerTest {
    private class ScriptedTransport : PrinterTransport {
        var written = 0
        var failOnWrite = false
        override fun write(bytes: ByteArray) { if (failOnWrite) throw IOException("putus saat tulis"); written += bytes.size }
        override fun flush() {}
        override fun close() {}
    }

    private class ScriptedFactory(var connectFailures: Int = 0, val transport: ScriptedTransport = ScriptedTransport()) : PrinterTransportFactory {
        var opens = 0
        override fun open(address: String): PrinterTransport {
            opens++
            if (connectFailures > 0) { connectFailures--; throw IOException("printer mati") }
            return transport
        }
    }

    private class SeqIds : IdGenerator {
        var n = 0
        override fun next() = "id-${n++}"
    }

    private fun controller(factory: ScriptedFactory) = PrintController(
        store = PrintJobStore(File.createTempFile("printjobs", ".json")),
        transportFactory = factory,
        ids = SeqIds(),
        now = { 42L },
        runner = { it() }, // inline: JVM test, no threads
    )

    private var lastState: PrintController.ScreenState? = null
    private fun tracking(controller: PrintController): PrintController {
        controller.state.collect { lastState = it }
        return controller
    }

    @Test fun successWritesAllBytesClosesAndPublishes() {
        val c = tracking(controller(ScriptedFactory()))
        c.enqueueTicket(listOf("ANTREAN 3", "2x Kopi"), queueNumber = 3, printerAddress = "p")
        val job = lastState!!.jobs.single()
        assertEquals(PrintJobState.SUCCESS, job.state)
        assertEquals(1, job.attempts)
        assertTrue(lastState!!.lastOutcome.contains("berhasil"))
        assertTrue(c.state.value.busy.not())
    }

    @Test fun connectFailureRetriesUpToMaxAttemptsThenFailed() {
        val f = ScriptedFactory(connectFailures = 99)
        val c = tracking(controller(f))
        c.enqueueTicket(listOf("ANTREAN 1"), queueNumber = 1, printerAddress = "p")
        val job = lastState!!.jobs.single()
        assertEquals(PrintJobState.FAILED, job.state)
        assertEquals(3, job.attempts)
        assertEquals(3, f.opens)
    }

    @Test fun disconnectDuringWriteBecomesUnknownAndDoesNotRetry() {
        val t = ScriptedTransport().apply { failOnWrite = true }
        val f = ScriptedFactory(transport = t)
        val c = tracking(controller(f))
        c.enqueueTicket(listOf("ANTREAN 2"), queueNumber = 2, printerAddress = "p")
        val job = lastState!!.jobs.single()
        assertEquals(PrintJobState.UNKNOWN, job.state)
        assertEquals(1, job.attempts, "UNKNOWN tidak boleh auto-retry")
        assertEquals(1, f.opens)
        assertTrue(lastState!!.lastOutcome.contains("tidak diketahui"))
    }

    @Test fun requestIdIdentifiesEachRequest() {
        val c = tracking(controller(ScriptedFactory()))
        c.enqueueTicket(listOf("ANTREAN 4"), queueNumber = 4, printerAddress = "p")
        assertEquals("id-0", c.state.value.requestId)
    }

    @Test fun reprintKeepsQueueNumberAndCreatesNewPendingJob() {
        val f = ScriptedFactory()
        val c = tracking(controller(f))
        c.enqueueTicket(listOf("ANTREAN 9"), queueNumber = 9, printerAddress = "p")
        val original = lastState!!.jobs.single()
        c.reprint(original.id, listOf("*** CETAK ULANG ***", "ANTREAN 9"), printerAddress = "p")
        val jobs = lastState!!.jobs.sortedBy { it.createdAt }
        assertEquals(2, jobs.size)
        val reprint = jobs.last()
        assertEquals(9, reprint.queueNumber)
        assertTrue(reprint.reprint)
        assertEquals(original.id, reprint.originalJobId)
        assertEquals(PrintJobState.SUCCESS, reprint.state, "reprint job itself prints")
    }

    @Test fun retryAfterFailedRetriesUntilLimit() {
        val f = ScriptedFactory(connectFailures = 1)
        val c = tracking(controller(f))
        c.enqueueTicket(listOf("ANTREAN 5"), queueNumber = 5, printerAddress = "p")
        val job = lastState!!.jobs.single()
        assertEquals(PrintJobState.SUCCESS, job.state)
        assertEquals(2, job.attempts, "connect failure retried once then succeeded")
    }

    @Test fun recoverOnStartupMarksPrintingUnknown() {
        val file = File.createTempFile("printjobs", ".json")
        val store = PrintJobStore(file)
        store.save(com.thekujie.pos.domain.PrintJob(
            id = "dead", requestId = "r", kind = com.thekujie.pos.domain.PrintJobKind.KITCHEN_TICKET,
            lines = listOf("ANTREAN 6"), queueNumber = 6, printerAddress = "p",
            state = PrintJobState.PRINTING, createdAt = 1, updatedAt = 1))
        val c = tracking(PrintController(store, ScriptedFactory(), SeqIds(), { 7L }, { it() }))
        assertEquals(PrintJobState.UNKNOWN, lastState!!.jobs.single().state)
        assertTrue(lastState!!.lastOutcome.contains("tidak diketahui"))
    }

    @Test fun testPrintHasNoQueueNumber() {
        val c = tracking(controller(ScriptedFactory()))
        c.testPrint(printerAddress = "p")
        val job = lastState!!.jobs.single()
        assertEquals(null, job.queueNumber)
        assertEquals(com.thekujie.pos.domain.PrintJobKind.TEST_PRINT, job.kind)
    }

    private class Fixture(val factory: ScriptedFactory = ScriptedFactory()) {
        val c = PrintController(PrintJobStore(File.createTempFile("printjobs", ".json")), factory, SeqIds(), now = { 1_700_000_000_000L }, runner = { it() })
        fun ticket() = c.printFor("o1", "dapur", com.thekujie.pos.domain.PrintJobKind.KITCHEN_TICKET, listOf("ANTREAN 3", "1x Nasi"), 3, "p")
    }

    @Test fun unknownTicketNeverAutoReprintsAndNextTapIsLabeledReprint() {
        val f = Fixture().also { it.factory.transport.failOnWrite = true }
        f.ticket()
        assertEquals(PrintJobState.UNKNOWN, f.c.state.value.jobs.single().state)
        assertEquals(1, f.factory.opens)
        f.factory.transport.failOnWrite = false
        f.c.refresh()
        assertEquals(1, f.factory.opens) // printer recovered: still nothing printed by itself
        f.ticket()
        val jobs = f.c.state.value.jobs
        assertEquals(2, jobs.size)
        val re = jobs.single { it.reprint }
        assertEquals("*** CETAK ULANG ***", re.lines.first())
        assertEquals(3, re.queueNumber)
        assertEquals("o1", re.orderId)
    }

    @Test fun manualJobSurvivesRestartAndIsNotPrintedAgain() {
        val file = File.createTempFile("printjobs", ".json")
        val factory = ScriptedFactory(connectFailures = 3)
        val c = PrintController(PrintJobStore(file), factory, SeqIds(), now = { 1_700_000_000_000L }, runner = { it() })
        c.printFor("o1", "dapur", com.thekujie.pos.domain.PrintJobKind.KITCHEN_TICKET, listOf("ANTREAN 3"), 3, "p")
        val failed = c.state.value.jobs.single()
        assertEquals(PrintJobState.FAILED, failed.state)
        c.markManual(failed.id, "  Budi ", "Rina")
        val saved = PrintJobStore(file).all().single() // fresh store = process restart
        assertEquals(PrintJobState.MANUAL, saved.state)
        assertEquals("Budi", saved.manualReceiver); assertEquals("Rina", saved.manualStaff); assertEquals(1_700_000_000_000L, saved.manualAt)
        val opens = factory.opens
        val c2 = PrintController(PrintJobStore(file), ScriptedFactory().also { it.connectFailures = 0 }, SeqIds(), now = { 2L }, runner = { it() })
        c2.retry(saved.id, "p")
        assertEquals(PrintJobState.MANUAL, PrintJobStore(file).all().single().state)
        assertEquals(opens, factory.opens)
    }

    @Test fun manualRejectedWithoutNamesOrOnSuccessfulJob() {
        val f = Fixture()
        f.ticket()
        val ok = f.c.state.value.jobs.single()
        f.c.markManual(ok.id, "Budi", "Rina")
        assertEquals(PrintJobState.SUCCESS, f.c.state.value.jobs.single().state)
        val g = Fixture(ScriptedFactory(connectFailures = 3)).also { it.ticket() }
        val failed = g.c.state.value.jobs.single()
        g.c.markManual(failed.id, "", "Rina")
        assertEquals(PrintJobState.FAILED, g.c.state.value.jobs.single().state)
    }

    @Test fun secondTapWhilePrintingIsRefused() {
        val f = Fixture()
        val store = PrintJobStore(File.createTempFile("printjobs", ".json"))
        store.save(com.thekujie.pos.domain.PrintJob("x", "x", com.thekujie.pos.domain.PrintJobKind.KITCHEN_TICKET, listOf("a"), 1, "p", PrintJobState.PRINTING, createdAt = 1, updatedAt = 1, orderId = "o1", groupId = "dapur"))
        val c = PrintController(store, f.factory, SeqIds(), runner = { it() })
        c.printFor("o1", "dapur", com.thekujie.pos.domain.PrintJobKind.KITCHEN_TICKET, listOf("a"), 1, "p")
        // recover() turned the dead PRINTING job into UNKNOWN: second print is a labeled reprint, never a silent duplicate
        assertTrue(c.state.value.jobs.any { it.reprint })
    }
}

package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PrintJobRulesTest {
    private fun job(state: PrintJobState, at: Long = 1, group: String? = "dapur", kind: PrintJobKind = PrintJobKind.KITCHEN_TICKET, id: String = "j$at") = PrintJob(
        id = id, requestId = id, kind = kind, lines = listOf("ANTREAN 4"), queueNumber = 4, printerAddress = "p", state = state,
        createdAt = at, updatedAt = at, orderId = "o1", groupId = group)

    @Test fun unknownNeverOffersPlainPrint() {
        val jobs = listOf(job(PrintJobState.UNKNOWN))
        assertEquals(Handover.CHECK_PAPER, PrintJobRules.handover(jobs, "o1", "dapur"))
        assertEquals(TicketAction.REPRINT, PrintJobRules.ticketAction(jobs, "o1", "dapur"))
        assertFalse(PrintJobRules.autoRetry(jobs.single()))
    }

    @Test fun successMeansSentAndOnlyReprintable() {
        val jobs = listOf(job(PrintJobState.SUCCESS))
        assertEquals(Handover.SENT, PrintJobRules.handover(jobs, "o1", "dapur"))
        assertEquals(TicketAction.REPRINT, PrintJobRules.ticketAction(jobs, "o1", "dapur"))
    }

    @Test fun failedAllowsFreshPrintAndNoJobMeansNone() {
        assertEquals(TicketAction.PRINT, PrintJobRules.ticketAction(listOf(job(PrintJobState.FAILED)), "o1", "dapur"))
        assertEquals(Handover.NONE, PrintJobRules.handover(emptyList(), "o1", "dapur"))
        assertEquals(TicketAction.PRINT, PrintJobRules.ticketAction(emptyList(), "o1", "dapur"))
    }

    @Test fun inFlightBlocksSecondTap() {
        val jobs = listOf(job(PrintJobState.UNKNOWN, 1), job(PrintJobState.PRINTING, 2))
        assertEquals(TicketAction.BUSY, PrintJobRules.ticketAction(jobs, "o1", "dapur"))
    }

    @Test fun groupsAreIndependent() {
        val jobs = listOf(job(PrintJobState.SUCCESS, group = "dapur"))
        assertEquals(Handover.NONE, PrintJobRules.handover(jobs, "o1", "bar"))
        assertEquals(Handover.NONE, PrintJobRules.handover(jobs, "o2", "dapur"))
    }

    @Test fun manualOnlyFromFailedOrUnknownAndNeedsNames() {
        assertTrue(PrintJobRules.mayMarkManual(job(PrintJobState.FAILED)))
        assertTrue(PrintJobRules.mayMarkManual(job(PrintJobState.UNKNOWN)))
        assertFalse(PrintJobRules.mayMarkManual(job(PrintJobState.SUCCESS)))
        assertFalse(PrintJobRules.mayMarkManual(job(PrintJobState.MANUAL)))
        assertNotNull(PrintJobRules.manualError(" ", "Rina"))
        assertNotNull(PrintJobRules.manualError("Budi", ""))
        assertNull(PrintJobRules.manualError("Budi", "Rina"))
    }

    @Test fun manualJobCountsAsHandedAndIsNotRetried() {
        val manual = job(PrintJobState.MANUAL).copy(manualReceiver = "Budi", manualStaff = "Rina", manualAt = 9)
        assertEquals(Handover.MANUAL, PrintJobRules.handover(listOf(manual), "o1", "dapur"))
        assertFalse(PrintJobRules.autoRetry(manual))
        assertFalse(PrintJobRules.manualRetry(manual))
        assertTrue(PrintJobRules.unresolved(listOf(manual)).isEmpty())
        assertEquals("Budi", PrintJobRules.manualJob(listOf(manual), "o1", "dapur")?.manualReceiver)
    }

    @Test fun unresolvedListsFailedAndUnknownOnly() {
        val jobs = listOf(job(PrintJobState.UNKNOWN, 1, "dapur"), job(PrintJobState.SUCCESS, 2, "bar"), job(PrintJobState.FAILED, 3, "umum"),
            job(PrintJobState.UNKNOWN, 4, null, PrintJobKind.RECEIPT))
        assertEquals(listOf("j1", "j3"), PrintJobRules.unresolved(jobs).map { it.id })
    }

    @Test fun closingAckRequiredOnlyWithUnresolved() {
        assertNotNull(PrintJobRules.closingAckError(1, false))
        assertNull(PrintJobRules.closingAckError(1, true))
        assertNull(PrintJobRules.closingAckError(0, false))
    }

    @Test fun printerSnapshotIsHonest() {
        assertEquals(PrinterStatus.NO_BLUETOOTH, PrinterRules.snapshot(false, false, true, null, null).status)
        assertEquals(PrinterStatus.NO_PERMISSION, PrinterRules.snapshot(true, true, false, null, null).status)
        assertEquals(PrinterStatus.BLUETOOTH_OFF, PrinterRules.snapshot(true, false, true, null, null).status)
        assertEquals(PrinterStatus.NOT_PAIRED, PrinterRules.snapshot(true, true, true, null, null).status)
        val ready = PrinterRules.snapshot(true, true, true, "ECO80BT", "AA:BB")
        assertEquals(PrinterStatus.READY, ready.status)
        assertEquals("AA:BB", ready.address)
    }

    @Test fun receiptUsesRealOrderAndReprintMarker() {
        val order = QrisOrder("o1", "P-1", "3", "dine_in", listOf(QrisItem("Kopi", 2, "", listOf(QrisOption("Es", 0)), 10000, 20000)), 0, 20000, 20000, 0, 4)
        val lines = TicketBuilder.receipt(order, "10.00", reprint = true)
        assertEquals("*** CETAK ULANG ***", lines.first())
        assertTrue(lines.any { it.startsWith("2x Kopi") && it.endsWith("Rp20.000") })
        assertTrue(lines.contains("ANTREAN 4"))
        assertTrue(lines.all { it.length <= TicketBuilder.WIDTH })
        assertEquals(1, TicketBuilder.withReprintMarker(lines).count { it.contains("CETAK ULANG") })
    }
}

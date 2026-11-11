package com.thekujie.pos.application

import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrintJobState
import com.thekujie.pos.domain.PrinterSnapshot
import com.thekujie.pos.domain.PrinterStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PrintStatusTest {
    private fun job(state: PrintJobState, group: String = "bar") = PrintJob("j$state$group", "r", PrintJobKind.KITCHEN_TICKET, listOf("x"), 1, "AA", state,
        orderId = "o1", groupId = group, createdAt = 1, updatedAt = 1)

    @Test fun blockedStatesNeverSayTerkirim() {
        for (s in PrinterStatus.values().filter { it != PrinterStatus.READY }) {
            val n = PrintStatus.blocked(PrinterSnapshot(s))!!
            assertTrue(n.done); assertFalse(n.text.contains("Terkirim"))
        }
        assertTrue(PrintStatus.blocked(PrinterSnapshot(PrinterStatus.NOT_PAIRED))!!.bluetoothFix)
        assertTrue(PrintStatus.blocked(PrinterSnapshot(PrinterStatus.BLUETOOTH_OFF))!!.bluetoothFix)
        assertFalse(PrintStatus.blocked(PrinterSnapshot(PrinterStatus.NO_PERMISSION))!!.bluetoothFix)
        assertNull(PrintStatus.blocked(PrinterSnapshot(PrinterStatus.READY, "P", "AA")))
    }

    @Test fun printButtonIsHonest() {
        val pair = PrintStatus.button("Cetak tiket Bar", PrintStatus.blocked(PrinterSnapshot(PrinterStatus.NOT_PAIRED)), false)
        assertEquals("Pasangkan printer", pair.label); assertTrue(pair.enabled); assertTrue(pair.pair)
        val perm = PrintStatus.button("Cetak tiket Bar", PrintStatus.blocked(PrinterSnapshot(PrinterStatus.NO_PERMISSION)), false)
        assertFalse(perm.enabled); assertFalse(perm.pair)
        val ready = PrintStatus.button("Cetak tiket Bar", null, false)
        assertTrue(ready.enabled); assertEquals("Cetak tiket Bar", ready.label)
        assertFalse(PrintStatus.button("x", null, true).enabled)
    }

    @Test fun noJobsMeansNotSent() {
        val n = PrintStatus.tickets(emptyList(), "o1", listOf("bar"))
        assertFalse(n.done); assertFalse(n.text.contains("Terkirim"))
    }

    @Test fun sentOnlyWhenEveryGroupSucceeded() {
        assertEquals("Mencetak tiket…", PrintStatus.tickets(listOf(job(PrintJobState.SUCCESS)), "o1", listOf("bar", "dapur")).text.let { if (it.startsWith("Menyiapkan")) "Mencetak tiket…" else it })
        assertTrue(PrintStatus.tickets(listOf(job(PrintJobState.SUCCESS), job(PrintJobState.SUCCESS, "dapur")), "o1", listOf("bar", "dapur")).text.startsWith("Terkirim"))
    }

    @Test fun failedAndUnknownAreReported() {
        assertTrue(PrintStatus.tickets(listOf(job(PrintJobState.FAILED)), "o1", listOf("bar")).text.startsWith("Gagal"))
        assertTrue(PrintStatus.tickets(listOf(job(PrintJobState.UNKNOWN)), "o1", listOf("bar")).text.contains("belum pasti"))
    }
}

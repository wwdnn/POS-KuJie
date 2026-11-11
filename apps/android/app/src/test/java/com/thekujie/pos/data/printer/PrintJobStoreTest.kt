package com.thekujie.pos.data.printer

import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.PrintJobState
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import java.io.File

class PrintJobStoreTest {
    private fun tmpStore(): PrintJobStore = PrintJobStore(File.createTempFile("printjobs", ".json"))
    private fun job(id: String = "j1", state: PrintJobState = PrintJobState.PENDING, queue: Int? = 7) = PrintJob(
        id = id, requestId = "r-$id", kind = PrintJobKind.KITCHEN_TICKET,
        lines = listOf("*** CETAK ULANG ***", "ANTREAN 7", "2x Es Kopi Susu"), queueNumber = queue,
        printerAddress = "AA:BB:CC:DD:EE:FF", state = state, createdAt = 100, updatedAt = 100)

    @Test fun saveAndReloadRoundTripsEveryField() {
        val file = File.createTempFile("printjobs", ".json")
        val original = job(state = PrintJobState.UNKNOWN).copy(attempts = 2, reprint = true, originalJobId = "j0", lastError = "putus")
        PrintJobStore(file).save(original)
        val reloaded = PrintJobStore(file).find("j1")
        assertEquals(original, reloaded)
    }

    @Test fun nullablesSurviveRoundTrip() {
        val file = File.createTempFile("printjobs", ".json")
        PrintJobStore(file).save(job(queue = null))
        val reloaded = PrintJobStore(file).find("j1")!!
        assertNull(reloaded.queueNumber)
        assertNull(reloaded.originalJobId)
        assertNull(reloaded.lastError)
    }

    @Test fun recoverInterruptedMarksPrintingAsUnknownNotDeleted() {
        val store = tmpStore()
        store.save(job(id = "a", state = PrintJobState.PRINTING))
        store.save(job(id = "b", state = PrintJobState.SUCCESS))
        val recovered = store.recoverInterrupted(now = 999)
        assertEquals(listOf("a"), recovered.map { it.id })
        assertEquals(PrintJobState.UNKNOWN, store.find("a")?.state)
        assertEquals(PrintJobState.SUCCESS, store.find("b")?.state)
        assertEquals(999, store.find("a")?.updatedAt)
    }

    @Test fun noTmpFileLeftBehind() {
        val file = File.createTempFile("printjobs", ".json")
        PrintJobStore(file).save(job())
        assertFalse(File(file.parentFile, file.name + ".tmp").exists())
        assertTrue(file.exists())
    }

    @Test fun corruptLineSkippedOthersKept() {
        val file = File.createTempFile("printjobs", ".json")
        file.writeText("not json\n" + PrintJobStore(file).run {
            // serialize a valid job through the store once, then corrupt only one line
            ""
        })
        val store = PrintJobStore(file)
        store.save(job(id = "ok"))
        file.writeText("garbage\n" + file.readLines().last())
        assertEquals(1, PrintJobStore(file).all().size)
    }
}

class PrintJobRulesTest {
    private fun job(state: PrintJobState, attempts: Int = 1, max: Int = 3) = PrintJob(
        id = "j", requestId = "r", kind = PrintJobKind.KITCHEN_TICKET, lines = listOf("ANTREAN 5"),
        queueNumber = 5, printerAddress = "p", state = state, attempts = attempts, maxAttempts = max,
        createdAt = 0, updatedAt = 0)

    @Test fun failedWithinAttemptLimitAutoRetries() {
        assertTrue(PrintJobRules.autoRetry(job(PrintJobState.FAILED, attempts = 1)))
        assertTrue(PrintJobRules.autoRetry(job(PrintJobState.FAILED, attempts = 2)))
    }

    @Test fun failedAtAttemptLimitStops() {
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.FAILED, attempts = 3)))
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.FAILED, attempts = 4)))
    }

    @Test fun unknownNeverAutoRetries() {
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.UNKNOWN, attempts = 1)))
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.UNKNOWN, attempts = 0)))
    }

    @Test fun pendingPrintingSuccessNeverAutoRetry() {
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.PENDING)))
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.PRINTING)))
        assertFalse(PrintJobRules.autoRetry(job(PrintJobState.SUCCESS)))
    }

    @Test fun reprintKeepsQueueNumberAndMarkerAndChainPointsToRoot() {
        val original = job(PrintJobState.SUCCESS)
        val reprint = PrintJobRules.reprintOf(original, newId = "r2", printerAddress = "p2", now = 55)
        assertEquals(5, reprint.queueNumber)
        assertEquals(original.lines, reprint.lines)
        assertTrue(reprint.reprint)
        assertEquals("j", reprint.originalJobId)
        assertEquals(PrintJobState.PENDING, reprint.state)
        assertEquals(0, reprint.attempts)
        // reprint of a reprint still points at the root job
        val rere = PrintJobRules.reprintOf(reprint, newId = "r3", printerAddress = "p", now = 60)
        assertEquals("j", rere.originalJobId)
    }

    @Test fun reprintOnlyAfterFinishedState() {
        assertTrue(PrintJobRules.mayReprint(job(PrintJobState.SUCCESS)))
        assertTrue(PrintJobRules.mayReprint(job(PrintJobState.FAILED)))
        assertTrue(PrintJobRules.mayReprint(job(PrintJobState.UNKNOWN)))
        assertFalse(PrintJobRules.mayReprint(job(PrintJobState.PENDING)))
        assertFalse(PrintJobRules.mayReprint(job(PrintJobState.PRINTING)))
    }

    @Test fun interruptedBecomesUnknownWithReason() {
        val revived = PrintJobRules.interrupted(job(PrintJobState.PRINTING), now = 10)
        assertEquals(PrintJobState.UNKNOWN, revived.state)
        assertTrue(revived.lastError.orEmpty().isNotBlank())
    }
}

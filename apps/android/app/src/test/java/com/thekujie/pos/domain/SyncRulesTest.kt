package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SyncRulesTest {
    private fun pending(id: String, seq: Long, createdAt: Long = 0) = PendingAction(id, "work.record_production", seq, "{}", emptyList(), createdAt)

    @Test fun batchTakesOldestFirstAndRespectsMax() {
        val list = listOf(pending("b", 2), pending("a", 1), pending("c", 3))
        val batch = SyncRules.batchable(list, 2)
        assertEquals(listOf("a", "b"), batch.map { it.actionId })
    }

    @Test fun acceptedArchivedUntil48hThenDroppedRejectedDroppedImmediately() {
        val outcomes = mapOf(
            "ok" to PushOutcome("ok", "accepted"),
            "bad" to PushOutcome("bad", "rejected"),
            "conflict" to PushOutcome("conflict", "conflict"),
        )
        val now = 100L * SyncRules.ARCHIVE_MS
        assertFalse(SyncRules.keepOrDrop(pending("ok", 1, createdAt = 0), outcomes, now))
        assertTrue(SyncRules.keepOrDrop(pending("ok", 1, createdAt = now - 1000), outcomes, now))
        assertFalse(SyncRules.keepOrDrop(pending("bad", 2), outcomes, now))
        assertTrue(SyncRules.keepOrDrop(pending("conflict", 3, createdAt = 0), outcomes, now))
        assertTrue(SyncRules.keepOrDrop(pending("unknown", 4), outcomes, now))
    }

    @Test fun blockedDependencyIsRetried() {
        val outcome = PushOutcome("x", "blocked_dependency")
        assertTrue(outcome.needsRetry)
        assertFalse(outcome.applied)
    }
}

class WorkRulesTest {
    private fun progress(produced: Int, delivered: Int, total: Int = 2) =
        WorkGroupProgress("o1", "P-00001", 7, "bar", "Bar", total, produced, delivered)

    @Test fun productionCappedAtTotal() {
        assertTrue(WorkRules.canRecordProduction(progress(0, 0), 1))
        assertTrue(WorkRules.canRecordProduction(progress(1, 0), 1))
        assertFalse(WorkRules.canRecordProduction(progress(1, 0), 2))
        assertFalse(WorkRules.canRecordProduction(progress(2, 0), 1))
        assertFalse(WorkRules.canRecordProduction(progress(0, 0), 0))
    }

    @Test fun deliveryRequiresFullProductionAndNotYetDelivered() {
        assertFalse(WorkRules.canDeliver(progress(1, 0)))
        assertTrue(WorkRules.canDeliver(progress(2, 0)))
        assertFalse(WorkRules.canDeliver(progress(2, 2)))
    }

    @Test fun orderCompletesOnlyWhenAllGroupsDelivered() {
        val bar = progress(2, 2)
        val kitchen = WorkGroupProgress("o1", "P-00001", 7, "kitchen", "Dapur", 3, 3, 3)
        assertTrue(WorkRules.orderComplete(listOf(bar, kitchen)))
        assertFalse(WorkRules.orderComplete(listOf(bar, kitchen.copy(deliveredQty = 1))))
        assertFalse(WorkRules.orderComplete(emptyList()))
    }
}

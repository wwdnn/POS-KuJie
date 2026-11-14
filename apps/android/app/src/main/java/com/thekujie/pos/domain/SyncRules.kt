package com.thekujie.pos.domain

/** Outbox action created offline; synced later with the same action_id. */
data class PendingAction(
    val actionId: String,
    val type: String,
    val sequence: Long,
    val payloadJson: String,
    val dependsOn: List<String> = emptyList(),
    val createdAt: Long = System.currentTimeMillis(),
)

/** Transport result of one pushed action, per the sync contract. */
data class PushOutcome(val actionId: String, val outcome: String, val code: String = "") {
    val applied: Boolean get() = outcome == "accepted" || outcome == "duplicate"
    val needsRetry: Boolean get() = outcome == "blocked_dependency"
    val needsReview: Boolean get() = outcome == "conflict"
}

object SyncRules {
    /** Keep accepted/duplicate actions archived for at least 48 hours. */
    const val ARCHIVE_MS: Long = 48 * 60 * 60 * 1000L

    fun nextSequence(current: Long): Long = current + 1

    fun batchable(pending: List<PendingAction>, max: Int): List<PendingAction> =
        pending.sortedBy { it.sequence }.take(max)

    fun keepOrDrop(pending: PendingAction, outcomes: Map<String, PushOutcome>, now: Long): Boolean {
        val outcome = outcomes[pending.actionId] ?: return true
        if (outcome.needsRetry) return true
        if (outcome.needsReview) return true
        if (outcome.applied) return now - pending.createdAt < ARCHIVE_MS
        return false
    }
}

data class WorkGroupProgress(
    val orderId: String,
    val orderCode: String,
    val queueNumber: Int?,
    val groupId: String,
    val groupName: String,
    val totalQty: Int,
    val producedQty: Int,
    val deliveredQty: Int,
    val version: Long = 1,
) {
    val remaining: Int get() = totalQty - producedQty
    val done: Boolean get() = deliveredQty >= totalQty && totalQty > 0
}

object WorkRules {
    fun canRecordProduction(progress: WorkGroupProgress, delta: Int): Boolean =
        delta > 0 && progress.producedQty + delta <= progress.totalQty

    fun canDeliver(progress: WorkGroupProgress): Boolean =
        progress.producedQty >= progress.totalQty && progress.deliveredQty < progress.totalQty

    fun groupsOf(order: WorkOrder): List<WorkGroupProgress> =
        order.items.groupingBy { it.groupId.ifBlank { "umum" } }.fold(0) { sum, item -> sum + item.quantity }
            .map { (gid, qty) -> WorkGroupProgress(order.id, order.code, order.queueNumber, gid, gid, qty, 0, 0) }

    fun orderComplete(groups: List<WorkGroupProgress>): Boolean =
        groups.isNotEmpty() && groups.all { it.done }
}

/** One row of Pengaturan > Sinkronisasi (mockup `syncJobs`): a local action and where it stands. */
enum class SyncJobStatus(val label: String) { WAITING("Menunggu"), DONE("Berhasil"), CONFLICT("Konflik") }

data class SyncJob(val ref: String, val reason: String, val amountRp: Long, val status: SyncJobStatus)

/** FR97 paper note input rules (mockup `savepaper`). */
object PaperRules {
    private val time = Regex("^([01]\\d|2[0-3]):[0-5]\\d$")

    /** Null when the note may be saved, else the cashier-facing error. */
    fun error(code: String, amountText: String, note: String, timeText: String): String? {
        val amount = ClosingRules.parse(amountText) ?: 0L
        if (code.isBlank() || amount <= 0 || note.isBlank()) return "Lengkapi nomor, nominal, dan rincian."
        if (!time.matches(timeText.trim())) return "Isi waktu kejadian dengan format JJ:MM."
        return null
    }

    const val USED = "Nomor kertas sudah dicatat."

    /** FR97: [USED] when another queued note or the server already holds [number]; a retry of the same note ([sameNote]) is not a duplicate. Offline: [serverUsed] throws, we go on. */
    fun duplicate(sameNote: Boolean, queuedHasNumber: Boolean, serverUsed: () -> Boolean): String? {
        if (queuedHasNumber && !sameNote) return USED
        if (!sameNote && runCatching(serverUsed).getOrDefault(false)) return USED
        return null
    }
}

package com.thekujie.pos.data

import com.thekujie.pos.domain.PendingAction
import com.thekujie.pos.domain.PushOutcome
import com.thekujie.pos.domain.SyncJob
import com.thekujie.pos.domain.SyncJobStatus
import com.thekujie.pos.domain.SyncRules
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import java.util.UUID
import org.json.JSONArray
import org.json.JSONObject

/**
 * Offline-first sync: local actions land in the Room outbox first, then
 * batches are pushed and server changes pulled through the cursor protocol.
 * SSE/presence polling is handled by the caller; this class is transport only.
 */
class SyncEngine(
    private val remote: StaffRemoteDataSource,
    private val database: PosDatabase,
    private val alerts: com.thekujie.pos.domain.OrderAlertPipeline? = null,
) {
    fun paperNumberUsed(code: String): Boolean = remote.paperNumberUsed(code)

    private val ledger = RoomAlertLedger(database.orderAlertDao())

    /**
     * Draft + outbox row + next sequence commit in one transaction. Pass the same [actionId]
     * on retry: the existing row is returned untouched.
     */
    fun enqueue(
        type: String,
        payload: JSONObject,
        dependsOn: List<String> = emptyList(),
        actionId: String = UUID.randomUUID().toString(),
        draft: Draft? = null,
    ): PendingAction {
        var row: SyncOutbox? = null
        database.runInTransaction {
            row = database.outboxDao().find(actionId)
            if (row == null) {
                database.counterDao().seed(DeviceCounter(1, 0))
                database.counterDao().bump()
                row = SyncOutbox(actionId, type, database.counterDao().value(), payload.toString(), dependsOn.joinToString(","), System.currentTimeMillis())
                database.outboxDao().insert(row!!)
                draft?.let { database.draftDao().put(it) }
            }
        }
        return row!!.toPending()
    }

    /** Push up to [max] pending actions; returns outcomes keyed by action id. */
    @Synchronized fun push(max: Int = 25): Map<String, PushOutcome> {
        val batch = database.outboxDao().pending(max)
        if (batch.isEmpty()) return emptyMap()
        val actions = JSONArray()
        for (row in batch) {
            actions.put(JSONObject()
                .put("action_id", row.actionId)
                .put("type", row.type)
                .put("device_sequence", row.sequence)
                .put("depends_on", JSONArray(row.dependsOn.split(",").filter { it.isNotBlank() }))
                .put("occurred_at", Instant.ofEpochMilli(row.createdAt).toString())
                .put("payload", JSONObject(row.payloadJson)))
        }
        val results = remote.syncPush(actions)
        val outcomes = mutableMapOf<String, PushOutcome>()
        val archive = mutableListOf<String>()
        val rejected = mutableListOf<String>()
        val conflicts = mutableListOf<String>()
        val flagged = mutableMapOf<String, String>() // FR96/FR97: quarantined or duplicate paper number, kept visible with its cause
        val now = System.currentTimeMillis()
        for (outcome in results) {
            outcomes[outcome.actionId] = outcome
            when {
                outcome.applied -> archive.add(outcome.actionId)
                outcome.outcome == "quarantined" -> flagged[outcome.actionId] = "quarantined"
                outcome.needsReview && outcome.code == "PAPER_NUMBER_USED" -> flagged[outcome.actionId] = "paper_used"
                outcome.needsReview -> conflicts.add(outcome.actionId)
                outcome.needsRetry -> Unit
                else -> rejected.add(outcome.actionId)
            }
        }
        // ACK is atomic; rejected/unknown rows stay for review, never deleted.
        database.runInTransaction {
            if (archive.isNotEmpty()) database.outboxDao().archive(archive)
            rejected.forEach { database.outboxDao().mark(it, "rejected") }
            // FR96: a conflict is kept visible for an admin, never archived away.
            conflicts.forEach { database.outboxDao().mark(it, "conflict") }
            flagged.forEach { (id, state) -> database.outboxDao().mark(id, state) }
        }
        database.outboxDao().purgeArchived(now - SyncRules.ARCHIVE_MS)
        return outcomes
    }

    /** Pull server changes since the stored cursor; applies orders locally. */
    @Synchronized fun pull(limit: Int = 100): Int {
        var applied = 0
        val saved = database.syncStateDao().get()
        var cursor = saved?.cursor ?: ""
        var epoch = saved?.epoch ?: ""
        // FR121: a pull with no cursor (first install, restore) is history, not new orders.
        var bootstrap = cursor.isEmpty()
        while (true) {
            val page = try { remote.syncChanges(cursor, limit) } catch (e: ApiFailure) {
                // Server refuses a cursor from another epoch/server (restore, new host): start over from history.
                val r = e.result
                if (cursor.isEmpty() || r !is ApiResult.Conflict || r.code != "CURSOR_EXPIRED") throw e
                database.syncStateDao().put(SyncState(1, "", ""))
                cursor = ""; epoch = ""; bootstrap = true
                continue
            }
            val newEpoch = page.epoch
            if (epoch.isNotEmpty() && newEpoch != epoch) {
                // Epoch changed (restore): re-bootstrap from scratch; outbox/print queue untouched.
                database.syncStateDao().put(SyncState(1, "", newEpoch))
                cursor = ""; epoch = newEpoch; bootstrap = true
                continue
            }
            cursor = page.nextCursor
            epoch = newEpoch
            database.runInTransaction {
                val known = page.orders.filter { database.localOrderDao().find(it.id) != null }.mapTo(HashSet()) { it.id }
                page.orders.forEach(::applyOrder)
                page.templates.forEach { database.ticketTemplateDao().upsert(TicketTemplateEntity(it.groupId, it.title, it.footer, it.revision)) }
                // Ledger rows (pending) commit with the cursor: a replayed page cannot alert twice, a crash before notify keeps them pending.
                com.thekujie.pos.domain.OrderAlertRules.detect(page.signals.map { it.copy(known = it.orderId in known) }, bootstrap, ledger)
                database.syncStateDao().put(SyncState(1, cursor, newEpoch))
            }
            alerts?.flush(ledger)
            applied += page.orders.size
            if (!page.hasMore) break
        }
        return applied
    }

    private fun applyOrder(order: LocalOrder) {
        database.localOrderDao().upsert(order)
        if (order.orderStatus in setOf("expired", "cancelled")) database.localOrderDao().dropDead()
    }

    /** Current server cursor as seen by this device. */
    fun pendingCount(): Int = database.outboxDao().pendingCount()

    fun has(actionId: String): Boolean = database.outboxDao().find(actionId) != null

    fun conflictCount(): Int = database.outboxDao().conflictCount()

    /** Admin decided these on the server: the local row stops counting as "Perlu admin". [stillOpen] = server's quarantined ids (reconcile), or none to resolve [decided] only. */
    fun settleQuarantine(decided: List<String> = emptyList(), stillOpen: List<String>? = null) {
        val dao = database.outboxDao()
        val ids = decided + (stillOpen?.let { open -> com.thekujie.pos.domain.QuarantineRules.settled(dao.quarantinedIds(), open) } ?: emptyList())
        ids.distinct().forEach { dao.mark(it, "resolved") }
    }

    /** Newest first; ponytail: capped at 100 rows, add paging when a shift queues more than that. */
    fun jobs(limit: Int = 100): List<SyncJob> = database.outboxDao().recent(limit).map { syncJobOf(it.type, it.payloadJson, it.state) }

    fun cursor(): String = database.syncStateDao().get()?.cursor ?: ""
}

/** Cashier-facing line for an outbox row (mockup `ko-job`). A paper note is never "Berhasil": it only becomes valid once matched. */
fun syncJobOf(type: String, payloadJson: String, state: String): SyncJob {
    val p = runCatching { JSONObject(payloadJson) }.getOrDefault(JSONObject("{}"))
    val paper = type == "emergency.match_note"
    val ref = when (type) {
        "emergency.match_note" -> p.optString("paper_code").ifBlank { p.optString("original_order_code") }
        "order.record_cash_sale" -> p.optString("order_id")
        else -> p.optString("purpose").ifBlank { p.optString("reason") }.ifBlank { type }
    }.ifBlank { type }
    val amount = maxOf(p.optLong("amount_rp"), p.optLong("accepted_total_rp"))
    val reason = if (state == "resolved") "Sudah diputuskan admin" else if (state == "quarantined") "Dikarantina: jam perangkat tidak cocok. Menunggu admin"
    else if (state == "paper_used") "Nomor kertas sudah dipakai. Periksa catatan" else when (type) {
        "emergency.match_note" -> "Perlu pencocokan catatan kertas"
        "order.record_cash_sale" -> "Transaksi tunai"
        "cash.record_movement" -> "Catatan kas"
        else -> "Perubahan data"
    }
    val status = when {
        state == "resolved" -> SyncJobStatus.DONE
        state == "pending" -> SyncJobStatus.WAITING
        state == "conflict" || state == "rejected" || state == "quarantined" || state == "paper_used" || paper -> SyncJobStatus.CONFLICT
        else -> SyncJobStatus.DONE
    }
    return SyncJob(ref, reason, amount, status)
}

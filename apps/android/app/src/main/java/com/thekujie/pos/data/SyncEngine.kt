package com.thekujie.pos.data

import com.thekujie.pos.domain.PendingAction
import com.thekujie.pos.domain.PushOutcome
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
) {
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
    fun push(max: Int = 25): Map<String, PushOutcome> {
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
        val body = remote.syncPush(JSONObject().put("actions", actions))
        val results = body.getJSONObject("data").getJSONArray("results")
        val outcomes = mutableMapOf<String, PushOutcome>()
        val archive = mutableListOf<String>()
        val rejected = mutableListOf<String>()
        val now = System.currentTimeMillis()
        for (i in 0 until results.length()) {
            val row = results.getJSONObject(i)
            val outcome = PushOutcome(row.getString("action_id"), row.getString("outcome"), row.optString("code"))
            outcomes[outcome.actionId] = outcome
            when {
                outcome.applied || outcome.needsReview -> archive.add(outcome.actionId)
                outcome.needsRetry -> Unit
                else -> rejected.add(outcome.actionId)
            }
        }
        // ACK is atomic; rejected/unknown rows stay for review, never deleted.
        database.runInTransaction {
            if (archive.isNotEmpty()) database.outboxDao().archive(archive)
            rejected.forEach { database.outboxDao().mark(it, "rejected") }
        }
        database.outboxDao().purgeArchived(now - SyncRules.ARCHIVE_MS)
        return outcomes
    }

    /** Pull server changes since the stored cursor; applies orders locally. */
    fun pull(limit: Int = 100): Int {
        var applied = 0
        val saved = database.syncStateDao().get()
        var cursor = saved?.cursor ?: ""
        var epoch = saved?.epoch ?: ""
        while (true) {
            val page = remote.syncChanges(cursor, limit)
            val data = page.getJSONObject("data")
            val newEpoch = data.getString("epoch")
            if (epoch.isNotEmpty() && newEpoch != epoch) {
                // Epoch changed (restore): re-bootstrap from scratch; outbox/print queue untouched.
                database.syncStateDao().put(SyncState(1, "", newEpoch))
                cursor = ""; epoch = newEpoch
                continue
            }
            val changes = data.getJSONArray("changes")
            cursor = data.getString("next_cursor")
            epoch = newEpoch
            database.runInTransaction {
                for (i in 0 until changes.length()) applyChange(changes.getJSONObject(i))
                database.syncStateDao().put(SyncState(1, cursor, newEpoch))
            }
            applied += changes.length()
            if (!data.getBoolean("has_more")) break
        }
        return applied
    }

    private fun applyChange(change: JSONObject) {
        when (change.getString("type")) {
            "order.upsert" -> {
                val order = change.getJSONObject("data")
                database.localOrderDao().upsert(LocalOrder(
                    id = order.getString("order_id"),
                    code = order.getString("order_code"),
                    tableName = order.optJSONObject("table")?.optString("name")?.takeIf { it.isNotBlank() },
                    serviceType = order.optString("service_type"),
                    queueNumber = if (order.isNull("queue_number")) null else order.optInt("queue_number").takeIf { it > 0 },
                    orderStatus = order.getString("order_status"),
                    paymentStatus = order.getString("payment_status"),
                    itemsJson = order.getJSONArray("items").toString(),
                    version = order.getLong("version"),
                    updatedAt = System.currentTimeMillis(),
                ))
                if (order.getString("order_status") in setOf("expired", "cancelled")) {
                    database.localOrderDao().dropDead()
                }
            }
        }
    }

    /** Current server cursor as seen by this device. */
    fun cursor(): String = database.syncStateDao().get()?.cursor ?: ""
}

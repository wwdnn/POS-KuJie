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
    fun enqueue(type: String, payload: JSONObject, dependsOn: List<String> = emptyList()): PendingAction {
        val action = PendingAction(
            actionId = UUID.randomUUID().toString(),
            type = type,
            sequence = System.currentTimeMillis(),
            payloadJson = payload.toString(),
            dependsOn = dependsOn,
        )
        database.outboxDao().insert(SyncOutbox(action.actionId, action.type, action.sequence, action.payloadJson, action.dependsOn.joinToString(","), action.createdAt))
        return action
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
        val drop = mutableListOf<String>()
        val now = System.currentTimeMillis()
        for (i in 0 until results.length()) {
            val row = results.getJSONObject(i)
            val outcome = PushOutcome(row.getString("action_id"), row.getString("outcome"), row.optString("code"))
            outcomes[outcome.actionId] = outcome
            when {
                outcome.applied || outcome.needsReview -> archive.add(outcome.actionId)
                outcome.needsRetry -> Unit
                else -> drop.add(outcome.actionId)
            }
        }
        if (archive.isNotEmpty()) database.outboxDao().archive(archive)
        if (drop.isNotEmpty()) database.outboxDao().delete(drop)
        database.outboxDao().purgeArchived(now - SyncRules.ARCHIVE_MS)
        return outcomes
    }

    /** Pull server changes since the stored cursor; applies orders locally. */
    fun pull(limit: Int = 100): Int {
        var applied = 0
        var cursor = database.syncStateDao().get()?.cursor ?: ""
        while (true) {
            val page = remote.syncChanges(cursor, limit)
            val data = page.getJSONObject("data")
            val changes = data.getJSONArray("changes")
            for (i in 0 until changes.length()) {
                applyChange(changes.getJSONObject(i))
                applied++
            }
            cursor = data.getString("next_cursor")
            database.syncStateDao().put(SyncState(1, cursor, data.getString("epoch")))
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

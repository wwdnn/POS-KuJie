package com.thekujie.pos.data

import com.thekujie.pos.domain.PushOutcome
import org.json.JSONObject

data class SettingsDto(val cashRoundingMode: String, val roundingMultipleRp: Long, val takeawayFeeRp: Long)
data class ClosingCheck(val barrierCount: Int)
data class CashCount(val countId: String)
data class CashSaleResult(val queueNumber: Int?)
data class CatalogMenu(val id: String, val name: String, val priceRp: Long)
data class SyncPage(val epoch: String, val nextCursor: String, val hasMore: Boolean, val orders: List<LocalOrder>)

object ApiParsers {
    fun settings(root: JSONObject): SettingsDto = root.getJSONObject("data").let {
        SettingsDto(it.optString("cash_rounding_mode", "none"), it.optLong("rounding_multiple_rp", 0), it.optLong("takeaway_fee_rp", 2000))
    }

    fun closingCheck(root: JSONObject) = ClosingCheck(root.getJSONObject("data").optJSONArray("barriers")?.length() ?: 0)

    fun cashCount(root: JSONObject) = CashCount(root.getJSONObject("data").getString("count_id"))

    /** Only items a cashier can sell: active and currently available. */
    fun catalog(root: JSONObject): List<CatalogMenu> = root.getJSONObject("data").getJSONArray("items").let { items ->
        (0 until items.length()).map { items.getJSONObject(it) }
            .filter { it.optBoolean("active", true) && it.optBoolean("available", true) }
            .map { CatalogMenu(it.getString("menu_id"), it.getString("name"), it.getLong("price_rp")) }
    }

    fun pushOutcomes(root: JSONObject): List<PushOutcome> = root.getJSONObject("data").getJSONArray("results").let { rows ->
        (0 until rows.length()).map { rows.getJSONObject(it) }
            .map { PushOutcome(it.getString("action_id"), it.getString("outcome"), it.optString("code")) }
    }

    /** Result row of a single online cash-sale push. */
    fun cashSale(root: JSONObject): CashSaleResult {
        val row = root.getJSONObject("data").getJSONArray("results").getJSONObject(0)
        val queue = row.optJSONObject("order")?.optInt("queue_number", 0) ?: 0
        return CashSaleResult(queue.takeIf { it > 0 })
    }

    /** Unknown change types are ignored so a newer server cannot crash an older app. */
    fun syncPage(root: JSONObject, now: Long = System.currentTimeMillis()): SyncPage {
        val data = root.getJSONObject("data")
        val changes = data.getJSONArray("changes")
        val orders = (0 until changes.length()).map { changes.getJSONObject(it) }
            .filter { it.getString("type") == "order.upsert" }
            .map { order(it.getJSONObject("data"), now) }
        return SyncPage(data.getString("epoch"), data.getString("next_cursor"), data.getBoolean("has_more"), orders)
    }

    private fun order(order: JSONObject, now: Long) = LocalOrder(
        id = order.getString("order_id"),
        code = order.getString("order_code"),
        tableName = order.optJSONObject("table")?.optString("name")?.takeIf { it.isNotBlank() },
        serviceType = order.optString("service_type"),
        queueNumber = if (order.isNull("queue_number")) null else order.optInt("queue_number").takeIf { it > 0 },
        orderStatus = order.getString("order_status"),
        paymentStatus = order.getString("payment_status"),
        itemsJson = order.getJSONArray("items").toString(),
        version = order.getLong("version"),
        updatedAt = now,
    )
}

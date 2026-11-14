package com.thekujie.pos.data

import com.thekujie.pos.domain.CashMove
import com.thekujie.pos.domain.CashPlace
import com.thekujie.pos.domain.Catalog
import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuEntry
import com.thekujie.pos.domain.OptionChoice
import com.thekujie.pos.domain.OptionGroup
import com.thekujie.pos.domain.PushOutcome
import org.json.JSONObject

data class SettingsDto(val cashRoundingMode: String, val roundingMultipleRp: Long, val takeawayFeeRp: Long)
data class ClosingCheck(val barriers: List<com.thekujie.pos.domain.ClosingBarrier>)
data class CashCount(val countId: String)
data class CashSaleResult(val queueNumber: Int?)
data class SyncPage(val epoch: String, val nextCursor: String, val hasMore: Boolean, val orders: List<LocalOrder>, val signals: List<com.thekujie.pos.domain.OrderSignal> = emptyList(), val templates: List<com.thekujie.pos.domain.TicketTemplate> = emptyList())

object ApiParsers {
    fun settings(root: JSONObject): SettingsDto = root.getJSONObject("data").let {
        SettingsDto(it.optString("cash_rounding_mode", "none"), it.optLong("rounding_multiple_rp", 0), it.optLong("takeaway_fee_rp", 2000))
    }

    fun closingCheck(root: JSONObject) = ClosingCheck(root.getJSONObject("data").optJSONArray("barriers").let { a ->
        (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) }.map {
            com.thekujie.pos.domain.ClosingBarrier(it.getString("code"), if (it.optString("service_type") == "takeaway") "Takeaway" else "Dine in")
        }
    })

    /** Balance of one cash account from the accounts list. */
    fun accountBalance(root: JSONObject, id: String): Long = root.optJSONArray("data").let { a ->
        (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) }.firstOrNull { it.optString("cash_account_id") == id }?.optLong("balance_rp") ?: 0L
    }

    fun cashPlaces(root: JSONObject): List<CashPlace> = root.getJSONArray("data").let { a ->
        (0 until a.length()).map { a.getJSONObject(it) }.map { CashPlace(it.getString("cash_account_id"), it.getString("name"), it.optLong("balance_rp"), it.optString("kind")) }
    }

    fun cashRecap(root: JSONObject): com.thekujie.pos.domain.CashRecap = root.getJSONObject("data").let { d ->
        val a = d.optJSONArray("accounts")
        com.thekujie.pos.domain.CashRecap(d.optString("from"), d.optString("to"), d.optLong("opening_rp"), d.optLong("in_rp"), d.optLong("out_rp"), d.optLong("expected_rp"), d.optLong("difference_rp"),
            (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) }.map {
                com.thekujie.pos.domain.CashRecapAccount(it.getString("account_id"), it.optString("name"), it.optString("kind"), it.optLong("opening_rp"), it.optLong("in_rp"), it.optLong("out_rp"),
                    it.optLong("expected_rp"), if (it.isNull("counted_rp")) null else it.getLong("counted_rp"), it.optLong("difference_rp"))
            })
    }

    fun cashMoves(root: JSONObject): List<CashMove> = root.getJSONObject("data").getJSONArray("items").let { a ->
        (0 until a.length()).map { a.getJSONObject(it) }.map {
            CashMove(it.getString("movement_id"), it.getString("account_id"), it.optString("operational_session_id"), it.getString("direction"),
                it.getLong("amount_rp"), it.getString("kind"), it.optString("reason"), it.optString("recorded_by"), it.optString("role"),
                java.time.OffsetDateTime.parse(it.getString("occurred_at")))
        }
    }

    fun transactions(root: JSONObject): com.thekujie.pos.domain.TransactionPage = root.getJSONObject("data").let { d ->
        val a = d.getJSONArray("items")
        com.thekujie.pos.domain.TransactionPage((0 until a.length()).map { a.getJSONObject(it) }.map {
            com.thekujie.pos.domain.Transaction(it.getString("order_id"), it.getString("order_code"), it.optString("table_name"), it.optInt("queue_number"),
                it.optString("service_type"), it.optString("order_status"), it.optString("method"), it.getLong("total_rp"),
                it.optLong("refund_pending_rp"), it.optLong("refund_done_rp"), java.time.OffsetDateTime.parse(it.getString("created_at")), it.optString("customer_label"))
        }, if (d.isNull("next_cursor")) null else d.getString("next_cursor"))
    }

    fun cashCount(root: JSONObject) = CashCount(root.getJSONObject("data").getString("count_id"))

    /** Active items only; sold-out ones stay listed but flagged. Inactive options are dropped. */
    fun catalog(root: JSONObject): Catalog = root.getJSONObject("data").let { d ->
        fun rows(key: String) = d.optJSONArray(key).let { a -> (0 until (a?.length() ?: 0)).map { a!!.getJSONObject(it) } }
        Catalog(
            rows("categories").filter { it.optBoolean("active", true) }.map { MenuCategory(it.getString("category_id"), it.getString("name")) },
            rows("items").filter { it.optBoolean("active", true) }.map {
                MenuEntry(it.getString("menu_id"), it.getString("name"), it.getLong("price_rp"), it.optString("category_id"),
                    it.optString("image_url").ifEmpty { it.optString("thumb_url") }, it.optJSONArray("option_group_ids")?.let { a -> (0 until a.length()).map(a::getString) }.orEmpty(), it.optBoolean("available", true), it.optString("work_group_id"), it.optLong("version"))
            },
            rows("option_groups").map { g ->
                val options = g.optJSONArray("options")
                OptionGroup(g.getString("group_id"), g.getString("name"), g.optInt("min", 0), g.optInt("max", 0),
                    (0 until (options?.length() ?: 0)).map { options!!.getJSONObject(it) }.filter { it.optBoolean("active", true) }
                        .map { OptionChoice(it.getString("option_id"), it.getString("name"), it.optLong("price_rp", 0)) })
            },
        )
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
        val raw = (0 until changes.length()).map { changes.getJSONObject(it) }
            .filter { it.getString("type") == "order.upsert" }
            .map { it.getJSONObject("data") }
        val orders = raw.map { order(it, now) }
        val signals = raw.zip(orders) { json, o -> com.thekujie.pos.domain.OrderSignal(o.id, o.code, json.optString("source"), o.orderStatus, o.tableName, o.customerLabel, serviceType = o.serviceType) }
        val templates = (0 until changes.length()).map { changes.getJSONObject(it) }
            .filter { it.getString("type") == "ticket_template.upsert" }
            .mapNotNull { runCatching { TicketJson.parse(it.getJSONObject("data")) }.getOrNull() }
        return SyncPage(data.getString("epoch"), data.getString("next_cursor"), data.getBoolean("has_more"), orders, signals, templates)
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
        customerLabel = order.optString("customer_label"),
    )
}

package com.thekujie.pos.data

import com.thekujie.pos.domain.QrisItem
import com.thekujie.pos.domain.QrisOption
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QrisRefund
import org.json.JSONObject

object QrisRefundParser {
    fun refund(json: JSONObject): QrisRefund = QrisRefund(
        json.getString("refund_id"), json.getLong("amount_rp"), json.getString("reason"),
        json.getString("status"), json.optString("done_method"), json.optString("done_ref")
    )

    fun list(json: JSONObject): List<QrisRefund> {
        val items = json.getJSONObject("data").getJSONArray("items")
        return (0 until items.length()).map { refund(items.getJSONObject(it)) }
    }

    fun completed(json: JSONObject): QrisRefund = refund(json.getJSONObject("data"))
}

object CorrectionParser {
    fun list(json: JSONObject): List<com.thekujie.pos.domain.OrderCorrection> {
        val items = json.getJSONObject("data").getJSONArray("items")
        return (0 until items.length()).map { items.getJSONObject(it).let { j ->
            com.thekujie.pos.domain.OrderCorrection(j.getString("correction_id"), j.getString("kind"), j.getString("reason"), j.optLong("amount_rp")) } }
    }
}

object QrisOrderParser {
    fun order(json: JSONObject): QrisOrder {
        val table = json.optJSONObject("table")
        // An order without lines (cancelled/expired) comes as "items": null: no lines, not a parse failure.
        val items = json.optJSONArray("items") ?: org.json.JSONArray()
        return QrisOrder(
            json.getString("order_id"), json.getString("order_code"),
            table?.optString("name")?.takeIf { it.isNotBlank() }, json.optString("service_type"),
            (0 until items.length()).map { index ->
                val item = items.getJSONObject(index)
                val options = item.optJSONArray("options")
                QrisItem(
                    item.getString("name"), item.getInt("quantity"), item.optString("notes"),
                    if (options == null) emptyList() else (0 until options.length()).map { optionIndex ->
                        val option = options.getJSONObject(optionIndex)
                        QrisOption(option.getString("name"), option.getLong("price_rp"))
                    }, item.getLong("unit_price_rp"), item.getLong("line_total_rp"), item.optString("item_id"), item.optString("menu_id")
                )
            }, json.optLong("takeaway_fee_rp"), json.getLong("total_due_rp"),
            json.getLong("paid_rp"), json.getLong("remaining_due_rp"),
            if (json.isNull("queue_number")) null else json.optInt("queue_number").takeIf { it > 0 },
            json.optString("order_status"), json.optString("payment_status"), json.optString("cancel_reason"), json.optLong("version"),
            json.optString("customer_label"),
            json.optString("created_at").takeIf { it.isNotBlank() }?.let { runCatching { java.time.OffsetDateTime.parse(it).toInstant().toEpochMilli() }.getOrNull() } ?: 0L
        )
    }

    fun list(json: JSONObject): List<QrisOrder> {
        // The server answers {"items": null} for an empty status: that is an empty list, not a failure (it hid the "(0)" counts).
        val items = json.getJSONObject("data").optJSONArray("items") ?: return emptyList()
        return (0 until items.length()).map { order(items.getJSONObject(it)) }
    }

    fun verified(json: JSONObject): QrisOrder = order(json.getJSONObject("data").getJSONObject("order"))

    fun updated(json: JSONObject): QrisOrder = order(json.getJSONObject("data"))
}

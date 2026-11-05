package com.thekujie.pos.data

import org.json.JSONObject

data class QrisOption(val name: String, val priceRp: Long)
data class QrisItem(val name: String, val quantity: Int, val notes: String, val options: List<QrisOption>, val unitPriceRp: Long, val lineTotalRp: Long)
data class QrisOrder(
    val id: String,
    val code: String,
    val tableName: String?,
    val serviceType: String,
    val items: List<QrisItem>,
    val takeawayFeeRp: Long,
    val totalDueRp: Long,
    val paidRp: Long,
    val remainingDueRp: Long,
    val queueNumber: Int?,
    val orderStatus: String = "awaiting_verification",
    val paymentStatus: String = "unpaid",
    val cancelReason: String = ""
)

data class QrisRefund(val id: String, val amountRp: Long, val reason: String, val status: String, val doneMethod: String, val doneRef: String)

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

object QrisOrderParser {
    fun order(json: JSONObject): QrisOrder {
        val table = json.optJSONObject("table")
        val items = json.getJSONArray("items")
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
                    }, item.getLong("unit_price_rp"), item.getLong("line_total_rp")
                )
            }, json.optLong("takeaway_fee_rp"), json.getLong("total_due_rp"),
            json.getLong("paid_rp"), json.getLong("remaining_due_rp"),
            if (json.isNull("queue_number")) null else json.optInt("queue_number").takeIf { it > 0 },
            json.optString("order_status"), json.optString("payment_status"), json.optString("cancel_reason")
        )
    }

    fun list(json: JSONObject): List<QrisOrder> {
        val items = json.getJSONObject("data").getJSONArray("items")
        return (0 until items.length()).map { order(items.getJSONObject(it)) }
    }

    fun verified(json: JSONObject): QrisOrder = order(json.getJSONObject("data").getJSONObject("order"))

    fun updated(json: JSONObject): QrisOrder = order(json.getJSONObject("data"))
}

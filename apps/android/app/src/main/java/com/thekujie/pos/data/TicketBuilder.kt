package com.thekujie.pos.data

import org.json.JSONArray
import org.json.JSONObject

/** Builds ECO80BT 58mm ticket lines; pure text so it is unit-testable on JVM. */
object TicketBuilder {
    const val WIDTH = 32

    fun kitchenTicket(orderCode: String, queueNumber: Int?, tableName: String?, groupName: String, itemsJson: String, reprint: Boolean): List<String> {
        val items = JSONArray(itemsJson)
        val lines = mutableListOf<String>()
        if (reprint) lines.add("*** CETAK ULANG ***")
        lines.add(if (queueNumber != null) "ANTREAN $queueNumber" else orderCode)
        lines.add(tableName?.let { "MEJA $it" } ?: "BAWA PULANG")
        lines.add("== $groupName ==")
        for (i in 0 until items.length()) {
            val item = items.getJSONObject(i)
            val belongs = item.optString("work_group_id", "")
            if (belongs.isNotBlank() && belongs != groupName) continue
            lines.add("${item.getInt("quantity")}x ${item.getString("name")}")
            val notes = item.optString("notes")
            if (notes.isNotBlank()) lines.add("   catatan: $notes")
            val options = item.optJSONArray("options")
            if (options != null) for (o in 0 until options.length()) {
                lines.add("   + ${options.getJSONObject(o).getString("name")}")
            }
        }
        return lines
    }
}

package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import com.thekujie.pos.data.LocalOrder
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.ui.TicketBuilder
import com.thekujie.pos.domain.WorkGroupProgress
import com.thekujie.pos.domain.WorkRules
import java.util.concurrent.Executors
import org.json.JSONArray
import org.json.JSONObject

class WorkQueueActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_work_queue)
        findViewById<Button>(R.id.work_refresh).setOnClickListener { refresh() }
        findViewById<Button>(R.id.work_sync).setOnClickListener { syncNow() }
        findViewById<Button>(R.id.work_emergency).setOnClickListener {
            startActivity(Intent(this, EmergencyNoteActivity::class.java))
        }
        refresh()
    }

    private fun syncNow() {
        setStatus("Sinkronisasi…")
        executor.execute {
            val repository = PosServices.repository(this)
            val result = runCatching {
                repository.syncEngine().pull()
                repository.syncEngine().push()
            }
            runOnUiThread {
                result.fold(onSuccess = { refresh() },
                    onFailure = { setStatus(it.message ?: "Sinkronisasi gagal.") })
            }
        }
    }

    private fun refresh() {
        setStatus("Memuat…")
        executor.execute {
            val repository = PosServices.repository(this)
            val result = runCatching { repository.syncEngine().pull() to repository.localOrders() }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                result.fold(onSuccess = { (_, orders) -> render(orders) },
                    onFailure = { setStatus(it.message ?: "Gagal memuat antrean.") })
            }
        }
    }

    private fun render(orders: List<LocalOrder>) {
        val container = findViewById<LinearLayout>(R.id.work_list)
        container.removeAllViews()
        val queued = orders.filter { it.orderStatus == "queued" }
        if (queued.isEmpty()) {
            setStatus("Tidak ada pesanan menunggu pengerjaan.")
            return
        }
        setStatus("")
        for (order in queued) {
            val groups = groupsFor(order)
            for (group in groups) {
                if (group.done) continue
                container.addView(card(order, group))
            }
        }
    }

    private fun groupsFor(order: LocalOrder): List<WorkGroupProgress> {
        val items = JSONArray(order.itemsJson)
        val byGroup = LinkedHashMap<String, Int>()
        for (i in 0 until items.length()) {
            val item = items.getJSONObject(i)
            val gid = item.optString("work_group_id").ifBlank { "umum" }
            byGroup[gid] = (byGroup[gid] ?: 0) + item.getInt("quantity")
        }
        return byGroup.map { (gid, qty) ->
            WorkGroupProgress(order.id, order.code, order.queueNumber, gid, gid, qty, 0, 0)
        }
    }

    private fun card(order: LocalOrder, group: WorkGroupProgress): View {
        val card = layoutInflater.inflate(R.layout.work_group_card, null) as LinearLayout
        card.findViewById<TextView>(R.id.card_title).text =
            "#${group.queueNumber ?: "?"} · ${group.orderCode} · ${group.groupName}"
        card.findViewById<TextView>(R.id.card_detail).text =
            "Jumlah: ${group.totalQty} · Dibuat: ${group.producedQty} · Diserahkan: ${group.deliveredQty}" +
                (order.tableName?.let { " · Meja $it" } ?: "")
        val produceButton = card.findViewById<Button>(R.id.card_produce)
        val deliverButton = card.findViewById<Button>(R.id.card_deliver)
        val printButton = card.findViewById<Button>(R.id.card_print)
        produceButton.isEnabled = WorkRules.canRecordProduction(group, 1)
        deliverButton.isEnabled = WorkRules.canDeliver(group)
        produceButton.setOnClickListener { enqueueWork(order, group, "work.record_production", JSONObject()
            .put("order_id", order.id).put("group_id", group.groupId)
            .put("quantity_delta", 1).put("expected_version", 1L)) }
        deliverButton.setOnClickListener { enqueueWork(order, group, "work.record_delivery", JSONObject()
            .put("order_id", order.id).put("group_id", group.groupId).put("expected_version", 2L)) }
        printButton.setOnClickListener { printTicket(order, group, reprint = false) }
        return card
    }

    private fun enqueueWork(order: LocalOrder, group: WorkGroupProgress, type: String, payload: JSONObject) {
        executor.execute {
            val repository = PosServices.repository(this)
            runCatching {
                repository.syncEngine().enqueue(type, payload)
                repository.syncEngine().push()
            }
            runOnUiThread { if (!isFinishing && !isDestroyed) refresh() }
        }
    }

    private fun printTicket(order: LocalOrder, group: WorkGroupProgress, reprint: Boolean) {
        val lines = TicketBuilder.kitchenTicket(order.code, order.queueNumber, order.tableName, group.groupName, order.itemsJson, reprint)
        executor.execute {
            PosServices.repository(this).queueTicket(order, group, lines, reprint)
            // record dispatch through the same offline-safe outbox
            PosServices.repository(this).syncEngine().enqueue("work.record_dispatch", JSONObject()
                .put("order_id", order.id).put("group_id", group.groupId)
                .put("method", if (reprint) "manual" else "printed"))
            PosServices.repository(this).syncEngine().push()
        }
        AlertDialog.Builder(this)
            .setTitle("Antre cetak")
            .setMessage(lines.joinToString("\n"))
            .setPositiveButton("Tandai tercetak") { _, _ -> markPrinted(order, group) }
            .setNeutralButton("Cetak ulang") { _, _ -> printTicket(order, group, reprint = true) }
            .show()
    }

    private fun markPrinted(order: LocalOrder, group: WorkGroupProgress) {
        executor.execute {
            PosServices.repository(this).markPrinted(order, group)
        }
    }

    private fun setStatus(text: String) {
        findViewById<TextView>(R.id.work_status).text = text
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

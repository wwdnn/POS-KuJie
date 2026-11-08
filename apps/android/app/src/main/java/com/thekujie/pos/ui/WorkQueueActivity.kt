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
import com.thekujie.pos.application.TicketPreview
import com.thekujie.pos.application.WorkCard
import com.thekujie.pos.application.WorkQueueController
import com.thekujie.pos.application.WorkState
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.WorkRules
import java.util.concurrent.Executors

class WorkQueueActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private lateinit var controller: WorkQueueController
    private var shownTicket: TicketPreview? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_work_queue)
        val repositories = PosServices.repositories(this)
        controller = WorkQueueController(repositories.fulfillment, repositories.print, repositories.sync, executor.runner())
        bind(controller, ::render)
        findViewById<Button>(R.id.work_refresh).setOnClickListener { controller.refresh() }
        findViewById<Button>(R.id.work_sync).setOnClickListener { controller.syncNow() }
        findViewById<Button>(R.id.work_emergency).setOnClickListener {
            startActivity(Intent(this, EmergencyNoteActivity::class.java))
        }
        controller.refresh()
    }

    private fun render(state: WorkState) {
        findViewById<TextView>(R.id.work_status).text = state.message
        val container = findViewById<LinearLayout>(R.id.work_list)
        container.removeAllViews()
        state.cards.forEach { container.addView(card(it)) }
        val ticket = state.ticket
        if (ticket != null && ticket !== shownTicket) showTicket(ticket)
        shownTicket = ticket
    }

    private fun card(card: WorkCard): View {
        val group = card.group
        val view = layoutInflater.inflate(R.layout.work_group_card, null) as LinearLayout
        view.findViewById<TextView>(R.id.card_title).text = "#${group.queueNumber ?: "?"} · ${group.orderCode} · ${group.groupName}"
        view.findViewById<TextView>(R.id.card_detail).text =
            "Jumlah: ${group.totalQty} · Dibuat: ${group.producedQty} · Diserahkan: ${group.deliveredQty}" +
                (card.order.tableName?.let { " · Meja $it" } ?: "")
        view.findViewById<Button>(R.id.card_produce).apply {
            isEnabled = WorkRules.canRecordProduction(group, 1)
            setOnClickListener { controller.produce(card) }
        }
        view.findViewById<Button>(R.id.card_deliver).apply {
            isEnabled = WorkRules.canDeliver(group)
            setOnClickListener { controller.deliver(card) }
        }
        view.findViewById<Button>(R.id.card_print).setOnClickListener { controller.printTicket(card, reprint = false) }
        return view
    }

    private fun showTicket(ticket: TicketPreview) {
        AlertDialog.Builder(this)
            .setTitle("Antre cetak")
            .setMessage(ticket.lines.joinToString("\n"))
            .setPositiveButton("Tandai tercetak") { _, _ -> controller.markPrinted(ticket.card); controller.dismissTicket() }
            .setNeutralButton("Cetak ulang") { _, _ -> controller.printTicket(ticket.card, reprint = true) }
            .setOnCancelListener { controller.dismissTicket() }
            .show()
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

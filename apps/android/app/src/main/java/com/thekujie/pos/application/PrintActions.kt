package com.thekujie.pos.application

import com.thekujie.pos.domain.Handover
import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.PrinterSnapshot
import com.thekujie.pos.domain.PrinterStatus
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.TextRules
import com.thekujie.pos.domain.TicketBuilder
import com.thekujie.pos.domain.WorkOrder

/** One honest line for the cashier: [text], and [done] once nothing more will change it. */
data class PrintNotice(val text: String, val done: Boolean, val bluetoothFix: Boolean = false)

/** Print button as the cashier sees it: [pair] means the tap opens Bluetooth settings instead of printing. */
data class PrintButton(val label: String, val enabled: Boolean, val pair: Boolean)

/** Print status wording. Never says "sent" unless a stored job really reached the printer. */
object PrintStatus {
    /** Why nothing can print right now, or null when the printer is ready. */
    fun blocked(p: PrinterSnapshot): PrintNotice? = when (p.status) {
        PrinterStatus.READY -> null
        PrinterStatus.NOT_PAIRED -> PrintNotice("Printer belum dipasangkan. Pasangkan di pengaturan Bluetooth.", true, true)
        PrinterStatus.BLUETOOTH_OFF -> PrintNotice("Bluetooth mati. Nyalakan di pengaturan Bluetooth.", true, true)
        PrinterStatus.NO_PERMISSION -> PrintNotice("Izin Bluetooth belum diberikan. Izinkan di Pengaturan > Printer.", true)
        PrinterStatus.NO_BLUETOOTH -> PrintNotice("Perangkat ini tidak memiliki Bluetooth.", true)
    }

    /** Honest print button: no printer paired/Bluetooth off -> "Pasangkan printer" (opens Bluetooth); other blocks -> disabled; busy -> disabled. */
    fun button(label: String, blocked: PrintNotice?, busy: Boolean) = when {
        blocked?.bluetoothFix == true -> PrintButton("Pasangkan printer", true, true)
        blocked != null -> PrintButton(label, false, false)
        else -> PrintButton(label, !busy, false)
    }

    /** Status of the tickets of [groupIds] from the stored jobs only. */
    fun tickets(jobs: List<PrintJob>, orderId: String, groupIds: List<String>): PrintNotice {
        val states = groupIds.map { PrintJobRules.handover(jobs, orderId, it) }
        return when {
            states.any { it == Handover.PRINTING } -> PrintNotice("Mencetak tiket…", false)
            states.any { it == Handover.NONE } -> PrintNotice("Menyiapkan cetak…", false)
            states.any { it == Handover.FAILED } -> PrintNotice("Gagal mencetak tiket. Cek printer lalu cetak ulang.", true)
            states.any { it == Handover.CHECK_PAPER } -> PrintNotice("Hasil cetak belum pasti. Periksa kertas.", true)
            else -> PrintNotice("Terkirim ke printer · periksa kertas", true)
        }
    }
}

/**
 * Panel-facing print requests. Everything runs on [runner] (never the UI thread): printer lookup,
 * the receipt fetch and the job decision. A missing printer is reported honestly, never faked.
 */
class PrintActions(
    private val print: PrintController,
    private val locator: PrinterLocator,
    private val orders: OrderRepository,
    private val runner: (() -> Unit) -> Unit,
    /** Active receipt template (cached, never blocks on the network) and the signed-in cashier's name. */
    private val template: () -> com.thekujie.pos.domain.ReceiptTemplate = { com.thekujie.pos.domain.ReceiptTemplate.LEGACY },
    private val cashier: () -> String = { "" },
    /** Cached kitchen template of a group; null (offline, never synced) keeps the old group-id header. */
    private val ticketTemplate: (String) -> com.thekujie.pos.domain.TicketTemplate? = { null },
) {
    /** Opens Android Bluetooth settings (wired by the shell); a no-op in tests. */
    var openBluetoothSettings: () -> Unit = {}

    /** Current printer state, for panels that show it before any print is attempted. */
    fun printer(): PrinterSnapshot = locator.snapshot()

    /**
     * Calls [onNotice] now and on every job change until every ticket of [order] has a NEW outcome (one per group),
     * so an older job never reads as the result of this tap. Unsubscribes itself when final.
     */
    fun watch(order: WorkOrder, onNotice: (PrintNotice) -> Unit) {
        PrintStatus.blocked(locator.snapshot())?.let { return onNotice(it) }
        val groups = order.items.map { it.groupId.ifBlank { "umum" } }.distinct()
        val start = print.state.value.outcomeSeq
        var finished = false
        var stop: () -> Unit = {}
        stop = print.state.collect { s ->
            if (finished) return@collect
            val n = PrintStatus.tickets(s.jobs, order.id, groups)
            val final = n.done && s.outcomeSeq - start >= groups.size
            onNotice(if (n.done && !final) PrintNotice("Mencetak tiket…", false) else n)
            if (final) { finished = true; stop() }
        }
        if (finished) stop()
    }

    private fun withPrinter(block: (String) -> Unit) {
        val printer = locator.snapshot()
        if (printer.status != PrinterStatus.READY) print.say(printer.message) else block(printer.address)
    }

    fun ticket(order: WorkOrder, groupId: String) = runner {
        withPrinter { address ->
            print.printFor(order.id, groupId, PrintJobKind.KITCHEN_TICKET, TicketBuilder.kitchenTicket(order, groupId, false, runCatching { ticketTemplate(groupId) }.getOrNull()), order.queueNumber, address)
        }
    }

    /** Receipt for a queued order: the priced lines come from the server order. */
    fun receipt(orderId: String, code: String, time: String) = runner {
        withPrinter { address ->
            val order = runCatching { orders.get(code) }.getOrNull() ?: return@withPrinter print.say("Gagal memuat pesanan untuk struk. Cek koneksi.")
            print.printFor(orderId, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, false, template(), cashier()), order.queueNumber, address)
        }
    }

    /** Riwayat: always a labeled CETAK ULANG, the sale was long since handed over. */
    fun reprintReceipt(orderId: String, order: QrisOrder, time: String) = runner {
        withPrinter { address ->
            print.printFor(orderId, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, true, template(), cashier()), order.queueNumber, address, forceReprint = true)
        }
    }

    /** Table QR on paper: raster QR plus the table name. */
    fun tableQr(name: String, url: String) = runner {
        withPrinter { print.enqueueTicket(listOf(TicketBuilder.qrMarker(url), "MEJA ${TextRules.stripControl(name)}"), null, it, PrintJobKind.TABLE_QR) }
    }

    fun testPrint() = runner { withPrinter { print.testPrint(it) } }

    /** POS success screen: one ticket per work group of the sale just made (a second tap reprints, labeled). */
    fun tickets(order: WorkOrder) = order.items.map { it.groupId.ifBlank { "umum" } }.distinct().forEach { ticket(order, it) }

    /** Receipt built locally from the sale just made, no fetch. */
    fun receiptOf(order: QrisOrder, time: String = "") = runner {
        withPrinter { address ->
            print.printFor(order.id, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, false, template(), cashier()), order.queueNumber, address)
        }
    }
}

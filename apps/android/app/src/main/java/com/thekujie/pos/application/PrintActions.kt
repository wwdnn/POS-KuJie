package com.thekujie.pos.application

import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrinterStatus
import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.TicketBuilder
import com.thekujie.pos.domain.WorkOrder

/**
 * Panel-facing print requests. Everything runs on [runner] (never the UI thread): printer lookup,
 * the receipt fetch and the job decision. A missing printer is reported honestly, never faked.
 */
class PrintActions(
    private val print: PrintController,
    private val locator: PrinterLocator,
    private val orders: OrderRepository,
    private val runner: (() -> Unit) -> Unit,
) {
    private fun withPrinter(block: (String) -> Unit) {
        val printer = locator.snapshot()
        if (printer.status != PrinterStatus.READY) print.say(printer.message) else block(printer.address)
    }

    fun ticket(order: WorkOrder, groupId: String) = runner {
        withPrinter { address ->
            print.printFor(order.id, groupId, PrintJobKind.KITCHEN_TICKET, TicketBuilder.kitchenTicket(order, groupId, false), order.queueNumber, address)
        }
    }

    /** Receipt for a queued order: the priced lines come from the server order. */
    fun receipt(orderId: String, code: String, time: String) = runner {
        withPrinter { address ->
            val order = runCatching { orders.get(code) }.getOrNull() ?: return@withPrinter print.say("Gagal memuat pesanan untuk struk. Cek koneksi.")
            print.printFor(orderId, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, false), order.queueNumber, address)
        }
    }

    /** Riwayat: always a labeled CETAK ULANG, the sale was long since handed over. */
    fun reprintReceipt(orderId: String, order: QrisOrder, time: String) = runner {
        withPrinter { address ->
            print.printFor(orderId, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, true), order.queueNumber, address, forceReprint = true)
        }
    }

    fun testPrint() = runner { withPrinter { print.testPrint(it) } }

    /** POS success screen: one ticket per work group of the sale just made (a second tap reprints, labeled). */
    fun tickets(order: WorkOrder) = order.items.map { it.groupId.ifBlank { "umum" } }.distinct().forEach { ticket(order, it) }

    /** Receipt built locally from the sale just made, no fetch. */
    fun receiptOf(order: QrisOrder, time: String = "") = runner {
        withPrinter { address ->
            print.printFor(order.id, null, PrintJobKind.RECEIPT, TicketBuilder.receipt(order, time, false), order.queueNumber, address)
        }
    }
}

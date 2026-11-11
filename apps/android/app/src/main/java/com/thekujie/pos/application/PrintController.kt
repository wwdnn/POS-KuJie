package com.thekujie.pos.application

import com.thekujie.pos.data.printer.AttemptResult
import com.thekujie.pos.data.printer.EscPosEncoder
import com.thekujie.pos.data.printer.PrintJobStore
import com.thekujie.pos.data.printer.PrinterTransport
import com.thekujie.pos.data.printer.PrinterTransportFactory
import com.thekujie.pos.domain.PrintJob
import com.thekujie.pos.domain.PrintJobKind
import com.thekujie.pos.domain.PrintJobRules
import com.thekujie.pos.domain.PrintJobState
import com.thekujie.pos.domain.TicketAction
import com.thekujie.pos.domain.TicketBuilder
import java.io.IOException

/** Where the ECO80BT is right now; JVM tests substitute a fake. */
fun interface PrinterLocator { fun snapshot(): com.thekujie.pos.domain.PrinterSnapshot }

/**
 * Prints queued jobs on ONE background thread. Every caller request gets a request id; stale
 * responses can never win because state only moves forward along the job state machine.
 * UNKNOWN outcomes (link lost during write) stop all retries — only an explicit staff
 * reprint prints that ticket again, and a reprint keeps the same queue number.
 */
class PrintController(
    private val store: PrintJobStore,
    private val transportFactory: PrinterTransportFactory,
    private val ids: IdGenerator,
    private val now: () -> Long = System::currentTimeMillis,
    private val runner: (() -> Unit) -> Unit,
    /** Image marker -> raster (logo download, QR). Runs on the worker; null or a throw prints without the image. */
    private val images: (String) -> com.thekujie.pos.data.printer.Raster? = { null },
) {
    /** Minimal mutable StateFlow: same subscribe/value contract without a coroutines dependency. */
    class StateFlow<S>(initial: S) {
        @Volatile private var current: S = initial
        private val lock = Any()
        private val subscribers = mutableListOf<(S) -> Unit>()
        val value: S get() = current
        /** Returns the unsubscribe handle: a long-lived controller must not keep a dead Activity alive. */
        fun collect(onEach: (S) -> Unit): () -> Unit { synchronized(lock) { subscribers.add(onEach) }; onEach(current); return { synchronized(lock) { subscribers.remove(onEach) } } }
        fun set(next: S) {
            synchronized(lock) { current = next; subscribers.toList() }.forEach { it(next) }
        }
    }

    data class ScreenState(
        val requestId: String = "",
        val busy: Boolean = false,
        val lastOutcome: String = "",
        /** Bumps on every new outcome so the UI toasts repeated identical messages too. */
        val outcomeSeq: Int = 0,
        val jobs: List<PrintJob> = emptyList(),
    )

    private val stateFlow = StateFlow(ScreenState())
    val state: StateFlow<ScreenState> get() = stateFlow

    init { runner { recover() } }

    /** Called once at startup: PRINTING jobs from a dead process become UNKNOWN, never reprinted. */
    fun recover() {
        val recovered = store.recoverInterrupted(now())
        publish { it.copy(jobs = store.all()) }
        if (recovered.isNotEmpty()) say("${recovered.size} cetakan status tidak diketahui, perlu periksa manual")
    }

    fun enqueueTicket(lines: List<String>, queueNumber: Int?, printerAddress: String, kind: PrintJobKind = PrintJobKind.KITCHEN_TICKET, orderId: String? = null, groupId: String? = null) {
        val requestId = ids.next()
        publish { it.copy(requestId = requestId, busy = true) }
        runner { runJob(newJob(requestId, lines, queueNumber, printerAddress, kind).copy(orderId = orderId, groupId = groupId)) }
    }

    /** Re-read the store so the UI shows jobs written by another controller instance. */
    fun refresh() = runner { publish { it.copy(jobs = store.all()) } }

    /**
     * FR74 emergency path: staff handed the work order over by hand. Recorded with the job; a MANUAL
     * job is never retried or reprinted when the printer recovers. Runs on the worker so it queues behind any print.
     */
    fun markManual(jobId: String, receiver: String, staff: String) {
        PrintJobRules.manualError(receiver, staff)?.let { return say(it) }
        runner {
            val job = store.find(jobId)
            if (job == null || !PrintJobRules.mayMarkManual(job)) return@runner say("Tiket tidak bisa ditandai manual")
            val t = now()
            store.save(job.copy(state = PrintJobState.MANUAL, manualReceiver = receiver.trim(), manualStaff = staff.trim(), manualAt = t, updatedAt = t))
            publish { it.copy(jobs = store.all()) }
            say("Penyerahan manual dicatat")
        }
    }

    fun testPrint(printerAddress: String) {
        enqueueTicket(listOf("TheKujie", "TES PRINTER", "OK"), queueNumber = null, printerAddress = printerAddress, kind = PrintJobKind.TEST_PRINT)
    }

    fun retry(jobId: String, printerAddress: String) {
        val job = store.find(jobId) ?: return
        if (!PrintJobRules.manualRetry(job)) return say("Cetakan tidak bisa dicoba ulang otomatis")
        runner { runJob(job.copy(state = PrintJobState.PENDING, printerAddress = printerAddress, updatedAt = now())) }
    }

    /** Staff-driven reprint: new job, SAME queue number, ticket marked CETAK ULANG. */
    fun reprint(jobId: String, linesWithReprintMarker: List<String>, printerAddress: String) {
        val job = store.find(jobId) ?: return
        if (!PrintJobRules.mayReprint(job)) return say("Cetakan masih berjalan")
        val newId = ids.next()
        publish { it.copy(busy = true) }
        runner { runJob(PrintJobRules.reprintOf(job.copy(lines = linesWithReprintMarker), newId, printerAddress, now())) }
    }

    /** UI-visible message that is not a job outcome (printer missing, request refused). */
    fun say(text: String) = publish { it.copy(busy = false, lastOutcome = text, outcomeSeq = it.outcomeSeq + 1) }

    /**
     * One entry point for order tickets/receipts. The decision (print / labeled reprint / busy) is taken ON the worker,
     * so two quick taps can never both print: the second sees the first job already stored. [lines] are fresh content;
     * a stored ticket reprints its own original lines. [forceReprint] (Riwayat) always labels CETAK ULANG.
     */
    fun printFor(orderId: String, groupId: String?, kind: PrintJobKind, lines: List<String>, queueNumber: Int?, printerAddress: String, forceReprint: Boolean = false) {
        val requestId = ids.next()
        publish { it.copy(requestId = requestId, busy = true) }
        runner {
            val jobs = store.all()
            val source = PrintJobRules.reprintSource(jobs, orderId, groupId)
            val marked = TicketBuilder.withReprintMarker(if (kind == PrintJobKind.KITCHEN_TICKET && source != null) source.lines else lines)
            when {
                PrintJobRules.ticketAction(jobs, orderId, groupId) == TicketAction.BUSY -> say("Cetakan masih berjalan")
                source != null && (forceReprint || PrintJobRules.ticketAction(jobs, orderId, groupId) == TicketAction.REPRINT) ->
                    runJob(PrintJobRules.reprintOf(source.copy(lines = marked), ids.next(), printerAddress, now()))
                forceReprint -> runJob(PrintJobRules.reprintOf(newJob(requestId, marked, queueNumber, printerAddress, kind).copy(orderId = orderId, groupId = groupId), ids.next(), printerAddress, now()))
                else -> runJob(newJob(requestId, lines, queueNumber, printerAddress, kind).copy(orderId = orderId, groupId = groupId))
            }
        }
    }

    private fun newJob(requestId: String, lines: List<String>, queueNumber: Int?, printerAddress: String, kind: PrintJobKind): PrintJob {
        val id = ids.next()
        return PrintJob(id = id, requestId = requestId, kind = kind, lines = lines, queueNumber = queueNumber,
            printerAddress = printerAddress, state = PrintJobState.PENDING, createdAt = now(), updatedAt = now())
    }

    private fun runJob(job: PrintJob) {
        val encoder = EscPosEncoder()
        var current = job.copy(state = PrintJobState.PRINTING, attempts = job.attempts + 1, updatedAt = now())
        store.save(current)
        publish { it.copy(jobs = store.all()) }
        when (val result = attempt(current, encoder)) {
            is AttemptResult.Success -> current = current.copy(state = PrintJobState.SUCCESS, lastError = null, updatedAt = now())
            is AttemptResult.Failed -> current = current.copy(state = PrintJobState.FAILED, lastError = result.error, updatedAt = now())
            is AttemptResult.Unknown -> current = current.copy(state = PrintJobState.UNKNOWN, lastError = result.error, updatedAt = now())
        }
        store.save(current)
        // Auto-retry ONLY confirmed pre-write failures, bounded by maxAttempts.
        if (PrintJobRules.autoRetry(current)) return runJob(current)
        publish { it.copy(busy = false, jobs = store.all()) }
        say(outcomeText(current))
    }

    /** One physical attempt. Write path failures are UNKNOWN by spec; only connect failures are FAILED. */
    private fun attempt(job: PrintJob, encoder: EscPosEncoder): AttemptResult {
        // Encode (and fetch images) before connecting: a slow logo download must not hold the Bluetooth link open.
        val payload = encoder.encodeTicket(job.lines) { marker -> runCatching { images(marker) }.getOrNull() }
        var link: PrinterTransport? = null
        try {
            link = transportFactory.open(job.printerAddress)
        } catch (e: IOException) {
            return AttemptResult.Failed(e.message ?: "Printer tidak terjangkau")
        }
        return try {
            link.write(payload)
            link.flush()
            link.close()
            AttemptResult.Success
        } catch (e: IOException) {
            runCatching { link.close() }
            AttemptResult.Unknown(e.message ?: "Sambungan terputus saat mencetak")
        }
    }

    private fun outcomeText(job: PrintJob): String = when (job.state) {
        PrintJobState.SUCCESS -> "Cetakan berhasil"
        PrintJobState.FAILED -> "Cetak gagal: ${job.lastError ?: "printer tidak merespons"} (percobaan ${job.attempts}/${job.maxAttempts})"
        PrintJobState.UNKNOWN -> "Status cetak tidak diketahui. Periksa printer; cetak ulang bila perlu."
        PrintJobState.MANUAL -> "Penyerahan manual dicatat"
        else -> ""
    }

    private fun publish(reduce: (ScreenState) -> ScreenState) = stateFlow.set(reduce(stateFlow.value))
}

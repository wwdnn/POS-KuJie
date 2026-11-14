package com.thekujie.pos.domain

/**
 * Print job for the ECO80BT pipeline. Persisted as-is (payload snapshot) so a job survives
 * restart and can be reprinted with the SAME queue number; only staff decide a reprint.
 */
data class PrintJob(
    val id: String,
    val requestId: String,
    val kind: PrintJobKind,
    val lines: List<String>,
    val queueNumber: Int?,
    val printerAddress: String,
    val state: PrintJobState,
    val attempts: Int = 0,
    val maxAttempts: Int = 3,
    val reprint: Boolean = false,
    /** Root job id of the original print; a reprint of a reprint still points at the root. */
    val originalJobId: String? = null,
    val createdAt: Long,
    val updatedAt: Long,
    val lastError: String? = null,
    /** Work order and group this ticket/receipt belongs to (null for test prints). */
    val orderId: String? = null,
    val groupId: String? = null,
    /** FR74 emergency path: staff delivered the work order by hand; recorded with the job. */
    val manualReceiver: String? = null,
    val manualStaff: String? = null,
    val manualAt: Long? = null,
)

enum class PrintJobState { PENDING, PRINTING, SUCCESS, FAILED, UNKNOWN, MANUAL }

enum class PrintJobKind { KITCHEN_TICKET, RECEIPT, TEST_PRINT, TABLE_QR }

object PrintJobRules {

    /**
     * Only a confirmed connect failure auto-retries. UNKNOWN (link lost during write/close)
     * is never auto-retried: the paper may already have the ticket, a silent second copy
     * would hand out a duplicate.
     */
    fun autoRetry(job: PrintJob): Boolean = job.state == PrintJobState.FAILED && job.attempts < job.maxAttempts

    /** Manual retry is offered for the same situation as auto-retry (operator pressed "coba lagi"). */
    fun manualRetry(job: PrintJob): Boolean = autoRetry(job)

    /** Reprint is allowed on any finished job (success, failed, or unknown) with the same queue number. */
    fun mayReprint(job: PrintJob): Boolean = job.state == PrintJobState.SUCCESS || job.state == PrintJobState.FAILED || job.state == PrintJobState.UNKNOWN || job.state == PrintJobState.MANUAL

    /** New pending job that reuses the queue number and lines; TicketBuilder marks it "CETAK ULANG". */
    fun reprintOf(job: PrintJob, newId: String, printerAddress: String, now: Long, maxAttempts: Int = 3): PrintJob = PrintJob(
        id = newId,
        requestId = newId,
        kind = job.kind,
        lines = job.lines,
        queueNumber = job.queueNumber,
        printerAddress = printerAddress,
        state = PrintJobState.PENDING,
        attempts = 0,
        maxAttempts = maxAttempts,
        reprint = true,
        originalJobId = job.originalJobId ?: job.id,
        orderId = job.orderId,
        groupId = job.groupId,
        createdAt = now,
        updatedAt = now,
    )

    /** A job left PRINTING by a dead process: nobody knows whether the paper came out. */
    fun interrupted(job: PrintJob, now: Long): PrintJob = job.copy(state = PrintJobState.UNKNOWN, lastError = "Terputus saat aplikasi mati", updatedAt = now)

    /** Manual handover is only for a job whose paper outcome is not confirmed good: FAILED or UNKNOWN. */
    fun mayMarkManual(job: PrintJob): Boolean = job.state == PrintJobState.FAILED || job.state == PrintJobState.UNKNOWN

    fun manualError(receiver: String, staff: String): String? = when {
        receiver.isBlank() -> "Isi nama penerima tiket."
        staff.isBlank() -> "Isi nama petugas."
        else -> null
    }

    /** Receipts use groupId = null; tickets use the work group id. */
    private fun tickets(jobs: List<PrintJob>, orderId: String, groupId: String?) =
        jobs.filter { it.kind == (if (groupId == null) PrintJobKind.RECEIPT else PrintJobKind.KITCHEN_TICKET) && it.orderId == orderId && it.groupId == groupId }

    private fun inFlight(job: PrintJob) = job.state == PrintJobState.PENDING || job.state == PrintJobState.PRINTING

    /** FR74: has this group's work order been handed to the kitchen/bar? Printed OR recorded manual counts. */
    fun handover(jobs: List<PrintJob>, orderId: String, groupId: String?): Handover {
        val t = tickets(jobs, orderId, groupId)
        return when {
            t.isEmpty() -> Handover.NONE
            t.any { it.state == PrintJobState.SUCCESS } -> Handover.SENT
            t.any { it.state == PrintJobState.MANUAL } -> Handover.MANUAL
            inFlight(t.maxBy { it.createdAt }) -> Handover.PRINTING
            t.any { it.state == PrintJobState.UNKNOWN } -> Handover.CHECK_PAPER
            else -> Handover.FAILED
        }
    }

    /** Never PRINT over a ticket that may already be on paper: SENT/MANUAL/CHECK_PAPER only allow a labeled REPRINT. */
    fun ticketAction(jobs: List<PrintJob>, orderId: String, groupId: String?): TicketAction =
        when (handover(jobs, orderId, groupId)) {
            Handover.NONE, Handover.FAILED -> TicketAction.PRINT
            Handover.PRINTING -> TicketAction.BUSY
            Handover.SENT, Handover.MANUAL, Handover.CHECK_PAPER ->
                if (tickets(jobs, orderId, groupId).any(::inFlight)) TicketAction.BUSY else TicketAction.REPRINT
        }

    /** Job a staff reprint copies: newest finished ticket of the group. */
    fun reprintSource(jobs: List<PrintJob>, orderId: String, groupId: String?): PrintJob? =
        tickets(jobs, orderId, groupId).filter(::mayReprint).maxByOrNull { it.createdAt }

    /** Newest FAILED/UNKNOWN ticket of the group: the one a manual handover settles. */
    fun openJob(jobs: List<PrintJob>, orderId: String, groupId: String?): PrintJob? =
        tickets(jobs, orderId, groupId).filter(::mayMarkManual).maxByOrNull { it.createdAt }

    /** Manual handover record to show beside the group (newest wins). */
    fun manualJob(jobs: List<PrintJob>, orderId: String, groupId: String?): PrintJob? =
        tickets(jobs, orderId, groupId).filter { it.state == PrintJobState.MANUAL }.maxByOrNull { it.manualAt ?: it.updatedAt }

    /** One newest open job per group whose work order is neither printed nor handed manually. */
    fun unresolved(jobs: List<PrintJob>): List<PrintJob> =
        jobs.filter { it.kind == PrintJobKind.KITCHEN_TICKET && it.orderId != null && it.groupId != null }
            .map { it.orderId!! to it.groupId!! }.distinct()
            .filter { (o, g) -> handover(jobs, o, g).let { it == Handover.FAILED || it == Handover.CHECK_PAPER } }
            .mapNotNull { (o, g) -> openJob(jobs, o, g) }
            .sortedBy { it.createdAt }

    /** Closing emergency acknowledgement: only a control added next to ClosingRules, never replacing it. */
    fun closingAckError(unresolvedCount: Int, acknowledged: Boolean): String? =
        if (unresolvedCount > 0 && !acknowledged) "Centang pengakuan tiket kerja yang belum pasti sampai." else null
}

enum class Handover { NONE, PRINTING, SENT, MANUAL, CHECK_PAPER, FAILED }

enum class TicketAction { PRINT, REPRINT, BUSY }

/** What Pengaturan > Printer can honestly say about the ECO80BT right now. */
enum class PrinterStatus { NO_BLUETOOTH, BLUETOOTH_OFF, NO_PERMISSION, NOT_PAIRED, READY }

data class PrinterSnapshot(val status: PrinterStatus, val name: String = "", val address: String = "") {
    val message: String get() = when (status) {
        PrinterStatus.NO_BLUETOOTH -> "Perangkat ini tidak memiliki Bluetooth."
        PrinterStatus.NO_PERMISSION -> "Izin Bluetooth belum diberikan. Izinkan agar printer dapat dicari."
        PrinterStatus.BLUETOOTH_OFF -> "Bluetooth mati. Nyalakan Bluetooth lalu coba lagi."
        PrinterStatus.NOT_PAIRED -> "Printer ECO80BT belum dipasangkan. Pasangkan dari pengaturan Bluetooth Android."
        PrinterStatus.READY -> "$name terpasang. Cetak tes untuk memastikan kertas keluar."
    }
}

object PrinterRules {
    fun snapshot(hasAdapter: Boolean, enabled: Boolean, granted: Boolean, name: String?, address: String?): PrinterSnapshot = when {
        !hasAdapter -> PrinterSnapshot(PrinterStatus.NO_BLUETOOTH)
        !granted -> PrinterSnapshot(PrinterStatus.NO_PERMISSION)
        !enabled -> PrinterSnapshot(PrinterStatus.BLUETOOTH_OFF)
        address == null -> PrinterSnapshot(PrinterStatus.NOT_PAIRED)
        else -> PrinterSnapshot(PrinterStatus.READY, name.orEmpty().ifBlank { "ECO80BT" }, address)
    }
}

package com.thekujie.pos.domain

import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/** One Riwayat row: a paid order as the server lists it. */
data class Transaction(
    val orderId: String, val code: String, val place: String, val queueNumber: Int, val serviceType: String, val orderStatus: String,
    val method: String, val totalRp: Long, val refundPendingRp: Long, val refundDoneRp: Long, val createdAt: OffsetDateTime,
    val customerLabel: String = "",
)

data class TransactionPage(val items: List<Transaction>, val nextCursor: String?)

enum class HistoryTone { SUCCESS, ATTENTION, INFO }

/** Mockup `recordStatus`: refund state wins over the order state. */
data class HistoryStatus(val label: String, val tone: HistoryTone, val icon: String)

object HistoryRules {
    private val zone: ZoneId = ZoneId.of("Asia/Jakarta")
    private val clock = DateTimeFormatter.ofPattern("HH.mm", Locale.US)
    private val day = DateTimeFormatter.ofPattern("d MMM yyyy", Locale.forLanguageTag("id-ID"))

    fun time(t: Transaction) = t.createdAt.atZoneSameInstant(zone).format(clock)
    fun date(t: Transaction) = t.createdAt.atZoneSameInstant(zone).format(day)
    fun today(now: OffsetDateTime = OffsetDateTime.now()) = now.atZoneSameInstant(zone).format(day)

    fun place(t: Transaction) = t.place.ifBlank { t.customerLabel }.ifBlank { if (t.serviceType == "takeaway") "Takeaway" else "Dine in" }
    fun queue(t: Transaction) = if (t.queueNumber > 0) "A-" + t.queueNumber.toString().padStart(2, '0') else "Tanpa antrean"
    fun method(t: Transaction) = if (t.method == "cash") "Tunai" else "QRIS"
    fun refundWaiting(t: Transaction) = t.refundPendingRp > 0

    /** Mockup `printStatus`: the receipt print history of one order, newest job first. */
    fun printLabel(jobs: List<PrintJob>, orderId: String): String {
        val job = jobs.filter { it.orderId == orderId && it.kind == PrintJobKind.RECEIPT }.maxByOrNull { it.createdAt } ?: return "Belum ada cetakan"
        val state = when (job.state) { PrintJobState.SUCCESS -> "Berhasil"; PrintJobState.FAILED -> "Gagal"; PrintJobState.MANUAL -> "Manual"; PrintJobState.UNKNOWN -> "Perlu diperiksa"; else -> "Menunggu" }
        val at = java.time.Instant.ofEpochMilli(job.createdAt).atZone(zone).format(clock)
        return "$at · ${if (job.reprint) "CETAK ULANG" else "Cetak pertama"} · $state"
    }

    fun status(t: Transaction) = when {
        t.refundPendingRp > 0 -> HistoryStatus("Refund menunggu", HistoryTone.ATTENTION, "clock")
        t.refundDoneRp > 0 -> HistoryStatus("Refund selesai", HistoryTone.INFO, "undo")
        t.orderStatus == "completed" -> HistoryStatus("Selesai", HistoryTone.SUCCESS, "check")
        t.orderStatus == "cancelled" && t.serviceType == "reserve" -> HistoryStatus("Batal saat closing", HistoryTone.INFO, "receipt")
        t.orderStatus == "cancelled" -> HistoryStatus("Dibatalkan", HistoryTone.INFO, "receipt")
        else -> HistoryStatus("Diproses", HistoryTone.INFO, "receipt")
    }
}

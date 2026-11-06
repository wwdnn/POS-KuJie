package com.thekujie.pos.ui

import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.data.QrisOrder
import com.thekujie.pos.data.QrisRefund
import java.text.NumberFormat
import java.util.Locale
import java.util.concurrent.Executors

class QrisVerificationActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val handler = Handler(Looper.getMainLooper())
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))
    private lateinit var content: LinearLayout
    private var selected: QrisOrder? = null
    private var loading = false
    private var verifying = false
    private var status = "awaiting_verification"
    private var isAdmin = false
    private val issues = mutableMapOf<String, String>()
    private val poll = object : Runnable {
        override fun run() {
            if (selected == null) loadOrders(false)
            handler.postDelayed(this, 5000)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        content = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(32, 24, 32, 24)
        }
        setContentView(ScrollView(this).apply { addView(content) })
        showList(emptyList(), "Memuat pesanan…")
        executor.execute {
            val admin = runCatching { PosServices.repository(this).currentStaff()?.role == "ADMIN" }.getOrDefault(false)
            runOnUiThread { isAdmin = admin }
        }
    }

    override fun onResume() {
        super.onResume()
        handler.post(poll)
    }

    override fun onPause() {
        handler.removeCallbacks(poll)
        super.onPause()
    }

    private fun label(value: String, size: Float = 18f): TextView = TextView(this).apply {
        text = value
        textSize = size
        setPadding(0, 8, 0, 8)
    }

    private fun button(value: String, action: () -> Unit): Button = Button(this).apply {
        text = value
        setOnClickListener { action() }
    }

    private fun showList(orders: List<QrisOrder>, message: String = "") {
        content.removeAllViews()
        content.addView(label("Pesanan kasir", 26f))
        listOf("awaiting_verification" to "Menunggu verifikasi", "expired" to "Kedaluwarsa", "cancelled" to "Batal", "queued" to "Lunas").forEach { (key, title) ->
            content.addView(button(if (status == key) "● $title" else title) { status = key; loadOrders(true) })
        }
        content.addView(button("Muat ulang") { loadOrders(true) })
        if (message.isNotBlank()) content.addView(label(message))
        if (orders.isEmpty() && message.isBlank()) content.addView(label("Belum ada pesanan pada status ini."))
        orders.forEach { order ->
            val location = order.tableName ?: "Takeaway"
            val remaining = if (order.paidRp > 0) " · Sisa ${rupiah.format(order.remainingDueRp)}" else ""
            content.addView(button("${order.code} · $location · ${rupiah.format(order.totalDueRp)}$remaining") {
                loadOrder(order.code)
            })
        }
    }

    private fun loadOrders(manual: Boolean) {
        if (loading) return
        loading = true
        executor.execute {
            val requestedStatus = status
            val result = runCatching { PosServices.repository(this).orders(requestedStatus) }
            runOnUiThread {
                loading = false
                if (isFinishing || isDestroyed || selected != null || requestedStatus != status) return@runOnUiThread
                result.fold({ showList(it) }, { if (manual) showList(emptyList(), it.message ?: "Gagal memuat pesanan.") })
            }
        }
    }

    private fun loadOrder(code: String) {
        selected = QrisOrder("", code, null, "", emptyList(), 0, 0, 0, 0, null)
        content.removeAllViews()
        content.addView(label("Memuat $code…"))
        executor.execute {
            val result = runCatching { PosServices.repository(this).order(code) }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                result.fold({ selected = it; showDetail(it) }, {
                    selected = null
                    showList(emptyList(), it.message ?: "Gagal memuat pesanan.")
                })
            }
        }
    }

    private fun showDetail(order: QrisOrder, message: String = "") {
        content.removeAllViews()
        content.addView(button("← Kembali ke daftar") { selected = null; loadOrders(true) })
        content.addView(label("${order.code} · ${order.tableName ?: "Takeaway"}", 26f))
        order.items.forEach { item ->
            content.addView(label("${item.quantity} × ${item.name} · ${rupiah.format(item.lineTotalRp)}"))
            item.options.forEach { content.addView(label("  ${it.name} · ${rupiah.format(it.priceRp)}", 14f)) }
            if (item.notes.isNotBlank()) content.addView(label("Catatan: ${item.notes}", 14f))
        }
        content.addView(label("Subtotal: ${rupiah.format(order.totalDueRp - order.takeawayFeeRp)}"))
        content.addView(label("Biaya takeaway: ${rupiah.format(order.takeawayFeeRp)}"))
        content.addView(label("Total: ${rupiah.format(order.totalDueRp)}"))
        content.addView(label("Sudah dibayar: ${rupiah.format(order.paidRp)}"))
        content.addView(label("Sisa tagihan: ${rupiah.format(order.remainingDueRp)}", 22f))
        content.addView(label("Status: ${order.orderStatus} · pembayaran ${order.paymentStatus}"))
        if (order.cancelReason.isNotBlank()) content.addView(label("Alasan batal: ${order.cancelReason}"))
        if (message.isNotBlank()) content.addView(label(message))
        if (order.orderStatus == "expired" || (order.orderStatus == "cancelled" && order.paymentStatus == "not_found")) {
            content.addView(button("Terima pembayaran terlambat") { paymentDialog(order) })
        }
        if (order.orderStatus == "queued" || order.paymentStatus == "verified") {
            content.addView(button("Pembayaran ganda") { doublePaymentDialog(order) })
            content.addView(button("Refund") { loadRefunds(order) })
            if (isAdmin) content.addView(button("Koreksi") { correctionDialog(order) })
            else content.addView(button("Catat masalah item") { issueDialog(order) })
            issues[order.id]?.let { content.addView(label("Masalah item sementara: $it")) }
            return
        }
        if (order.paymentStatus == "not_found") {
            content.addView(button("Pelanggan bayar ulang") { showDetail(order, "Tunggu klaim atau bukti pembayaran baru, lalu verifikasi seperti biasa.") })
            content.addView(button("Batalkan pesanan") { cancelDialog(order) })
        } else if (order.orderStatus == "awaiting_verification") {
            content.addView(button("Tandai tidak ditemukan") { changeOrder(order) { PosServices.repository(this).markNotFound(order.id) } })
        }
        if (order.remainingDueRp <= 0 || order.orderStatus != "awaiting_verification") return
        val reference = EditText(this).apply { hint = "Referensi QRIS"; inputType = InputType.TYPE_CLASS_TEXT }
        val amount = EditText(this).apply {
            hint = "Nominal diterima (Rp)"
            inputType = InputType.TYPE_CLASS_NUMBER
            setText(order.remainingDueRp.toString())
        }
        content.addView(reference)
        content.addView(amount)
        val verify = button("Verifikasi") {
            val ref = reference.text.toString().trim()
            val paid = amount.text.toString().toLongOrNull()
            when {
                ref.isBlank() -> reference.error = "Referensi QRIS wajib diisi."
                paid == null || paid <= 0 || paid > order.remainingDueRp ->
                    amount.error = "Nominal harus lebih dari Rp0 dan paling banyak sisa tagihan."
                else -> {
                    verifyPayment(order, ref, paid)
                }
            }
        }
        content.addView(verify)
    }

    private fun changeOrder(order: QrisOrder, action: () -> QrisOrder) {
        if (verifying) return
        verifying = true
        executor.execute {
            val result = runCatching(action)
            runOnUiThread {
                verifying = false
                if (isFinishing || isDestroyed) return@runOnUiThread
                result.fold({ selected = it; showDetail(it); if (it.paymentStatus == "not_found") notFoundChoices(it); if (it.queueNumber != null && order.queueNumber == null) showQueue(it) },
                    { showDetail(order, it.message ?: "Aksi gagal.") })
            }
        }
    }

    private fun notFoundChoices(order: QrisOrder) {
        AlertDialog.Builder(this).setTitle("Pembayaran tidak ditemukan")
            .setItems(arrayOf("Pelanggan bayar ulang", "Batalkan pesanan")) { _, choice ->
                if (choice == 0) showDetail(order, "Tunggu pelanggan membayar ulang lalu verifikasi penerimaan.") else cancelDialog(order)
            }.show()
    }

    private fun form(vararg fields: Pair<String, Int>): Pair<LinearLayout, List<EditText>> {
        val layout = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(32, 8, 32, 8) }
        val inputs = fields.map { (hint, type) -> EditText(this).apply { this.hint = hint; inputType = type; layout.addView(this) } }
        return layout to inputs
    }

    private fun cancelDialog(order: QrisOrder) {
        val (view, inputs) = form("Alasan pembatalan" to InputType.TYPE_CLASS_TEXT)
        val dialog = AlertDialog.Builder(this).setTitle("Batalkan pesanan").setView(view)
            .setNegativeButton("Kembali", null).setPositiveButton("Batalkan", null).create()
        dialog.setOnShowListener { dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
            val reason = inputs[0].text.toString().trim()
            if (reason.isBlank()) inputs[0].error = "Alasan wajib diisi." else { dialog.dismiss(); changeOrder(order) { PosServices.repository(this).cancelNotFound(order.id, reason) } }
        } }
        dialog.show()
    }

    private fun paymentDialog(order: QrisOrder) {
        val (view, inputs) = form("Referensi QRIS" to InputType.TYPE_CLASS_TEXT, "Nominal diterima (Rp)" to InputType.TYPE_CLASS_NUMBER)
        AlertDialog.Builder(this).setTitle("Pembayaran terlambat").setView(view).setNegativeButton("Kembali", null)
            .setPositiveButton("Terima") { _, _ ->
                val ref = inputs[0].text.toString().trim()
                val amount = inputs[1].text.toString().toLongOrNull()
                if (ref.isBlank() || amount == null || amount <= 0) { Toast.makeText(this, "Referensi dan nominal wajib diisi.", Toast.LENGTH_LONG).show(); return@setPositiveButton }
                changeOrder(order) { PosServices.repository(this).latePayment(order.id, ref, amount) }
                if (amount > order.remainingDueRp) Toast.makeText(this, "Kelebihan pembayaran tercatat sebagai refund menunggu pengembalian.", Toast.LENGTH_LONG).show()
            }.show()
    }

    private fun showQueue(order: QrisOrder) {
        val queue = label(order.queueNumber.toString(), 48f).apply { gravity = android.view.Gravity.CENTER }
        AlertDialog.Builder(this).setTitle("Nomor antrean · sebutkan ke pelanggan").setView(queue)
            .setPositiveButton("Selesai") { _, _ -> selected = null; loadOrders(true) }.setCancelable(false).show()
    }

    private fun doublePaymentDialog(order: QrisOrder) {
        AlertDialog.Builder(this).setTitle("Pembayaran ganda").setItems(arrayOf("Refund penuh", "Buat pesanan baru")) { _, choice ->
            if (choice == 1) Toast.makeText(this, "Arahkan pelanggan membuat pesanan baru melalui pemesanan atau POS.", Toast.LENGTH_LONG).show()
            else {
                val (view, inputs) = form("Referensi pembayaran kedua" to InputType.TYPE_CLASS_TEXT)
                AlertDialog.Builder(this).setTitle("Refund penuh pembayaran kedua").setView(view).setNegativeButton("Kembali", null)
                    .setPositiveButton("Kaitkan") { _, _ ->
                        val ref = inputs[0].text.toString().trim()
                        if (ref.isBlank()) Toast.makeText(this, "Referensi wajib diisi.", Toast.LENGTH_LONG).show()
                        else changeOrder(order) { PosServices.repository(this).linkDoublePayment(order.id, ref) }
                    }.show()
            }
        }.show()
    }

    private fun loadRefunds(order: QrisOrder) {
        executor.execute {
            val result = runCatching { PosServices.repository(this).refunds(order.id) }
            runOnUiThread { if (!isFinishing && !isDestroyed) result.fold({ showRefunds(order, it) }, { showDetail(order, it.message ?: "Gagal memuat refund.") }) }
        }
    }

    private fun showRefunds(order: QrisOrder, refunds: List<QrisRefund>) {
        showDetail(order)
        content.addView(label("Refund", 22f))
        if (refunds.isEmpty()) content.addView(label("Belum ada refund."))
        refunds.forEach { refund ->
            content.addView(label("${rupiah.format(refund.amountRp)} · ${refund.reason} · ${refund.status}"))
            if (refund.status == "pending_return") content.addView(button("Tandai selesai") { completeRefundDialog(order, refund) })
        }
    }

    private fun completeRefundDialog(order: QrisOrder, refund: QrisRefund) {
        val (view, inputs) = form("Metode pengembalian" to InputType.TYPE_CLASS_TEXT, "Referensi (opsional)" to InputType.TYPE_CLASS_TEXT)
        AlertDialog.Builder(this).setTitle("Tandai refund selesai").setView(view).setNegativeButton("Kembali", null)
            .setPositiveButton("Selesai") { _, _ ->
                val method = inputs[0].text.toString().trim()
                if (method.isBlank()) { Toast.makeText(this, "Metode wajib diisi.", Toast.LENGTH_LONG).show(); return@setPositiveButton }
                executor.execute {
                    val result = runCatching { PosServices.repository(this).completeRefund(refund.id, method, inputs[1].text.toString().trim()) }
                    runOnUiThread { if (!isFinishing && !isDestroyed) result.fold({ loadRefunds(order) }, { showDetail(order, it.message ?: "Gagal menyelesaikan refund.") }) }
                }
            }.show()
    }

    private fun issueDialog(order: QrisOrder) {
        val (view, inputs) = form("Masalah item" to InputType.TYPE_CLASS_TEXT, "Pilihan pelanggan" to InputType.TYPE_CLASS_TEXT)
        AlertDialog.Builder(this).setTitle("Catat masalah item sementara").setView(view).setNegativeButton("Kembali", null)
            .setPositiveButton("Simpan") { _, _ ->
                val issue = inputs[0].text.toString().trim()
                val choice = inputs[1].text.toString().trim()
                if (issue.isBlank() || choice.isBlank()) Toast.makeText(this, "Masalah dan pilihan pelanggan wajib diisi.", Toast.LENGTH_LONG).show()
                else { issues[order.id] = "$issue · $choice"; showDetail(order); Toast.makeText(this, "Catatan sementara tersimpan. Panggil admin.", Toast.LENGTH_LONG).show() }
            }.show()
    }

    private fun correctionDialog(order: QrisOrder) {
        val (view, inputs) = form("Alasan" to InputType.TYPE_CLASS_TEXT, "Jenis koreksi" to InputType.TYPE_CLASS_TEXT, "Nominal (Rp)" to InputType.TYPE_CLASS_NUMBER, "Item terkait" to InputType.TYPE_CLASS_TEXT)
        AlertDialog.Builder(this).setTitle("Koreksi admin").setView(view).setNegativeButton("Kembali", null)
            .setPositiveButton("Simpan") { _, _ ->
                val reason = inputs[0].text.toString().trim()
                val kind = inputs[1].text.toString().trim()
                val amount = inputs[2].text.toString().toLongOrNull()
                if (reason.isBlank() || kind.isBlank() || amount == null || amount < 0) Toast.makeText(this, "Alasan, jenis, dan nominal wajib valid.", Toast.LENGTH_LONG).show()
                else changeOrder(order) { PosServices.repository(this).addCorrection(order.id, reason, kind, amount, inputs[3].text.toString().trim()) }
            }.show()
    }

    private fun verifyPayment(order: QrisOrder, reference: String, amount: Long) {
        if (verifying) return
        verifying = true
        content.addView(label("Memverifikasi pembayaran…"))
        executor.execute {
            val result = runCatching { PosServices.repository(this).verifyQris(order.id, reference, amount) }
            runOnUiThread {
                verifying = false
                if (isFinishing || isDestroyed) return@runOnUiThread
                result.fold({ updated ->
                    selected = updated
                    if (updated.remainingDueRp > 0) {
                        showDetail(updated, "Pembayaran parsial berhasil. Sisa ${rupiah.format(updated.remainingDueRp)}. Verifikasi penerimaan berikutnya dengan referensi berbeda.")
                    } else {
                        val queue = label(updated.queueNumber?.toString() ?: "Belum tersedia", 48f).apply {
                            gravity = android.view.Gravity.CENTER
                        }
                        AlertDialog.Builder(this)
                            .setTitle("Nomor antrean · sebutkan ke pelanggan")
                            .setView(queue)
                            .setPositiveButton("Selesai") { _, _ -> selected = null; loadOrders(true) }
                            .setCancelable(false)
                            .show()
                    }
                }, { showDetail(order, it.message ?: "Verifikasi gagal. Coba lagi.") })
            }
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        if (selected != null) { selected = null; loadOrders(true) } else super.onBackPressed()
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

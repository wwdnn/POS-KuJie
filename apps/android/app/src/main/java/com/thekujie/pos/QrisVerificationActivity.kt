package com.thekujie.pos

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
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.data.QrisOrder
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
        content.addView(label("Pesanan menunggu verifikasi", 26f))
        content.addView(button("Muat ulang") { loadOrders(true) })
        if (message.isNotBlank()) content.addView(label(message))
        if (orders.isEmpty() && message.isBlank()) content.addView(label("Belum ada pesanan menunggu verifikasi."))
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
            val result = runCatching { PosServices.repository(this).awaitingVerification() }
            runOnUiThread {
                loading = false
                if (isFinishing || isDestroyed || selected != null) return@runOnUiThread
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
        if (message.isNotBlank()) content.addView(label(message))
        if (order.remainingDueRp <= 0) return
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

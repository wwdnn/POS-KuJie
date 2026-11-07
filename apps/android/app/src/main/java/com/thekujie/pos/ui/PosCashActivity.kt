package com.thekujie.pos.ui
import com.thekujie.pos.BuildConfig
import com.thekujie.pos.R

import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.PosRules
import org.json.JSONObject
import java.text.NumberFormat
import java.util.Locale
import java.util.UUID
import java.util.concurrent.Executors

/** Cashier counter POS: build cart, take cash, rounding + change, closing flow. */
class PosCashActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))
    private val cart = mutableListOf<PosRules.CartLine>()
    private var rounding = PosRules.Rounding("none", 0)
    private var takeaway = false
    private var takeawayFeeRp = 2000L
    private var menu = listOf<Triple<String, String, Long>>() // id, name, price

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_pos_cash)
        findViewById<Button>(R.id.takeaway_toggle).setOnClickListener {
            takeaway = !takeaway
            (it as Button).text = if (takeaway) "Bawa pulang (biaya ${rupiah.format(takeawayFeeRp)})" else "Makan di tempat"
            updateTotals()
        }
        findViewById<Button>(R.id.cash_confirm).setOnClickListener { trySubmit() }
        findViewById<Button>(R.id.closing_button).setOnClickListener { showClosing() }
        findViewById<EditText>(R.id.cash_tendered).addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = updateTotals()
            override fun afterTextChanged(s: Editable?) {}
        })
        refresh()
    }

    private fun refresh() {
        executor.execute {
            val repository = PosServices.repository(this)
            val settings = runCatching { repository.settings() }.getOrNull()
            val catalog = runCatching {
                val data = JSONObject(java.net.URL(BuildConfig.API_BASE_URL + "/api/v1/customer/catalog").readText())
                data.getJSONArray("menus")
            }.getOrNull()
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                if (settings != null) {
                    rounding = PosRules.Rounding(settings.optString("cash_rounding_mode", "none"), settings.optLong("rounding_multiple_rp", 0))
                    takeawayFeeRp = settings.optLong("takeaway_fee_rp", 2000)
                }
                if (catalog != null) {
                    menu = (0 until catalog.length()).map { i ->
                        val m = catalog.getJSONObject(i)
                        Triple(m.getString("menu_id"), m.getString("name"), m.getLong("price_rp"))
                    }
                    buildMenuButtons()
                }
                updateTotals()
            }
        }
    }

    private fun buildMenuButtons() {
        val container = findViewById<LinearLayout>(R.id.menu_buttons)
        container.removeAllViews()
        for ((id, name, price) in menu) {
            val button = Button(this)
            button.text = "$name · ${rupiah.format(price)}"
            button.setOnClickListener { addToCart(id, name, price) }
            container.addView(button)
        }
    }

    private fun addToCart(id: String, name: String, price: Long) {
        val existing = cart.find { it.menuId == id }
        if (existing != null) cart[cart.indexOf(existing)] = existing.copy(quantity = existing.quantity + 1)
        else cart.add(PosRules.CartLine(id, name, price, 1))
        updateTotals()
    }

    private fun updateTotals() {
        val before = PosRules.cartTotal(cart, takeaway, takeawayFeeRp)
        val totals = PosRules.round(before, rounding)
        val tendered = findViewById<EditText>(R.id.cash_tendered).text.toString().toLongOrNull()
        val change = tendered?.let { PosRules.change(totals.afterRp, it) }
        findViewById<TextView>(R.id.cart_summary).text = cart.joinToString("\n") { "${it.quantity}x ${it.name} = ${rupiah.format(it.lineTotalRp)}" }.ifEmpty { "Keranjang kosong." }
        findViewById<TextView>(R.id.total_summary).text = buildString {
            append("Total: ${rupiah.format(totals.afterRp)}")
            if (totals.deltaRp != 0L) append("\nPembulatan (${rounding.mode} ${rupiah.format(rounding.multipleRp)}): ${if (totals.deltaRp > 0) "+" else ""}${rupiah.format(totals.deltaRp)} dari ${rupiah.format(totals.beforeRp)}")
            append("\nKembalian: ${change?.let(rupiah::format) ?: "-"}")
        }
    }

    private fun trySubmit() {
        val error = findViewById<TextView>(R.id.pos_error)
        if (cart.isEmpty()) { error.text = "Keranjang masih kosong."; return }
        val before = PosRules.cartTotal(cart, takeaway, takeawayFeeRp)
        val totals = PosRules.round(before, rounding)
        val tendered = findViewById<EditText>(R.id.cash_tendered).text.toString().toLongOrNull()
        if (tendered == null || !PosRules.tenderValid(totals.afterRp, tendered)) {
            error.text = "Uang diterima kurang dari total ${rupiah.format(totals.afterRp)}."
            return
        }
        val button = findViewById<Button>(R.id.cash_confirm)
        button.isEnabled = false
        error.text = "Menyimpan penjualan tunai…"
        executor.execute {
            val repository = PosServices.repository(this)
            val result = runCatching {
                repository.cashSale(
                    orderId = "cash-" + UUID.randomUUID().toString(),
                    tableId = null,
                    serviceType = if (takeaway) "takeaway" else "dine_in",
                    items = cart.map { it.menuId to it.quantity },
                    acceptedTotalRp = before,
                    cashTenderedRp = tendered,
                    offline = false,
                )
            }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                button.isEnabled = true
                result.fold(onSuccess = {
                    cart.clear()
                    findViewById<EditText>(R.id.cash_tendered).setText("")
                    error.text = "Tersimpan. ${(it.optJSONObject("order") ?: JSONObject()).optLong("queue_number", 0).let { n -> if (n > 0) "Antrean #$n" else "" }}"
                    updateTotals()
                }, onFailure = {
                    // online failed: queue offline for later sync
                    executor.execute {
                        runCatching {
                            PosServices.repository(this).cashSale(
                                orderId = "cash-" + UUID.randomUUID().toString(),
                                tableId = null,
                                serviceType = if (takeaway) "takeaway" else "dine_in",
                                items = cart.map { it.menuId to it.quantity },
                                acceptedTotalRp = before,
                                cashTenderedRp = tendered,
                                offline = true,
                            )
                        }
                    }
                    cart.clear()
                    findViewById<EditText>(R.id.cash_tendered).setText("")
                    error.text = "Server tidak terjangkau. Penjualan disimpan lokal, akan disinkronkan."
                    updateTotals()
                })
            }
        }
    }

    private fun showClosing() {
        executor.execute {
            val repository = PosServices.repository(this)
            val session = runCatching { repository.currentSession() }.getOrNull()
            if (session == null) {
                runOnUiThread { findViewById<TextView>(R.id.pos_error).text = "Tidak ada sesi aktif." }
                return@execute
            }
            val check = runCatching { repository.closingCheck(session.id) }.getOrNull()
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                if (check == null) { findViewById<TextView>(R.id.pos_error).text = "Closing check gagal. Jaringan bermasalah."; return@runOnUiThread }
                val barriers = check.optJSONArray("barriers")?.length() ?: 0
                AlertDialog.Builder(this)
                    .setTitle("Closing sesi")
                    .setMessage(PosRules.barrierText(barriers))
                    .setPositiveButton("Hitung fisik laci") { _, _ -> askFinalCount(session.id) }
                    .setNegativeButton("Batal", null)
                    .show()
            }
        }
    }

    private fun askFinalCount(sessionId: String) {
        val input = EditText(this)
        input.hint = "Uang fisik di laci (Rp)"
        AlertDialog.Builder(this)
            .setTitle("Hitung fisik laci")
            .setView(input)
            .setPositiveButton("Catat") { _, _ ->
                val physical = input.text.toString().toLongOrNull()
                if (physical == null) { findViewById<TextView>(R.id.pos_error).text = "Nominal fisik wajib angka."; return@setPositiveButton }
                executor.execute {
                    val repository = PosServices.repository(this)
                    val count = runCatching { repository.recordCashCount("drawer", physical, null) }.getOrNull()
                    val closed = count?.let { runCatching { repository.closeSession(sessionId, it.getString("count_id")) }.getOrNull() }
                    runOnUiThread {
                        if (isFinishing || isDestroyed) return@runOnUiThread
                        findViewById<TextView>(R.id.pos_error).text = when {
                            count == null -> "Gagal mencatat hitung fisik."
                            closed == null -> "Hitung fisik tersimpan, closing ditolak. Periksa penghalang."
                            else -> "Sesi ditutup. Terima kasih."
                        }
                    }
                }
            }
            .setNegativeButton("Batal", null)
            .show()
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

package com.thekujie.pos.ui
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
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.application.PosCashController
import com.thekujie.pos.application.PosState
import com.thekujie.pos.data.PosServices
import java.text.NumberFormat
import java.util.Locale
import java.util.UUID
import java.util.concurrent.Executors

/** Cashier counter POS: view only; cart, retry identity, and closing flow live in [PosCashController]. */
class PosCashActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))
    private lateinit var controller: PosCashController
    private var menuShown: Any? = null
    private var closingShown: Any? = null
    private var countShown = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_pos_cash)
        val repositories = PosServices.repositories(this)
        controller = PosCashController(repositories.catalog, repositories.cash, repositories.session,
            IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        bind(controller, ::render)
        findViewById<Button>(R.id.takeaway_toggle).setOnClickListener { controller.toggleTakeaway() }
        findViewById<Button>(R.id.cash_confirm).setOnClickListener { controller.submit() }
        findViewById<Button>(R.id.closing_button).setOnClickListener { controller.startClosing() }
        findViewById<EditText>(R.id.cash_tendered).addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = controller.setTendered(s.toString())
            override fun afterTextChanged(s: Editable?) {}
        })
        controller.load()
    }

    private fun render(state: PosState) {
        if (state.menu !== menuShown) { menuShown = state.menu; buildMenuButtons(state) }
        val tendered = findViewById<EditText>(R.id.cash_tendered)
        if (tendered.text.toString() != state.tenderedText) tendered.setText(state.tenderedText)
        findViewById<Button>(R.id.takeaway_toggle).text =
            if (state.takeaway) "Bawa pulang (biaya ${rupiah.format(state.settings.takeawayFeeRp)})" else "Makan di tempat"
        findViewById<Button>(R.id.cash_confirm).isEnabled = !state.busy
        findViewById<TextView>(R.id.pos_error).text = state.message
        findViewById<TextView>(R.id.cart_summary).text = state.cart
            .joinToString("\n") { "${it.quantity}x ${it.name} = ${rupiah.format(it.lineTotalRp)}" }.ifEmpty { "Keranjang kosong." }
        val totals = state.totals
        val rounding = state.roundingLabel
        findViewById<TextView>(R.id.total_summary).text = buildString {
            append("Total: ${rupiah.format(totals.afterRp)}")
            if (totals.deltaRp != 0L) append("\nPembulatan (${rounding.mode} ${rupiah.format(rounding.multipleRp)}): ${if (totals.deltaRp > 0) "+" else ""}${rupiah.format(totals.deltaRp)} dari ${rupiah.format(totals.beforeRp)}")
            append("\nKembalian: ${state.changeRp?.let(rupiah::format) ?: "-"}")
        }
        val closing = state.closing
        if (closing != null && closing !== closingShown) {
            AlertDialog.Builder(this).setTitle("Closing sesi").setMessage(closing.barrierText)
                .setPositiveButton("Hitung fisik laci") { _, _ -> controller.beginCount() }
                .setNegativeButton("Batal") { _, _ -> controller.dismissDialogs() }
                .setOnCancelListener { controller.dismissDialogs() }.show()
        }
        closingShown = closing
        val asking = state.askCount != null
        if (asking && !countShown) askFinalCount()
        countShown = asking
    }

    private fun buildMenuButtons(state: PosState) {
        val container = findViewById<LinearLayout>(R.id.menu_buttons)
        container.removeAllViews()
        for (entry in state.menu) {
            container.addView(Button(this).apply {
                text = "${entry.name} · ${rupiah.format(entry.priceRp)}"
                setOnClickListener { controller.add(entry) }
            })
        }
    }

    private fun askFinalCount() {
        val input = EditText(this)
        input.hint = "Uang fisik di laci (Rp)"
        AlertDialog.Builder(this)
            .setTitle("Hitung fisik laci")
            .setView(input)
            .setPositiveButton("Catat") { _, _ -> controller.recordCountAndClose(input.text.toString()) }
            .setNegativeButton("Batal") { _, _ -> controller.dismissDialogs() }
            .setOnCancelListener { controller.dismissDialogs() }
            .show()
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

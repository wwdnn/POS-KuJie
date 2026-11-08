package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.application.MainController
import com.thekujie.pos.application.MainState
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.SessionRules
import java.text.NumberFormat
import java.util.Locale
import java.util.UUID
import java.util.concurrent.Executors

class LegacyMainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))
    private lateinit var controller: MainController

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_legacy_main)
        val repositories = PosServices.repositories(this)
        controller = MainController(repositories.auth, repositories.session, IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        bind(controller, ::render)
        controller.refresh()
        fun open(target: Class<*>) = View.OnClickListener { startActivity(Intent(this, target)) }
        findViewById<Button>(R.id.open_button).setOnClickListener { controller.showOpening() }
        findViewById<Button>(R.id.verification_button).setOnClickListener(open(QrisVerificationActivity::class.java))
        findViewById<Button>(R.id.work_button).setOnClickListener(open(WorkQueueActivity::class.java))
        findViewById<Button>(R.id.pos_button).setOnClickListener(open(PosCashActivity::class.java))
        findViewById<Button>(R.id.confirm_button).setOnClickListener {
            controller.confirmOpening(cashText(), findViewById<EditText>(R.id.discrepancy_reason).text.toString())
        }
        findViewById<EditText>(R.id.opening_cash).addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = renderSummary(controller.state)
            override fun afterTextChanged(s: Editable?) {}
        })
    }

    private fun cashText() = findViewById<EditText>(R.id.opening_cash).text.toString()

    private fun render(state: MainState) {
        if (state.signedOut) { startActivity(Intent(this, LoginActivity::class.java)); finish(); return }
        findViewById<TextView>(R.id.session_status).text = SessionRules.label(state.status)
        findViewById<TextView>(R.id.session_error).text = state.message
        fun show(id: Int, visible: Boolean) { findViewById<View>(id).visibility = if (visible) View.VISIBLE else View.GONE }
        show(R.id.open_button, state.canOpen)
        show(R.id.verification_button, state.counterVisible)
        show(R.id.work_button, state.counterVisible)
        show(R.id.pos_button, state.counterVisible)
        show(R.id.opening_panel, state.openingVisible)
        findViewById<Button>(R.id.confirm_button).isEnabled = !state.busy
        findViewById<TextView>(R.id.previous_balance).text = "Saldo closing sebelumnya: " +
            (state.previousClosingCash?.let(rupiah::format) ?: "Belum tersedia")
        renderSummary(state)
    }

    private fun renderSummary(state: MainState) {
        val preview = SessionRules.preview(cashText(), state.previousClosingCash)
        findViewById<TextView>(R.id.opening_summary).text = if (preview.cashRp == null) "Masukkan kas awal, termasuk Rp0."
            else "Kas awal: ${rupiah.format(preview.cashRp)} · Selisih: ${preview.differenceRp?.let(rupiah::format) ?: "Belum tersedia"}"
        findViewById<View>(R.id.discrepancy_reason).visibility = if (preview.needsReason) View.VISIBLE else View.GONE
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

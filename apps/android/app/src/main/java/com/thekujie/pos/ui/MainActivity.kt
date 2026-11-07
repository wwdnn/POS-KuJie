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
import com.thekujie.pos.data.ActionResult
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.SessionRules
import com.thekujie.pos.domain.SessionStatus
import com.thekujie.pos.domain.StaffRole
import java.text.NumberFormat
import java.util.Locale
import java.util.concurrent.Executors

class MainActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val rupiah = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("id-ID"))
    private var status = SessionStatus.BELUM_DIBUKA
    private var role = StaffRole.LAINNYA
    private var previousClosingCash: Long? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)
        refresh()
        findViewById<Button>(R.id.open_button).setOnClickListener { showOpening() }
        findViewById<Button>(R.id.verification_button).setOnClickListener {
            startActivity(Intent(this, QrisVerificationActivity::class.java))
        }
        findViewById<Button>(R.id.work_button).setOnClickListener {
            startActivity(Intent(this, WorkQueueActivity::class.java))
        }
        findViewById<Button>(R.id.pos_button).setOnClickListener {
            startActivity(Intent(this, PosCashActivity::class.java))
        }
        findViewById<Button>(R.id.confirm_button).setOnClickListener { confirmOpening() }
        findViewById<EditText>(R.id.opening_cash).addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = updateSummary()
            override fun afterTextChanged(s: Editable?) {}
        })
    }

    private fun refresh() {
        executor.execute {
            val repository = PosServices.repository(this)
            val result = runCatching { repository.currentStaff() to repository.currentSession() }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                val (staff, session) = result.getOrElse {
                    findViewById<TextView>(R.id.session_error).text =
                        it.message ?: "Jaringan bermasalah. Coba lagi."
                    return@runOnUiThread
                }
                if (staff == null) {
                    startActivity(Intent(this, LoginActivity::class.java))
                    finish()
                    return@runOnUiThread
                }
                role = runCatching { StaffRole.valueOf(staff.role) }.getOrDefault(StaffRole.LAINNYA)
                status = session?.status?.let { runCatching { SessionStatus.valueOf(it) }.getOrDefault(SessionStatus.BELUM_DIBUKA) }
                    ?: SessionStatus.BELUM_DIBUKA
                previousClosingCash = session?.takeIf { it.status == SessionStatus.DITUTUP.name }?.closingCash
                findViewById<TextView>(R.id.session_status).text = SessionRules.label(status)
                findViewById<Button>(R.id.open_button).visibility = if (SessionRules.canOpen(status, role)) View.VISIBLE else View.GONE
                findViewById<Button>(R.id.verification_button).visibility =
                    if (role == StaffRole.KASIR || role == StaffRole.ADMIN) View.VISIBLE else View.GONE
                findViewById<Button>(R.id.work_button).visibility =
                    if (role == StaffRole.KASIR || role == StaffRole.ADMIN) View.VISIBLE else View.GONE
                findViewById<Button>(R.id.pos_button).visibility =
                    if (role == StaffRole.KASIR || role == StaffRole.ADMIN) View.VISIBLE else View.GONE
            }
        }
    }

    private fun showOpening() {
        findViewById<View>(R.id.opening_panel).visibility = View.VISIBLE
        findViewById<TextView>(R.id.previous_balance).text = "Saldo closing sebelumnya: " +
            (previousClosingCash?.let(rupiah::format) ?: "Belum tersedia")
        updateSummary()
    }

    private fun updateSummary() {
        val cash = findViewById<EditText>(R.id.opening_cash).text.toString().toLongOrNull()
        val difference = if (cash != null && previousClosingCash != null) cash - previousClosingCash!! else null
        findViewById<TextView>(R.id.opening_summary).text = if (cash == null) "Masukkan kas awal, termasuk Rp0."
            else "Kas awal: ${rupiah.format(cash)} · Selisih: ${difference?.let(rupiah::format) ?: "Belum tersedia"}"
        findViewById<EditText>(R.id.discrepancy_reason).visibility = if (difference != null && difference != 0L) View.VISIBLE else View.GONE
    }

    private fun confirmOpening() {
        val cash = findViewById<EditText>(R.id.opening_cash).text.toString().toLongOrNull()
        val error = findViewById<TextView>(R.id.session_error)
        if (cash == null) { error.text = "Kas awal wajib diisi dengan angka, termasuk 0."; return }
        val reason = findViewById<EditText>(R.id.discrepancy_reason).text.toString()
        val summary = try { SessionRules.opening(cash, previousClosingCash, reason) }
            catch (exception: IllegalArgumentException) { error.text = exception.message; return }
        val button = findViewById<Button>(R.id.confirm_button)
        button.isEnabled = false
        error.text = "Mengirim pembukaan sesi…"
        executor.execute {
            val result = runCatching { PosServices.repository(this).openSession(summary) }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                button.isEnabled = true
                error.text = result.fold(onSuccess = {
                    when (it) {
                        is ActionResult.Opened -> { findViewById<View>(R.id.opening_panel).visibility = View.GONE; refresh(); "Sesi berhasil dibuka." }
                        ActionResult.AlreadyOpen -> { refresh(); "Sesi sudah dibuka oleh kasir lain. Muat status terbaru." }
                        is ActionResult.Failed -> it.message
                    }
                }, onFailure = { it.message ?: "Gagal membuka sesi." })
            }
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

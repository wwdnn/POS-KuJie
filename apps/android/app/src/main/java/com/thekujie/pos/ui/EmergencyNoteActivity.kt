package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.os.Bundle
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import com.thekujie.pos.data.PosServices
import java.util.concurrent.Executors
import org.json.JSONObject

/** Emergency paper path: record offline note keyed to the original order code. */
class EmergencyNoteActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_emergency_note)
        findViewById<Button>(R.id.emergency_save).setOnClickListener { save() }
    }

    private fun save() {
        val code = findViewById<EditText>(R.id.emergency_code).text.toString().trim()
        val items = findViewById<EditText>(R.id.emergency_items).text.toString().trim()
        val error = findViewById<TextView>(R.id.emergency_error)
        if (code.isBlank() || items.isBlank()) {
            error.text = "Kode pesanan asal dan rincian kejadian wajib diisi."
            return
        }
        error.text = ""
        findViewById<Button>(R.id.emergency_save).isEnabled = false
        executor.execute {
            val outcome = runCatching {
                val engine = PosServices.repository(this).syncEngine()
                engine.enqueue("emergency.match_note", JSONObject()
                    .put("note_id", java.util.UUID.randomUUID().toString())
                    .put("original_order_code", code)
                    .put("items", items))
                engine.push()
            }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                findViewById<Button>(R.id.emergency_save).isEnabled = true
                outcome.fold(onSuccess = { error.text = "Catatan darurat tersimpan." },
                    onFailure = { error.text = it.message ?: "Gagal menyimpan." })
            }
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

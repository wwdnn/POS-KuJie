package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.os.Bundle
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import com.thekujie.pos.application.EmergencyNoteController
import com.thekujie.pos.application.IdGenerator
import com.thekujie.pos.data.PosServices
import java.util.UUID
import java.util.concurrent.Executors

/** Emergency paper path: record offline note keyed to the original order code. */
class EmergencyNoteActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_emergency_note)
        val controller = EmergencyNoteController(PosServices.repositories(this).fulfillment, IdGenerator { UUID.randomUUID().toString() }, executor.runner())
        val save = findViewById<Button>(R.id.emergency_save)
        save.minimumHeight = (48 * resources.displayMetrics.density).toInt()
        bind(controller) { state ->
            findViewById<TextView>(R.id.emergency_error).text = state.message
            save.isEnabled = !state.busy
        }
        save.setOnClickListener {
            controller.save(findViewById<EditText>(R.id.emergency_code).text.toString(), findViewById<EditText>(R.id.emergency_items).text.toString())
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

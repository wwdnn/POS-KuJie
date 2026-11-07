package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.LoginCredentials
import com.thekujie.pos.domain.LoginValidator
import java.util.concurrent.Executors

class LoginActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_login)
        val username = findViewById<EditText>(R.id.username)
        val password = findViewById<EditText>(R.id.password)
        val error = findViewById<TextView>(R.id.login_error)
        val progress = findViewById<TextView>(R.id.login_progress)
        val button = findViewById<Button>(R.id.login_button)
        button.setOnClickListener {
            val credentials = LoginCredentials(username.text.toString().trim(), password.text.toString())
            val validation = LoginValidator.error(credentials)
            if (validation != null) {
                error.text = validation
                return@setOnClickListener
            }
            error.text = ""
            button.isEnabled = false
            progress.visibility = View.VISIBLE
            executor.execute {
                val result = runCatching { PosServices.repository(this).login(credentials) }
                runOnUiThread {
                    if (isFinishing || isDestroyed) return@runOnUiThread
                    button.isEnabled = true
                    progress.visibility = View.GONE
                    result.onSuccess {
                        startActivity(Intent(this, MainActivity::class.java))
                        finish()
                    }.onFailure { error.text = it.message ?: "Gagal masuk. Coba lagi." }
                }
            }
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

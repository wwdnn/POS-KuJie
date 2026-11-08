package com.thekujie.pos.ui
import com.thekujie.pos.R

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import com.thekujie.pos.application.LoginController
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.LoginCredentials
import java.util.concurrent.Executors

class LoginActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_login)
        val controller = LoginController(PosServices.repositories(this).auth, executor.runner())
        val username = findViewById<EditText>(R.id.username)
        val password = findViewById<EditText>(R.id.password)
        val button = findViewById<Button>(R.id.login_button)
        findViewById<android.widget.CheckBox>(R.id.show_password).setOnCheckedChangeListener { _, shown ->
            val keep = password.selectionEnd
            password.inputType = android.text.InputType.TYPE_CLASS_TEXT or
                if (shown) android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD else android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
            password.setSelection(keep.coerceAtLeast(0))
        }
        bind(controller) { state ->
            findViewById<TextView>(R.id.login_error).text = state.error
            findViewById<View>(R.id.login_progress).visibility = if (state.busy) View.VISIBLE else View.GONE
            button.isEnabled = !state.busy
            if (state.signedIn) { startActivity(Intent(this, MainActivity::class.java)); finish() }
        }
        button.setOnClickListener {
            controller.submit(LoginCredentials(username.text.toString().trim(), password.text.toString()))
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

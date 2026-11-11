package com.thekujie.pos.ui

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.text.InputType
import android.text.Spannable
import android.text.SpannableString
import android.text.style.ForegroundColorSpan
import android.view.KeyEvent
import android.view.View
import android.view.WindowManager
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.ImageButton
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import com.thekujie.pos.R
import com.thekujie.pos.application.LoginController
import com.thekujie.pos.data.PosServices
import com.thekujie.pos.domain.LoginCredentials
import java.util.concurrent.Executors

/** Mockup renderLogin(): welcome panel (>=700dp wide) + form. Password is never logged or persisted. */
class LoginActivity : Activity() {
    private val executor = Executors.newSingleThreadExecutor()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
        setContentView(R.layout.activity_login)
        val controller = LoginController(PosServices.repositories(this).auth, executor.runner())
        val username = findViewById<EditText>(R.id.username)
        val password = findViewById<EditText>(R.id.password)
        val toggle = findViewById<ImageButton>(R.id.toggle_password)
        val button = findViewById<LinearLayout>(R.id.login_button)
        val error = findViewById<TextView>(R.id.login_error)
        val scroll = findViewById<ScrollView>(R.id.login_scroll)
        val ui = PosUi(this)

        findViewById<View>(R.id.login_welcome).visibility =
            if (resources.getBoolean(R.bool.kl_show_welcome)) View.VISIBLE else View.GONE
        findViewById<TextView>(R.id.login_brand).text = SpannableString("Ku Jie.").apply {
            setSpan(ForegroundColorSpan(getColor(R.color.kl_brand_dot)), 6, 7, Spannable.SPAN_EXCLUSIVE_EXCLUSIVE)
        }
        ui.focusOnTap(findViewById(R.id.box_username), username)
        ui.focusOnTap(findViewById(R.id.box_password), password)

        toggle.setOnClickListener {
            val shown = password.inputType and InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD == 0
            val keep = password.selectionEnd
            password.inputType = InputType.TYPE_CLASS_TEXT or
                if (shown) InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD else InputType.TYPE_TEXT_VARIATION_PASSWORD
            password.setSelection(keep.coerceAtLeast(0))
            toggle.setImageResource(if (shown) R.drawable.ic_eye_off else R.drawable.ic_eye)
            toggle.contentDescription = getString(if (shown) R.string.login_hide_password else R.string.login_show_password)
        }

        var busy = false
        fun submit() {
            if (busy) return
            controller.submit(LoginCredentials(username.text.toString().trim(), password.text.toString()))
        }
        button.setOnClickListener { submit() }
        password.setOnEditorActionListener { _, action, event ->
            val enter = event?.keyCode == KeyEvent.KEYCODE_ENTER && event.action == KeyEvent.ACTION_DOWN
            if (action == EditorInfo.IME_ACTION_DONE || enter) { submit(); true } else false
        }
        // keep focused field (and Masuk when typing the password) visible above the keyboard
        fun reveal() {
            val top = if (password.hasFocus()) R.id.box_password else if (username.hasFocus()) R.id.box_username else return
            val first = findViewById<View>(top)
            val last = if (top == R.id.box_password) button else first
            fun yIn(v: View): Int { var y = 0; var p: View = v; while (p !== scroll.getChildAt(0)) { y += p.top; p = p.parent as View }; return y }
            val from = yIn(first); val to = yIn(last) + last.height
            val room = scroll.height
            val want = if (to - from <= room) to - room + ui.px(8) else from - ui.px(8)
            scroll.smoothScrollTo(0, want.coerceAtLeast(0))
        }
        scroll.addOnLayoutChangeListener { _, _, t, _, b, _, ot, _, ob -> if (b - t != ob - ot) scroll.post { reveal() } }
        listOf(username, password).forEach { f -> f.setOnFocusChangeListener { _, has -> if (has) scroll.post { reveal() } } }

        bind(controller) { state ->
            busy = state.busy
            error.text = state.error
            button.isEnabled = !state.busy
            button.alpha = if (state.busy) 0.45f else 1f
            findViewById<TextView>(R.id.login_button_text).setText(if (state.busy) R.string.login_busy else R.string.login_submit)
            findViewById<View>(R.id.login_button_icon).visibility = if (state.busy) View.GONE else View.VISIBLE
            if (state.error.isNotEmpty()) {
                (if (username.text.isBlank()) username else password).requestFocus()
                scroll.post { scroll.fullScroll(View.FOCUS_DOWN) }
            }
            if (state.signedIn) {
                (getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).hideSoftInputFromWindow(password.windowToken, 0)
                startActivity(Intent(this, MainActivity::class.java)); finish()
            }
        }
    }

    override fun onDestroy() {
        executor.shutdown()
        super.onDestroy()
    }
}

package com.thekujie.pos.ui

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.text.Editable
import android.text.TextWatcher
import android.view.inputmethod.InputMethodManager
import android.widget.EditText

const val SEARCH_DELAY_MS = 150L

/** Returns a cancel for the pending call; invoke it when the owner is dismissed. */
fun EditText.onDebouncedTextChange(delayMs: Long, change: (String) -> Unit): () -> Unit {
    val handler = Handler(Looper.getMainLooper())
    var pending: Runnable? = null
    addTextChangedListener(object : TextWatcher {
        override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
        override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
        override fun afterTextChanged(s: Editable?) {
            pending?.let(handler::removeCallbacks)
            pending = Runnable { change(s.toString()) }.also { handler.postDelayed(it, delayMs) }
        }
    })
    return { pending?.let(handler::removeCallbacks); pending = null }
}

/** Panels rebuild their views per state; removing the focused field closes the keyboard, so restore focus, caret and keyboard after [rebuild]. */
fun EditText.keepFocusAcross(rebuild: () -> Unit) {
    val focused = hasFocus()
    val start = selectionStart
    val end = selectionEnd
    rebuild()
    if (!focused) return
    post {
        requestFocus()
        setSelection(start.coerceIn(0, length()), end.coerceIn(0, length()))
        (context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).showSoftInput(this, 0)
    }
}
